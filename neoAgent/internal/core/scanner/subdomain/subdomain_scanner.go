// Package subdomain 实现基于字典的 DNS 子域名枚举扫描器。
//
// 依赖本包下的 dict/engine/result 子包，不 import 其他扫描器的内部包，
// 也不被其他扫描器 import（原子扫描器隔离原则）。
// 设计文档：docs/原子模块设计/子域名扫描设计/subDomainScanner模块设计文档.md
package subdomain

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"neoagent/internal/core/lib/network/qos"
	"neoagent/internal/core/model"
	"neoagent/internal/core/scanner/subdomain/dict"
	"neoagent/internal/core/scanner/subdomain/engine"
	"neoagent/internal/core/scanner/subdomain/result"
)

const (
	// wildcardProbes 泛解析检测使用的随机前缀探测次数。
	wildcardProbes = 3
	// defaultThreads / defaultTimeout / defaultRetries 为参数缺省值（server 模式 Master 未传参时使用）。
	defaultThreads        = 10
	defaultTimeout        = 5 * time.Second
	defaultRetries        = 1
	defaultCircuitBreaker = 20
	// maxDictEntries 与 dict 包的默认上限保持一致（仅用于文档/测试断言）。
	labelAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

// SubdomainScanner 是基于字典的 DNS 子域名枚举扫描器，实现 runner.Runner 接口。
type SubdomainScanner struct {
	limiter *qos.AdaptiveLimiter
	// newResolver 允许测试注入 mock DNSQuerier（生产路径使用 engine.NewResolver）。
	newResolver func(engine.ResolverConfig) *engine.Resolver
}

// NewSubdomainScanner 创建 SubdomainScanner。
// limiter 初始并发与默认 threads 对齐（10），避免“threads=10 时 limiter 形同虚设”。
func NewSubdomainScanner() *SubdomainScanner {
	return &SubdomainScanner{
		limiter:     qos.NewAdaptiveLimiter(defaultThreads, 2, 2000),
		newResolver: engine.NewResolver,
	}
}

// Name 返回扫描器对应的任务类型。
func (s *SubdomainScanner) Name() model.TaskType {
	return model.TaskTypeSubdomain
}

// subdomainOptions 是从 task.Params 解析出的扫描参数。
type subdomainOptions struct {
	Threads        int
	Timeout        time.Duration
	Retries        int
	KeepWildcard   bool
	SkipBuiltin    bool
	Wordlists      []string
	DNSServers     []string
	Progress       bool
	CircuitBreaker int
}

func defaultSubdomainOptions() *subdomainOptions {
	return &subdomainOptions{
		Threads:        defaultThreads,
		Timeout:        defaultTimeout,
		Retries:        defaultRetries,
		CircuitBreaker: defaultCircuitBreaker,
	}
}

// Run 执行一次完整的子域名扫描：初始化字典/解析器、泛解析探测、Worker 池并发解析、汇总结果。
func (s *SubdomainScanner) Run(ctx context.Context, task *model.Task) (results []*model.TaskResult, err error) {
	startTime := time.Now()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("SubdomainScanner panic recovered: %v", r)
		}
	}()

	if task == nil {
		return nil, fmt.Errorf("task is nil")
	}

	opts := parseSubdomainOptions(task.Params)
	domain, err := normalizeDomain(task.Target)
	if err != nil {
		return nil, err
	}

	// 字典初始化提前到泛解析探测之前：字典加载失败/为空时快速返回，
	// 避免先浪费 3 次 DNS 探测再报错。
	dictionary, err := dict.New(dict.Options{
		Wordlists:   opts.Wordlists,
		SkipBuiltin: opts.SkipBuiltin,
	})
	if err != nil {
		return nil, err
	}
	if dictionary.Total() == 0 {
		return nil, fmt.Errorf("subdomain dictionary is empty: provide wordlists via -w/--wordlists or enable the builtin dictionary")
	}

	resolver := s.newResolver(engine.ResolverConfig{
		Timeout: opts.Timeout,
		Retries: opts.Retries,
		Servers: opts.DNSServers,
	})

	// 泛解析检测必须在 worker 启动前完成；探测失败（网络不可用/DNS 异常）时
	// detected=false，自动降级为不启用泛解析过滤。
	wildcard := detectWildcard(ctx, resolver, domain, opts.Timeout)

	scanCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	breaker := newTimeoutBreaker(opts.CircuitBreaker, cancel)

	if opts.Progress {
		fmt.Fprintf(os.Stderr, "[*] Subdomain scan: %s (threads=%d, timeout=%s, retries=%d, candidates=%d, wildcard=%v)\n",
			domain, opts.Threads, opts.Timeout, opts.Retries, dictionary.Total(), wildcard.detected)
	}

	hits := make(chan *result.SubdomainEntry, 256)
	stats := &statsAccumulator{}
	var wg sync.WaitGroup
	for i := 0; i < opts.Threads; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.worker(scanCtx, resolver, dictionary, domain, hits, stats, breaker)
		}()
	}
	go func() {
		wg.Wait()
		close(hits)
	}()

	scanResult := result.NewSubdomainResult(domain, dictionary.Total())
	wildcardCount := 0
	filteredCount := 0
	for entry := range hits {
		if wildcard.Matches(entry) {
			wildcardCount++
			if !opts.KeepWildcard {
				filteredCount++
				continue
			}
			entry.Wildcard = true
		}
		scanResult.Add(entry)
		if opts.Progress {
			fmt.Fprintf(os.Stderr, "[hit] %s\n", entry.Subdomain)
		}
	}

	scanResult.Sort()
	scanResult.Finish()
	scanResult.Stats = stats.finalize(dictionary.Total())
	scanResult.Stats.WildcardReqs = wildcardCount
	scanResult.Stats.FilteredReqs = filteredCount
	scanResult.Stats.Found = len(scanResult.Entries)
	scanResult.Found = len(scanResult.Entries)

	if breaker.Tripped() {
		fmt.Fprintf(os.Stderr, "[!] Subdomain scan aborted by circuit breaker: %d consecutive DNS timeouts. Partial results kept.\n", breaker.threshold)
	}
	if opts.Progress {
		fmt.Fprintf(os.Stderr, "[+] Subdomain scan done: found %d / %d candidates (notfound=%d timeout=%d failed=%d wildcard=%d filtered=%d)\n",
			scanResult.Found, dictionary.Total(),
			scanResult.Stats.NotFoundReqs, scanResult.Stats.TimeoutReqs, scanResult.Stats.FailedReqs,
			wildcardCount, filteredCount)
	}

	return []*model.TaskResult{{
		TaskID:      task.ID,
		Status:      model.TaskStatusSuccess,
		Result:      scanResult,
		ExecutedAt:  startTime,
		CompletedAt: time.Now(),
	}}, nil
}

