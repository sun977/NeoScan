// Package result 定义 VulnScanner（Nuclei 模板漏洞扫描）的输出数据结构。
// 此包仅供 scanner/vuln 包内部使用（原子扫描器隔离原则）。
package result

import (
	"sort"
	"strings"
	"time"
)

// VulnFinding 单条漏洞发现结果。
// 字段命名与 Master ETL 的 VulnFindingAttributes.Findings 对齐
// （id/cve/name/type/severity/description/solution/reference/ip/port/url/target_type/evidence），
// 便于后续 Master 侧 1b ETL 接线直接映射。
type VulnFinding struct {
	ID               string   `json:"id"`                          // Nuclei template-id
	TemplatePath     string   `json:"template_path,omitempty"`     // 模板路径
	Name             string   `json:"name"`                        // 漏洞名称（info.name）
	Type             string   `json:"type,omitempty"`              // http/network/dns/file/...
	Severity         string   `json:"severity"`                    // critical/high/medium/low/info/unknown（小写）
	Description      string   `json:"description,omitempty"`       // 描述
	Solution         string   `json:"solution,omitempty"`          // 修复建议（info.remediation）
	Reference        string   `json:"reference,omitempty"`         // 参考链接（多个用 ", " 连接）
	CVE              string   `json:"cve,omitempty"`               // 首个 CVE 编号
	CVEIDs           []string `json:"cve_ids,omitempty"`           // 全部 CVE 编号
	IP               string   `json:"ip,omitempty"`                // 命中 IP
	Port             int      `json:"port,omitempty"`              // 命中端口（从 matched-at/URL 解析）
	URL              string   `json:"url,omitempty"`               // 命中 URL（matched-at）
	Host             string   `json:"host,omitempty"`              // 命中主机
	TargetType       string   `json:"target_type,omitempty"`       // web/service/host
	MatchedAt        string   `json:"matched_at,omitempty"`        // 原始 matched-at
	ExtractedResults []string `json:"extracted_results,omitempty"` // 提取到的结果
	Tags             []string `json:"tags,omitempty"`              // 模板标签
	Timestamp        string   `json:"timestamp,omitempty"`         // Nuclei 输出时间戳
	CurlCommand      string   `json:"curl_command,omitempty"`      // 复现命令
	Evidence         string   `json:"evidence,omitempty"`          // 紧凑证据摘要（截断后的 extracted/request/response）
	Confidence       float64  `json:"confidence,omitempty"`        // 预留置信度（Phase 1 不臆造）
}

// String 实现 fmt.Stringer。
func (f *VulnFinding) String() string {
	if f == nil {
		return ""
	}
	return f.ID + " " + f.Name
}

// ScanStats 扫描统计信息。
type ScanStats struct {
	Targets      int   `json:"targets"`       // 扫描目标数
	Findings     int   `json:"findings"`      // 漏洞发现数（去重后）
	OutputLines  int   `json:"output_lines"`  // 解析成功的 JSONL 行数
	SkippedLines int   `json:"skipped_lines"` // 跳过的非 JSON/解析失败行数
	DurationMs   int64 `json:"duration_ms"`   // 扫描耗时（毫秒）
}

// VulnScanResult 是 VulnScanner 单次扫描的完整结果，实现 reporter.TabularData 接口。
type VulnScanResult struct {
	Target    string         `json:"target"`
	StartTime time.Time      `json:"start_time"`
	EndTime   time.Time      `json:"end_time,omitempty"`
	Findings  []*VulnFinding `json:"findings"`
	Stats     ScanStats      `json:"stats"`

	// seen 用于 Add 去重（不序列化）。
	seen map[string]struct{}
}

// NewVulnScanResult 创建空的 VulnScanResult。
func NewVulnScanResult(target string) *VulnScanResult {
	return &VulnScanResult{
		Target:    target,
		StartTime: time.Now(),
		Findings:  make([]*VulnFinding, 0),
		seen:      make(map[string]struct{}),
	}
}

// findingKey 生成去重键：template-id + host + matched-at。
func findingKey(f *VulnFinding) string {
	return f.ID + "|" + f.Host + "|" + f.MatchedAt
}

// Add 追加一条发现结果（按 template-id+host+matched-at 去重）。
// 线程安全由调用方保证（VulnScanner 单 goroutine 汇总）。
func (r *VulnScanResult) Add(f *VulnFinding) bool {
	if f == nil {
		return false
	}
	if r.seen == nil {
		r.seen = make(map[string]struct{})
		for _, existing := range r.Findings {
			if existing != nil {
				r.seen[findingKey(existing)] = struct{}{}
			}
		}
	}
	key := findingKey(f)
	if _, exists := r.seen[key]; exists {
		return false
	}
	r.seen[key] = struct{}{}
	r.Findings = append(r.Findings, f)
	r.Stats.Findings = len(r.Findings)
	return true
}

// severityRank 严重程度排序权重（高→低）。
func severityRank(severity string) int {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical":
		return 5
	case "high":
		return 4
	case "medium":
		return 3
	case "low":
		return 2
	case "info":
		return 1
	default:
		return 0
	}
}

// Sort 按严重程度（高→低）排序，同级按 template-id、host、matched-at 排序，保证输出确定性。
func (r *VulnScanResult) Sort() {
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		ra, rb := severityRank(a.Severity), severityRank(b.Severity)
		if ra != rb {
			return ra > rb
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		return a.MatchedAt < b.MatchedAt
	})
}

// Finish 标记扫描结束时间并同步 Findings 计数。
func (r *VulnScanResult) Finish() {
	r.EndTime = time.Now()
	r.Stats.Findings = len(r.Findings)
}

// Headers 实现 reporter.TabularData 接口。
func (r *VulnScanResult) Headers() []string {
	return []string{"TemplateID", "Severity", "Name", "Host", "MatchedAt"}
}

// Rows 实现 reporter.TabularData 接口。
func (r *VulnScanResult) Rows() [][]string {
	rows := make([][]string, 0, len(r.Findings))
	for _, f := range r.Findings {
		if f == nil {
			continue
		}
		host := f.Host
		if host == "" {
			host = "-"
		}
		matchedAt := f.MatchedAt
		if matchedAt == "" {
			matchedAt = "-"
		}
		name := f.Name
		if name == "" {
			name = "-"
		}
		rows = append(rows, []string{f.ID, f.Severity, name, host, matchedAt})
	}
	return rows
}
