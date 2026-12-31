// Package engine 提供 VulnScanner（Nuclei）的执行引擎抽象与外部二进制封装。
// 此包仅供 scanner/vuln 包内部使用（原子扫描器隔离原则）。
package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"neoagent/internal/core/scanner/vuln/result"
)

const (
	// maxEvidenceSection 单段（extracted/request/response）证据截断长度。
	maxEvidenceSection = 2048
	// maxEvidenceTotal 总证据截断长度。
	maxEvidenceTotal = 4096
)

// ScanRequest 是一次 Nuclei 扫描请求。
type ScanRequest struct {
	Targets     []string
	Templates   []string
	Severity    []string
	Tags        []string
	ExcludeTags []string
	RateLimit   int
	Concurrency int
	Timeout     time.Duration // 单请求超时（nuclei -timeout，按秒传）
	Retries     int
	ExtraArgs   []string
}

// ScanOutcome 是引擎执行后的原始产出统计。
type ScanOutcome struct {
	Findings     []*result.VulnFinding
	OutputLines  int // 成功解析的 JSONL 行数
	SkippedLines int // 非 JSON / 解析失败的行数
}

// Engine 抽象漏洞扫描引擎，便于未来从外部二进制切换为库嵌入/内嵌二进制而不改 Scanner/CLI/Dispatcher。
type Engine interface {
	Name() string
	// Check 检查引擎可用性（可执行文件/模板等），用于 fail fast。
	Check(ctx context.Context) error
	// Scan 执行扫描并返回 findings。
	Scan(ctx context.Context, req ScanRequest) (*ScanOutcome, error)
}

// ── Nuclei JSONL 解析 ────────────────────────────────────────────────────────

// stringList 兼容 string / []string / null 的 JSON 字段（Nuclei 模板字段在不同版本中形态可能不同）。
type stringList []string

func (s *stringList) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	switch {
	case strings.HasPrefix(trimmed, "["):
		var arr []string
		if err := json.Unmarshal(data, &arr); err != nil {
			return err
		}
		*s = arr
		return nil
	case strings.HasPrefix(trimmed, "\""):
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			return err
		}
		*s = []string{str}
		return nil
	default:
		return fmt.Errorf("unsupported string list: %s", trimmed)
	}
}

type nucleiJSON struct {
	TemplateID   string `json:"template-id"`
	TemplatePath string `json:"template-path"`
	Info         struct {
		Name           string     `json:"name"`
		Severity       string     `json:"severity"`
		Description    string     `json:"description"`
		Remediation    string     `json:"remediation"`
		Reference      stringList `json:"reference"`
		Tags           stringList `json:"tags"`
		Classification struct {
			CVEID []string `json:"cve-id"`
		} `json:"classification"`
	} `json:"info"`
	Type             string     `json:"type"`
	Host             string     `json:"host"`
	MatchedAt        string     `json:"matched-at"`
	ExtractedResults stringList `json:"extracted-results"`
	Request          string     `json:"request"`
	Response         string     `json:"response"`
	IP               string     `json:"ip"`
	Timestamp        string     `json:"timestamp"`
	CurlCommand      string     `json:"curl-command"`
}

// ParseOutput 解析 Nuclei 的 JSONL 输出。
// 空行忽略；非 JSON / 无法解析的行计入 SkippedLines；其余有效 JSON 行转换为 VulnFinding。
func ParseOutput(r io.Reader) (*ScanOutcome, error) {
	out := &ScanOutcome{
		Findings: make([]*result.VulnFinding, 0),
	}
	scanner := bufio.NewScanner(r)
	// Nuclei 单行可能包含较大的 request/response，放宽单行上限。
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "{") {
			out.SkippedLines++
			continue
		}
		var raw nucleiJSON
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			out.SkippedLines++
			continue
		}
		out.OutputLines++
		out.Findings = append(out.Findings, raw.toFinding())
	}
	if err := scanner.Err(); err != nil {
		return out, err
	}
	return out, nil
}

