// Package result 定义 SubdomainScanner 的输出数据结构。
// 此包仅供 scanner/subdomain 包内部使用（原子扫描器隔离原则）。
package result

import (
	"sort"
	"strings"
	"time"
)

// SubdomainEntry 表示一条成功解析的子域名记录。
//
// IP 字段采用方案 B（IPv4/IPv6 拆分）：A/AAAA 分别存放，各自去重、排序。
// 不提供 IP/IPs 字段，避免“首选 IP”的隐含语义和 v4/v6 混杂。
type SubdomainEntry struct {
	Subdomain string   `json:"subdomain"`          // 完整子域名（如 api.example.com）
	IPv4      []string `json:"ipv4,omitempty"`     // IPv4 地址列表（去重、排序）
	IPv6      []string `json:"ipv6,omitempty"`     // IPv6 地址列表（去重、排序）
	CNAME     string   `json:"cname,omitempty"`    // CNAME 记录（如有）
	RTT       int64    `json:"rtt,omitempty"`      // 查询耗时（纳秒）
	Wildcard  bool     `json:"wildcard,omitempty"` // 是否命中泛解析特征（默认被过滤，仅 --keep-wildcard 时出现）
}

// String 实现 fmt.Stringer。
func (e *SubdomainEntry) String() string {
	if e == nil {
		return ""
	}
	return e.Subdomain
}

// ScanStats 扫描统计信息。
type ScanStats struct {
	TotalRequests  int `json:"total_requests"`  // 候选子域名数
	SuccessfulReqs int `json:"successful_reqs"` // 成功解析的候选数（过滤前）
	NotFoundReqs   int `json:"not_found_reqs"`  // NXDOMAIN 数（正常不存在，不计入失败）
	TimeoutReqs    int `json:"timeout_reqs"`    // 超时数
	FailedReqs     int `json:"failed_reqs"`     // 非 NXDOMAIN 的查询失败数（含超时/SERVFAIL/其他）
	WildcardReqs   int `json:"wildcard_reqs"`   // 命中泛解析特征的候选数
	FilteredReqs   int `json:"filtered_reqs"`   // 被泛解析过滤的数量（默认策略下等于 WildcardReqs）
	Found          int `json:"found"`           // 最终命中的子域名数（过滤后，等于 Entries 长度）
}

// SubdomainResult 是 SubdomainScanner 单次扫描的完整结果，实现 reporter.TabularData 接口。
type SubdomainResult struct {
	Domain    string            `json:"domain"`
	StartTime time.Time         `json:"start_time"`
	EndTime   time.Time         `json:"end_time,omitempty"`
	DictSize  int               `json:"dict_size"` // 字典总条目数
	Found     int               `json:"found"`     // 命中数量（过滤后）
	Entries   []*SubdomainEntry `json:"entries"`
	Stats     ScanStats         `json:"stats"`

	// seen 用于 Add 按子域名去重（不序列化）。
	seen map[string]struct{}
}

// NewSubdomainResult 创建空的 SubdomainResult。
func NewSubdomainResult(domain string, dictSize int) *SubdomainResult {
	return &SubdomainResult{
		Domain:    domain,
		StartTime: time.Now(),
		DictSize:  dictSize,
		Entries:   make([]*SubdomainEntry, 0),
		seen:      make(map[string]struct{}),
	}
}

// Add 追加一个命中结果；按 Subdomain 去重并更新 Found。
// 线程安全由调用方保证（SubdomainScanner 通过 channel 单 goroutine 汇总）。
func (r *SubdomainResult) Add(entry *SubdomainEntry) {
	if entry == nil || entry.Subdomain == "" {
		return
	}
	if r.seen == nil {
		r.seen = make(map[string]struct{})
		for _, e := range r.Entries {
			if e != nil {
				r.seen[e.Subdomain] = struct{}{}
			}
		}
	}
	if _, exists := r.seen[entry.Subdomain]; exists {
		return
	}
	r.seen[entry.Subdomain] = struct{}{}
	r.Entries = append(r.Entries, entry)
	r.Found = len(r.Entries)
}

// MarkWildcard 记录一次泛解析命中。filtered 为 true 时同时计入被过滤数量。
func (r *SubdomainResult) MarkWildcard(filtered bool) {
	r.Stats.WildcardReqs++
	if filtered {
		r.Stats.FilteredReqs++
	}
}

// Finish 标记扫描结束时间并同步 Found。
func (r *SubdomainResult) Finish() {
	r.Found = len(r.Entries)
	r.EndTime = time.Now()
}

// Sort 按 Subdomain 字典序排序，保证输出与测试的确定性。
func (r *SubdomainResult) Sort() {
	sort.SliceStable(r.Entries, func(i, j int) bool {
		return r.Entries[i].Subdomain < r.Entries[j].Subdomain
	})
}

// Headers 实现 reporter.TabularData 接口。
// IP 列把 IPv4 排在 IPv6 前面合并显示（仅展示层，不写回 JSON）。
func (r *SubdomainResult) Headers() []string {
	return []string{"Subdomain", "IP", "CNAME", "Wildcard"}
}

// Rows 实现 reporter.TabularData 接口。
func (r *SubdomainResult) Rows() [][]string {
	rows := make([][]string, 0, len(r.Entries))
	for _, e := range r.Entries {
		if e == nil {
			continue
		}
		ips := make([]string, 0, len(e.IPv4)+len(e.IPv6))
		ips = append(ips, e.IPv4...)
		ips = append(ips, e.IPv6...)
		ipText := strings.Join(ips, ", ")
		if ipText == "" {
			ipText = "-"
		}
		cname := e.CNAME
		if cname == "" {
			cname = "-"
		}
		wildcard := "-"
		if e.Wildcard {
			wildcard = "yes"
		}
		rows = append(rows, []string{e.Subdomain, ipText, cname, wildcard})
	}
	return rows
}
