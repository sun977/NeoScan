// Package vuln 实现基于 Nuclei 的漏洞扫描器（VulnScanner）。
//
// Phase 1：外部 nuclei 二进制封装（运行机需安装 nuclei >= v3 + 模板目录）。
// 依赖本包下 engine/result 子包，不 import 其他扫描器的内部包，
// 也不被其他扫描器 import（原子扫描器隔离原则）。
// 注意：Nuclei 自定义 YAML POC 通过 --templates 传入；非 YAML 的脚本型 POC 属于后续独立的
// PocScanner（TaskTypePocScan / pocScan），不在本包实现。
// 设计文档：docs/原子模块设计/漏洞扫描设计/VulnScanner模块设计文档.md
package vuln

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"neoagent/internal/core/model"
	"neoagent/internal/core/scanner/vuln/engine"
	"neoagent/internal/core/scanner/vuln/result"
)

const (
	defaultNucleiPath     = "nuclei"
	defaultRateLimit      = 150
	defaultConcurrency    = 25
	defaultRequestTimeout = 10 * time.Second
	defaultRetries        = 1
)

var defaultSeverity = []string{"medium", "high", "critical"}

// VulnScanner 是基于 Nuclei 的漏洞扫描器，实现 runner.Runner 接口。
type VulnScanner struct {
	// newEngine 允许测试注入 fake Engine（生产路径使用 BinaryEngine）。
	newEngine func(nucleiPath string) engine.Engine
}

// NewVulnScanner 创建 VulnScanner（Phase 1：外部 nuclei 二进制封装）。
func NewVulnScanner() *VulnScanner {
	return &VulnScanner{
		newEngine: func(nucleiPath string) engine.Engine {
			return engine.NewBinaryEngine(nucleiPath)
		},
	}
}

// Name 返回扫描器对应的任务类型（Nuclei 漏洞扫描）。
func (s *VulnScanner) Name() model.TaskType {
	return model.TaskTypeVulnScan
}

// vulnOptions 是从 task.Params 解析出的扫描参数。
type vulnOptions struct {
	NucleiPath         string
	Templates          []string
	Severity           []string
	Tags               []string
	ExcludeTags        []string
	RateLimit          int
	Concurrency        int
	RequestTimeout     time.Duration
	Retries            int
	Progress           bool
	ExtraArgs          []string
	CustomPocTemplates string
}

func defaultVulnOptions() *vulnOptions {
	return &vulnOptions{
		NucleiPath:     defaultNucleiPath,
		Severity:       append([]string(nil), defaultSeverity...),
		RateLimit:      defaultRateLimit,
		Concurrency:    defaultConcurrency,
		RequestTimeout: defaultRequestTimeout,
		Retries:        defaultRetries,
	}
}

func parseVulnOptions(params map[string]interface{}) *vulnOptions {
	opts := defaultVulnOptions()
	if params == nil {
		return opts
	}

	if v := paramString(params, "nuclei_path"); v != "" {
		opts.NucleiPath = v
	}
	if v := normalizeList(paramStringList(params, "templates"), false); len(v) > 0 {
		opts.Templates = v
	}
	if v := normalizeList(paramStringList(params, "severity"), true); len(v) > 0 {
		opts.Severity = v
	}
	opts.Tags = normalizeList(paramStringList(params, "tags"), true)
	opts.ExcludeTags = normalizeList(paramStringList(params, "exclude_tags"), true)

	if v := paramInt(params, "rate_limit", opts.RateLimit); v > 0 {
		opts.RateLimit = v
	}
	if v := paramInt(params, "concurrency", opts.Concurrency); v > 0 {
		opts.Concurrency = v
	}
	if v := paramInt(params, "retries", opts.Retries); v >= 0 {
		opts.Retries = v
	}
	if v := paramDurationSeconds(params, "request_timeout", opts.RequestTimeout); v > 0 {
		opts.RequestTimeout = v
	}
	opts.Progress = paramBool(params, "progress", opts.Progress)
	opts.ExtraArgs = paramStringList(params, "extra_args")
	if v := paramString(params, "custom_template_dir"); v != "" {
		opts.CustomPocTemplates = v
	}
	return opts
}