func (j *nucleiJSON) toFinding() *result.VulnFinding {
	severity := strings.ToLower(strings.TrimSpace(j.Info.Severity))
	if severity == "" {
		severity = "unknown"
	}

	f := &result.VulnFinding{
		ID:               strings.TrimSpace(j.TemplateID),
		TemplatePath:     strings.TrimSpace(j.TemplatePath),
		Name:             strings.TrimSpace(j.Info.Name),
		Type:             strings.TrimSpace(j.Type),
		Severity:         severity,
		Description:      strings.TrimSpace(j.Info.Description),
		Solution:         strings.TrimSpace(j.Info.Remediation),
		Reference:        strings.Join(j.Info.Reference, ", "),
		CVEIDs:           j.Info.Classification.CVEID,
		IP:               strings.TrimSpace(j.IP),
		URL:              strings.TrimSpace(j.MatchedAt),
		Host:             strings.TrimSpace(j.Host),
		MatchedAt:        strings.TrimSpace(j.MatchedAt),
		ExtractedResults: j.ExtractedResults,
		Tags:             j.Info.Tags,
		Timestamp:        strings.TrimSpace(j.Timestamp),
		CurlCommand:      strings.TrimSpace(j.CurlCommand),
	}
	if len(f.CVEIDs) > 0 {
		f.CVE = f.CVEIDs[0]
	}
	f.Port = portFromMatchedAt(f.MatchedAt)
	f.TargetType = classifyTargetType(f.Type, f.MatchedAt)
	f.Evidence = buildEvidence(f.ExtractedResults, j.Request, j.Response)
	return f
}

func classifyTargetType(nucleiType, matchedAt string) string {
	switch strings.ToLower(strings.TrimSpace(nucleiType)) {
	case "http":
		return "web"
	case "network", "tcp", "udp", "ssl":
		return "service"
	case "dns", "file":
		return "host"
	}
	if u, err := url.Parse(strings.TrimSpace(matchedAt)); err == nil {
		switch strings.ToLower(u.Scheme) {
		case "http", "https":
			return "web"
		}
	}
	return "service"
}

func portFromMatchedAt(matchedAt string) int {
	s := strings.TrimSpace(matchedAt)
	if s == "" {
		return 0
	}
	if u, err := url.Parse(s); err == nil {
		if p := u.Port(); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				return n
			}
		}
		switch strings.ToLower(u.Scheme) {
		case "http":
			return 80
		case "https":
			return 443
		}
	}
	// 非 URL 的 host:port 形式（如 network 模板的 matched-at: "1.2.3.4:22"）
	if _, p, err := net.SplitHostPort(s); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	return 0
}

func buildEvidence(extracted []string, request, response string) string {
	var parts []string
	if len(extracted) > 0 {
		parts = append(parts, "extracted: "+truncate(strings.Join(extracted, ", "), maxEvidenceSection))
	}
	if request != "" {
		parts = append(parts, "request: "+truncate(request, maxEvidenceSection))
	}
	if response != "" {
		parts = append(parts, "response: "+truncate(response, maxEvidenceSection))
	}
	return truncate(strings.Join(parts, "\n"), maxEvidenceTotal)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "...(truncated)"
}

// ── 外部 Nuclei 二进制引擎 ──────────────────────────────────────────────────

// BinaryEngine 调用外部 nuclei 可执行文件（不内嵌、不依赖 Go 库）。
// 运行机需安装 nuclei（建议 v3+）与模板目录；缺失时由 Check 返回明确错误。
type BinaryEngine struct {
	path string
}

// NewBinaryEngine 创建外部 nuclei 二进制引擎；path 为空时默认 "nuclei"（从 PATH 查找）。
func NewBinaryEngine(path string) *BinaryEngine {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "nuclei"
	}
	return &BinaryEngine{path: path}
}

func (e *BinaryEngine) Name() string { return "nuclei-binary" }