// worker 是 Worker 池中单个 goroutine 的主循环：
// 取前缀 → 限流 → DNS 解析（含超时与临时错误重试）→ 命中写入 channel。
func (s *SubdomainScanner) worker(
	ctx context.Context,
	resolver *engine.Resolver,
	dictionary *dict.Dictionary,
	domain string,
	hits chan<- *result.SubdomainEntry,
	stats *statsAccumulator,
	breaker *timeoutBreaker,
) {
	for {
		if ctx.Err() != nil {
			return
		}

		prefix, ok := dictionary.Next() // 内部加锁，多 worker 并发安全
		if !ok {
			return
		}

		if err := s.limiter.Acquire(ctx); err != nil {
			return
		}

		// 每个候选独立超时；Resolver.Query 内部完成错误分类与临时错误重试。
		entry, err := func() (*result.SubdomainEntry, error) {
			defer s.limiter.Release() // 防 panic / 提前返回导致限流令牌泄漏
			return resolver.Query(ctx, prefix+"."+domain)
		}()

		if err != nil {
			if ctx.Err() != nil {
				return
			}
			switch {
			case errors.Is(err, engine.ErrNotFound):
				// NXDOMAIN：DNS 有响应，重置超时熔断连续计数
				stats.notFound.Add(1)
				breaker.recordResponse()
				s.limiter.OnSuccess()
			case errors.Is(err, engine.ErrTimeout):
				stats.timeout.Add(1)
				stats.failed.Add(1)
				breaker.recordTimeout()
				s.limiter.OnFailure()
			default:
				stats.failed.Add(1)
				s.limiter.OnFailure()
			}
			continue
		}

		stats.success.Add(1)
		breaker.recordResponse()
		s.limiter.OnSuccess()

		select {
		case hits <- entry:
		case <-ctx.Done():
			return
		}
	}
}

