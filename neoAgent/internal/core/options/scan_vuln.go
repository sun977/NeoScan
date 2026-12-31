package options

import (
	"fmt"
	"strings"
	"time"

	"neoagent/internal/core/model"
)

// VulnScanOptions 是 vuln 任务的 CLI 参数集合（Phase 5.2：Nuclei 外部二进制封装）。
type VulnScanOptions struct {
	Target      string
	Templates   string // 模板路径/目录（逗号分隔；支持 cves / custom_pocs 逻辑别名）
	Severity    string // 漏洞等级过滤
	Tags        string // 模板标签过滤
	NucleiPath  string // nuclei 可执行文件路径
	RateLimit   int    // 每秒请求数（-rl）
	Concurrency int    // 模板并发数（-c）
	Timeout     int    // 单请求超时（秒，-timeout；写入 params["request_timeout"]）
	Retries     int    // 请求重试次数（-retries）
	Quiet       bool   // 关闭过程输出
	Output      OutputOptions
}

func NewVulnScanOptions() *VulnScanOptions {
	return &VulnScanOptions{
		Severity:    "medium,high,critical",
		NucleiPath:  "nuclei",
		RateLimit:   150,
		Concurrency: 25,
		Timeout:     10,
		Retries:     1,
	}
}

func (o *VulnScanOptions) Validate() error {
	if strings.TrimSpace(o.Target) == "" {
		return fmt.Errorf("target is required")
	}
	if o.RateLimit <= 0 {
		return fmt.Errorf("rate-limit must be > 0")
	}
	if o.Concurrency <= 0 {
		return fmt.Errorf("concurrency must be > 0")
	}
	if o.Timeout <= 0 {
		return fmt.Errorf("timeout must be > 0")
	}
	if o.Retries < 0 {
		return fmt.Errorf("retries must be >= 0")
	}
	return nil
}

func (o *VulnScanOptions) ToTask() *model.Task {
	task := model.NewTask(model.TaskTypeVulnScan, o.Target)
	task.Timeout = 1 * time.Hour

	p := task.Params
	if o.Templates != "" {
		p["templates"] = o.Templates
	}
	if o.Severity != "" {
		p["severity"] = o.Severity
	}
	if o.Tags != "" {
		p["tags"] = o.Tags
	}
	if o.NucleiPath != "" {
		p["nuclei_path"] = o.NucleiPath
	}
	p["rate_limit"] = o.RateLimit
	p["concurrency"] = o.Concurrency
	p["request_timeout"] = o.Timeout
	p["retries"] = o.Retries
	// 实时进度/过程输出：CLI 默认开启，-q 关闭；server 模式不经过 ToTask，
	// 参数缺省为 false，零侵入（与其它扫描器约定一致）。
	p["progress"] = !o.Quiet

	o.Output.ApplyToParams(p)

	return task
}