// resolveTemplateAliases 处理逻辑别名：
//   - "cves" → 追加 tag "cve"（不调用 -t；Nuclei 用 -tags 过滤 cvE 模板）
//   - "custom_pocs" → 使用 custom_template_dir（默认 nuclei-templates/custom）作为 -t
//   - 其余 token 原样作为 -t（文件/目录/URL）
func resolveTemplateAliases(opts *vulnOptions) {
	var templates []string
	var derivedTags []string
	for _, token := range opts.Templates {
		t := strings.TrimSpace(token)
		if t == "" {
			continue
		}
		switch strings.ToLower(t) {
		case "cves":
			derivedTags = append(derivedTags, "cve")
		case "custom_pocs":
			dir := strings.TrimSpace(opts.CustomPocTemplates)
			if dir == "" {
				dir = "nuclei-templates/custom"
			}
			templates = append(templates, dir)
		default:
			templates = append(templates, t)
		}
	}
	opts.Templates = templates
	if len(derivedTags) > 0 {
		opts.Tags = normalizeList(append(opts.Tags, derivedTags...), true)
	}
}

// Run 执行一次 Nuclei 漏洞扫描。
func (s *VulnScanner) Run(ctx context.Context, task *model.Task) (results []*model.TaskResult, err error) {
	startTime := time.Now()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("VulnScanner panic recovered: %v", r)
		}
	}()

	if task == nil {
		return nil, fmt.Errorf("task is nil")
	}

	opts := parseVulnOptions(task.Params)
	target := strings.TrimSpace(task.Target)
	if target == "" {
		return nil, fmt.Errorf("target is required")
	}
	resolveTemplateAliases(opts)

	if opts.Progress {
		fmt.Fprintf(os.Stderr, "[*] Vuln scan: %s (nuclei=%s, templates=%v, severity=%v, tags=%v)\n",
			target, opts.NucleiPath, opts.Templates, opts.Severity, opts.Tags)
	}

	eng := s.newEngine(opts.NucleiPath)
	if err := eng.Check(ctx); err != nil {
		return nil, err
	}

	outcome, err := eng.Scan(ctx, engine.ScanRequest{
		Targets:     []string{target},
		Templates:   opts.Templates,
		Severity:    opts.Severity,
		Tags:        opts.Tags,
		ExcludeTags: opts.ExcludeTags,
		RateLimit:   opts.RateLimit,
		Concurrency: opts.Concurrency,
		Timeout:     opts.RequestTimeout,
		Retries:     opts.Retries,
		ExtraArgs:   opts.ExtraArgs,
	})
	if err != nil {
		return nil, err
	}
	if outcome == nil {
		outcome = &engine.ScanOutcome{}
	}

	res := result.NewVulnScanResult(target)
	for _, f := range outcome.Findings {
		res.Add(f)
	}
	res.Sort()
	res.Finish()
	res.Stats.Targets = 1
	res.Stats.OutputLines = outcome.OutputLines
	res.Stats.SkippedLines = outcome.SkippedLines
	res.Stats.DurationMs = time.Since(startTime).Milliseconds()
	res.Stats.Findings = len(res.Findings)

	if opts.Progress {
		fmt.Fprintf(os.Stderr, "[+] Vuln scan done: %d finding(s) (parsed=%d skipped=%d)\n",
			len(res.Findings), outcome.OutputLines, outcome.SkippedLines)
	}

	return []*model.TaskResult{{
		TaskID:      task.ID,
		Status:      model.TaskStatusSuccess,
		Result:      res,
		ExecutedAt:  startTime,
		CompletedAt: time.Now(),
	}}, nil
}

// ── 参数解析辅助 ────────────────────────────────────────────────────────────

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

// paramDurationSeconds 支持数值（秒）与 duration 字符串（如 "10s"）。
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
		return splitList(t)
	case []string:
		return t
	case []interface{}:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, fmt.Sprint(item))
		}
		return out
	}
	return nil
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// normalizeList 拆分含逗号的条目、trim、可选转小写、去重（保持首次出现顺序）。
func normalizeList(items []string, lower bool) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		for _, part := range strings.Split(item, ",") {
			p := strings.TrimSpace(part)
			if lower {
				p = strings.ToLower(p)
			}
			if p == "" {
				continue
			}
			if _, exists := seen[p]; exists {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}