// ── 泛解析（通配符 DNS）检测 ────────────────────────────────────────────────

type wildcardFeature struct {
	v4       map[string]struct{}
	v6       map[string]struct{}
	cname    string
	detected bool
}

func (w wildcardFeature) Matches(entry *result.SubdomainEntry) bool {
	if !w.detected || entry == nil {
		return false
	}
	for _, ip := range entry.IPv4 {
		if _, ok := w.v4[ip]; ok {
			return true
		}
	}
	for _, ip := range entry.IPv6 {
		if _, ok := w.v6[ip]; ok {
			return true
		}
	}
	if w.cname != "" && entry.CNAME != "" && normalizeCNAME(entry.CNAME) == w.cname {
		return true
	}
	return false
}

// detectWildcard 用随机不存在前缀探测目标域名是否配置了泛解析，并收集其特征
// （IP 集合 / CNAME 目标）。任何一次探测成功解析即认为存在泛解析；
// 全部探测失败则 detected=false（降级为不启用过滤）。
func detectWildcard(ctx context.Context, resolver *engine.Resolver, domain string, probeTimeout time.Duration) wildcardFeature {
	w := wildcardFeature{
		v4: make(map[string]struct{}),
		v6: make(map[string]struct{}),
	}
	if probeTimeout <= 0 {
		probeTimeout = defaultTimeout
	}

	for i := 0; i < wildcardProbes; i++ {
		if ctx.Err() != nil {
			break
		}
		probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
		entry, err := resolver.Query(probeCtx, randomLabel(8)+"."+domain)
		cancel()
		if err != nil || entry == nil {
			continue
		}
		if len(entry.IPv4) == 0 && len(entry.IPv6) == 0 && entry.CNAME == "" {
			continue
		}
		w.detected = true
		for _, ip := range entry.IPv4 {
			w.v4[ip] = struct{}{}
		}
		for _, ip := range entry.IPv6 {
			w.v6[ip] = struct{}{}
		}
		if w.cname == "" && entry.CNAME != "" {
			w.cname = normalizeCNAME(entry.CNAME)
		}
	}
	return w
}

func normalizeCNAME(c string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(c)), ".")
}

// randomLabel 生成随机 DNS 标签（字母开头 + 字母数字）。
func randomLabel(n int) string {
	if n < 2 {
		n = 8
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("wcprobe%d", time.Now().UnixNano()%1_000_000_000)
	}
	b := make([]byte, n)
	b[0] = labelAlphabet[int(buf[0])%26] // 保证首字符为字母
	for i := 1; i < n; i++ {
		b[i] = labelAlphabet[int(buf[i])%len(labelAlphabet)]
	}
	return string(b)
}

// ── 超时熔断 ────────────────────────────────────────────────────────────────

// timeoutBreaker 连续超时熔断：连续超时计数达到阈值即取消扫描 context，
// worker 自然退出，已产出的结果保留。0 表示禁用熔断。
type timeoutBreaker struct {
	threshold   int64
	consecutive atomic.Int64
	tripped     atomic.Bool
	cancel      context.CancelFunc
}

func newTimeoutBreaker(threshold int, cancel context.CancelFunc) *timeoutBreaker {
	return &timeoutBreaker{threshold: int64(threshold), cancel: cancel}
}

func (b *timeoutBreaker) recordTimeout() {
	if b == nil || b.threshold <= 0 {
		return
	}
	if b.consecutive.Add(1) >= b.threshold {
		if b.tripped.CompareAndSwap(false, true) && b.cancel != nil {
			b.cancel()
		}
	}
}

// recordResponse 收到任意 DNS 响应（成功解析或 NXDOMAIN）即重置连续超时计数。
func (b *timeoutBreaker) recordResponse() {
	if b != nil {
		b.consecutive.Store(0)
	}
}

func (b *timeoutBreaker) Tripped() bool {
	return b != nil && b.tripped.Load()
}

// ── 统计累加器 ──────────────────────────────────────────────────────────────

// statsAccumulator 是 worker 并发写入的统计计数器。
// worker 退出后由汇总方转换为只读的 result.ScanStats 值。
type statsAccumulator struct {
	success  atomic.Int64
	notFound atomic.Int64
	timeout  atomic.Int64
	failed   atomic.Int64
}