// Check 检查 nuclei 可执行文件是否存在且可执行。
func (e *BinaryEngine) Check(ctx context.Context) error {
	path := e.path
	if strings.TrimSpace(path) == "" {
		path = "nuclei"
	}
	if _, err := exec.LookPath(path); err != nil {
		return fmt.Errorf("nuclei binary not found (%q): install nuclei (>= v3) and make sure it is in PATH, or pass --nuclei-path / task param nuclei_path: %w", path, err)
	}
	return nil
}

// BuildArgs 根据 ScanRequest 构建 nuclei 命令行参数（导出供测试）。
func (e *BinaryEngine) BuildArgs(req ScanRequest) []string {
	args := []string{"-jsonl", "-silent", "-no-color", "-disable-update-check"}

	for _, target := range req.Targets {
		if t := strings.TrimSpace(target); t != "" {
			args = append(args, "-u", t)
		}
	}
	for _, template := range req.Templates {
		if t := strings.TrimSpace(template); t != "" {
			args = append(args, "-t", t)
		}
	}
	if s := joinNonEmpty(req.Severity); s != "" {
		args = append(args, "-severity", s)
	}
	if s := joinNonEmpty(req.Tags); s != "" {
		args = append(args, "-tags", s)
	}
	if s := joinNonEmpty(req.ExcludeTags); s != "" {
		args = append(args, "-etags", s)
	}
	if req.RateLimit > 0 {
		args = append(args, "-rl", strconv.Itoa(req.RateLimit))
	}
	if req.Concurrency > 0 {
		args = append(args, "-c", strconv.Itoa(req.Concurrency))
	}
	if req.Timeout > 0 {
		secs := int(req.Timeout.Seconds())
		if secs < 1 {
			secs = 1
		}
		args = append(args, "-timeout", strconv.Itoa(secs))
	}
	if req.Retries > 0 {
		args = append(args, "-retries", strconv.Itoa(req.Retries))
	}
	args = append(args, req.ExtraArgs...)
	return args
}

func joinNonEmpty(items []string) string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if s := strings.TrimSpace(it); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, ",")
}

// Scan 执行 nuclei 并解析 JSONL 输出。
func (e *BinaryEngine) Scan(ctx context.Context, req ScanRequest) (*ScanOutcome, error) {
	if len(req.Targets) == 0 {
		return nil, fmt.Errorf("nuclei: no targets provided")
	}
	if err := e.Check(ctx); err != nil {
		return nil, err
	}

	args := e.BuildArgs(req)
	cmd := exec.CommandContext(ctx, e.path, args...)
	// 子进程可能派生后代并继承 stdout：ctx 取消后 WaitDelay 能限制等待管道关闭的时间，
	// 避免超时/取消时卡死（实测 fake shell 脚本 sleep 子进程会占住管道）。
	cmd.WaitDelay = 1 * time.Second

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, fmt.Errorf("start nuclei (%s): %w", e.path, err)
	}

	type parseResult struct {
		out *ScanOutcome
		err error
	}
	parseCh := make(chan parseResult, 1)
	go func() {
		out, err := ParseOutput(pr)
		parseCh <- parseResult{out: out, err: err}
	}()

	waitErr := cmd.Wait()
	_ = pw.Close() // Wait 返回后关闭写端，让 ParseOutput 读到 EOF
	res := <-parseCh
	_ = pr.Close()

	out, parseErr := res.out, res.err

	// 任务被取消/超时：返回上下文错误（保留已解析的产出供调用方决定）。
	if ctx.Err() != nil {
		return out, ctx.Err()
	}

	if waitErr != nil {
		// Nuclei 在已产出结果的情况下也可能返回非零退出码；有有效输出时优先返回结果。
		if out != nil && (out.OutputLines > 0 || len(out.Findings) > 0) {
			return out, nil
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 1024 {
			msg = msg[:1024] + "..."
		}
		if msg != "" {
			return out, fmt.Errorf("nuclei failed: %w: %s", waitErr, msg)
		}
		return out, fmt.Errorf("nuclei failed: %w", waitErr)
	}
	if parseErr != nil {
		return out, fmt.Errorf("parse nuclei output: %w", parseErr)
	}
	return out, nil
}
