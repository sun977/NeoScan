// Package engine 提供 SubdomainScanner 的 DNS 查询引擎。
// 此包仅供 scanner/subdomain 包内部使用（原子扫描器隔离原则）。
package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"neoagent/internal/core/scanner/subdomain/result"
)

// 错误分类哨兵：调用方用 errors.Is 区分“不存在”/“超时”/“其他失败”。
var (
	ErrNotFound    = errors.New("dns: name not found")
	ErrTimeout     = errors.New("dns: query timeout")
	ErrQueryFailed = errors.New("dns: query failed")
)

// DNSQuerier 抽象 DNS 查询能力，便于单元测试注入 mock。
// *net.Resolver 天然实现该接口。
type DNSQuerier interface {
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
}

// ResolverConfig 是 Resolver 的配置。
type ResolverConfig struct {
	Timeout time.Duration // 单次尝试超时，<=0 默认 5s
	Retries int           // 临时性错误重试次数，<0 按 0 处理；0 表示不重试
	Servers []string      // 自定义 DNS 服务器列表（空 = 使用系统 DNS）
	Querier DNSQuerier    // 测试注入；nil 时按 Servers 构造默认实现
}

// Resolver 负责单个候选域名的 DNS 解析（A/AAAA + CNAME），含超时与重试。
type Resolver struct {
	timeout  time.Duration
	retries  int
	resolver DNSQuerier
}

// NewResolver 创建 Resolver。
func NewResolver(cfg ResolverConfig) *Resolver {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	retries := cfg.Retries
	if retries < 0 {
		retries = 0
	}

	var q DNSQuerier
	switch {
	case cfg.Querier != nil:
		q = cfg.Querier
	case len(cleanServers(cfg.Servers)) > 0:
		q = newCustomResolver(cleanServers(cfg.Servers))
	default:
		q = net.DefaultResolver
	}

	return &Resolver{timeout: timeout, retries: retries, resolver: q}
}

// Query 解析单个候选域名。返回的 entry 已拆分 IPv4/IPv6 并去重排序；
// CNAME 仅在规范化后与查询域名不同才写入。
// 错误用 ErrNotFound / ErrTimeout / ErrQueryFailed 包装；父 context 取消时返回 ctx.Err()。
func (r *Resolver) Query(ctx context.Context, domain string) (*result.SubdomainEntry, error) {
	start := time.Now()
	attempts := r.retries + 1
	var lastErr error

	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		entry, err := r.queryOnce(ctx, domain, start)
		if err == nil {
			return entry, nil
		}

		// 父 context 已结束（任务超时/取消）时直接返回，不做重试也不归类为查询超时
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		lastErr = err
		if errors.Is(err, ErrNotFound) {
			// NXDOMAIN 是确定性的“不存在”，不重试
			return nil, err
		}
		// 超时与其他失败都属于可重试的临时错误
	}

	return nil, lastErr
}

// queryOnce 执行一次解析尝试（单次尝试有独立的超时预算，A/AAAA 与 CNAME 共享）。
func (r *Resolver) queryOnce(ctx context.Context, domain string, start time.Time) (*result.SubdomainEntry, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	ips, err := r.resolver.LookupIP(attemptCtx, "ip", domain)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attemptCtx.Err() != nil || isTimeoutErr(err) {
			return nil, fmt.Errorf("%w: %v", ErrTimeout, err)
		}
		if isNotFoundErr(err) {
			return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrQueryFailed, err)
	}

	// CNAME 非必需：查询失败忽略；无 CNAME 时 LookupCNAME 返回查询域名本身，需比较后再写入
	cname := ""
	if c, cnameErr := r.resolver.LookupCNAME(attemptCtx, domain); cnameErr == nil {
		if normalizeName(c) != normalizeName(domain) {
			cname = strings.TrimSuffix(strings.TrimSpace(c), ".")
		}
	}

	v4, v6 := splitIPs(ips)
	if len(v4) == 0 && len(v6) == 0 {
		return nil, fmt.Errorf("%w: no addresses returned", ErrQueryFailed)
	}

	return &result.SubdomainEntry{
		Subdomain: domain,
		IPv4:      v4,
		IPv6:      v6,
		CNAME:     cname,
		RTT:       int64(time.Since(start)),
	}, nil
}

// 判断错误类型
func isNotFoundErr(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.IsNotFound
	}
	return false
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.IsTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}

// normalizeName 规范化域名用于比较（小写、去尾点）。
func normalizeName(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// splitIPs 把解析结果拆分为 IPv4/IPv6 两个去重、排序后的字符串列表。
func splitIPs(ips []net.IP) (v4, v6 []string) {
	seen4 := make(map[string]struct{})
	seen6 := make(map[string]struct{})
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		if v := ip.To4(); v != nil {
			s := v.String()
			if _, ok := seen4[s]; !ok {
				seen4[s] = struct{}{}
				v4 = append(v4, s)
			}
			continue
		}
		if v := ip.To16(); v != nil {
			s := v.String()
			if _, ok := seen6[s]; !ok {
				seen6[s] = struct{}{}
				v6 = append(v6, s)
			}
		}
	}
	sort.Strings(v4)
	sort.Strings(v6)
	return v4, v6
}

// cleanServers 去掉空白与空项。
func cleanServers(servers []string) []string {
	var out []string
	for _, s := range servers {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// newCustomResolver 构造直接向指定 DNS 服务器查询的 *net.Resolver。
// Dial 必须尊重 network 参数（"udp"/"tcp"）以支持 UDP→TCP 回退；
// 多 server 按顺序失败切换。
func newCustomResolver(servers []string) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial:     newDNSServerDial(servers),
	}
}

// newDNSServerDial 返回按顺序尝试多个 DNS 服务器的 Dial 函数（测试可直接调用）。
func newDNSServerDial(servers []string) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		d := &net.Dialer{}
		var lastErr error
		for _, server := range cleanServers(servers) {
			addr := dialAddr(server)
			conn, err := d.DialContext(ctx, network, addr)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("no dns servers configured")
		}
		return nil, lastErr
	}
}

// dialAddr 把服务器地址规范化为 host:port（默认 53）；已带端口则原样返回。
func dialAddr(server string) string {
	server = strings.TrimSpace(server)
	if _, _, err := net.SplitHostPort(server); err == nil {
		return server
	}
	return net.JoinHostPort(server, "53")
}