func (a *statsAccumulator) finalize(total int) result.ScanStats {
	return result.ScanStats{
		TotalRequests:  total,
		SuccessfulReqs: int(a.success.Load()),
		NotFoundReqs:   int(a.notFound.Load()),
		TimeoutReqs:    int(a.timeout.Load()),
		FailedReqs:     int(a.failed.Load()),
	}
}

// ── 域名规范化与校验 ────────────────────────────────────────────────────────

var domainLabelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// normalizeDomain 把目标输入规范化为根域名：
// 支持 URL（去 scheme/host 路径/端口）、纯域名（去路径/端口），转小写、去尾点并校验。
// 拒绝 IP 地址、通配符、单标签名与非法字符。
func normalizeDomain(target string) (string, error) {
	raw := strings.TrimSpace(target)
	if raw == "" {
		return "", fmt.Errorf("target domain is empty")
	}

	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("invalid target %q: %w", target, err)
		}
		raw = u.Hostname()
	} else {
		if i := strings.IndexAny(raw, "/?#"); i >= 0 {
			raw = raw[:i]
		}
		if host, _, err := net.SplitHostPort(raw); err == nil {
			raw = host
		}
	}

	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if domain == "" {
		return "", fmt.Errorf("invalid target %q: empty domain", target)
	}
	if net.ParseIP(domain) != nil {
		return "", fmt.Errorf("invalid target %q: IP address is not a domain", target)
	}
	if len(domain) > 253 {
		return "", fmt.Errorf("invalid target %q: domain too long", target)
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("invalid target %q: need a domain like example.com", target)
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || !domainLabelRe.MatchString(label) {
			return "", fmt.Errorf("invalid target %q: invalid domain name", target)
		}
	}
	return domain, nil
}

// ── 参数解析 ────────────────────────────────────────────────────────────────

func parseSubdomainOptions(params map[string]interface{}) *subdomainOptions {
	opts := defaultSubdomainOptions()
	if params == nil {
		return opts
	}

	if v := paramInt(params, "threads", opts.Threads); v > 0 {
		opts.Threads = v
	}
	opts.Timeout = paramDurationSeconds(params, "timeout", opts.Timeout)
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if v := paramInt(params, "retries", opts.Retries); v >= 0 {
		opts.Retries = v
	}
	opts.KeepWildcard = paramBool(params, "keep_wildcard", opts.KeepWildcard)
	opts.SkipBuiltin = paramBool(params, "skip_builtin", opts.SkipBuiltin)
	opts.Progress = paramBool(params, "progress", opts.Progress)
	if v := paramInt(params, "circuit_breaker", opts.CircuitBreaker); v >= 0 {
		opts.CircuitBreaker = v
	}
	opts.Wordlists = paramStringList(params, "wordlists")
	opts.DNSServers = append(paramStringList(params, "dns_server"), paramStringList(params, "dns_servers")...)
	return opts
}

func paramString(params map[string]interface{}, key string) string {
	v, ok := params[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func paramInt(params map[string]interface{}, key string, def int) int {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case int:
		return t
	case int32:
		return int(t)
	case int64:
		return int(t)
	case float32:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
	}
	return def
}

func paramBool(params map[string]interface{}, key string, def bool) bool {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return def
}

// paramDurationSeconds 支持数值（秒）与 duration 字符串（"5s"）。
func paramDurationSeconds(params map[string]interface{}, key string, def time.Duration) time.Duration {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case int:
		return time.Duration(t) * time.Second
	case int64:
		return time.Duration(t) * time.Second
	case float64:
		return time.Duration(t * float64(time.Second))
	case string:
		if d, err := time.ParseDuration(strings.TrimSpace(t)); err == nil {
			return d
		}
		if n, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return time.Duration(n * float64(time.Second))
		}
	}
	return def
}

// paramStringList 支持逗号分隔字符串、[]string、[]interface{}。
func paramStringList(params map[string]interface{}, key string) []string {
	v, ok := params[key]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case string:
		return splitCSV(t)
	case []string:
		return cleanList(t)
	case []interface{}:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, fmt.Sprint(item))
		}
		return cleanList(out)
	}
	return nil
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func cleanList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s := strings.TrimSpace(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}
