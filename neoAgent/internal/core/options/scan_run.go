package options

import (
	"fmt"
)

// ScanRunOptions 定义 run 命令的参数 (Core Level)
// 这个结构体用于将 CLI 参数传递给 Pipeline
type ScanRunOptions struct {
	Target      string
	Concurrency int
	PortRange   string
	ShowSummary bool

	// 爆破相关选项
	EnableBrute bool   // --brute
	BruteUsers  string // --users
	BrutePass   string // --pass

	// Web 扫描相关选项
	NoWeb         bool  // --no-web (默认自动扫描 Web，此标志用于禁用)
	WebScreenshot bool  // --screenshot (默认关闭，需显式开启)
	WebCrawl      *bool // nil = 未指定，交给自动判断；非 nil = 用户显式指定
	WebCrawlDepth int

	// 漏洞扫描（Nuclei）相关选项
	NoVuln        bool   // --no-vuln：禁用漏洞扫描（全量模式默认启用；nuclei 不可用时告警跳过）
	VulnTemplates string // --vuln-templates：模板路径/目录（逗号分隔）
	VulnSeverity  string // --vuln-severity：漏洞等级过滤
	NucleiPath    string // --nuclei-path：nuclei 可执行文件路径
	VulnTags      string // --vuln-tags：显式模板标签（覆盖自动推导）
	AutoTags      bool   // --auto-tags：由 WebResults.TechStack 推导 Nuclei tags（默认 true）
}

func NewScanRunOptions() *ScanRunOptions {
	return &ScanRunOptions{
		Concurrency:   10,        // 默认 10 个 IP 并发
		PortRange:     "top1000", // 默认 top1000
		EnableBrute:   false,     // 默认关闭爆破
		NoWeb:         false,     // 默认开启 Web 扫描
		WebScreenshot: false,     // 默认关闭截图
		VulnSeverity:  "medium,high,critical",
		NucleiPath:    "nuclei",
		AutoTags:      true,
	}
}

func (o *ScanRunOptions) Validate() error {
	if o.Target == "" {
		return fmt.Errorf("target is required")
	}
	return nil
}
