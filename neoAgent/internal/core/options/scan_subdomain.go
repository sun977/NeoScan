package options

import (
	"fmt"
	"strings"
	"time"

	"neoagent/internal/core/model"
)

// SubdomainScanOptions 是 subdomain 任务的 CLI 参数集合。
// 字典/输出/静态参数与 DirScanner 保持相同习惯；Task.Params key 统一使用下划线。
type SubdomainScanOptions struct {
	Domain string

	Wordlists    string // -w/--wordlists：追加自定义字典（逗号分隔多个路径）
	NoBuiltin    bool   // --no-builtin：跳过内置字典
	Threads      int    // --threads
	Timeout      int    // --timeout：单次 DNS 查询超时（秒）
	Retries      int    // --retries：临时性 DNS 错误重试次数
	KeepWildcard bool   // --keep-wildcard：保留泛解析命中并标记
	DNSServers   string // --dns-server：自定义 DNS 服务器（逗号分隔，默认空=系统 DNS）
	Quiet        bool   // -q/--quiet：关闭过程输出

	Output OutputOptions
}

func NewSubdomainScanOptions() *SubdomainScanOptions {
	return &SubdomainScanOptions{
		Threads: 10,
		Timeout: 5,
		Retries: 1,
	}
}

func (o *SubdomainScanOptions) Validate() error {
	if strings.TrimSpace(o.Domain) == "" {
		return fmt.Errorf("domain is required")
	}
	if o.Threads <= 0 {
		return fmt.Errorf("threads must be > 0")
	}
	if o.Timeout <= 0 {
		return fmt.Errorf("timeout must be > 0")
	}
	if o.Retries < 0 {
		return fmt.Errorf("retries must be >= 0")
	}
	return nil
}

func (o *SubdomainScanOptions) ToTask() *model.Task {
	task := model.NewTask(model.TaskTypeSubdomain, o.Domain)
	task.Timeout = 1 * time.Hour

	p := task.Params
	if o.Wordlists != "" {
		p["wordlists"] = o.Wordlists
	}
	p["skip_builtin"] = o.NoBuiltin
	p["threads"] = o.Threads
	p["timeout"] = o.Timeout
	p["retries"] = o.Retries
	p["keep_wildcard"] = o.KeepWildcard
	if o.DNSServers != "" {
		p["dns_server"] = o.DNSServers
	}
	// 实时进度/过程输出：CLI 默认开启，-q 关闭；server 模式不经过 ToTask，
	// 参数缺省为 false，零侵入（与 DirScanner 约定一致）。
	p["progress"] = !o.Quiet

	o.Output.ApplyToParams(p)

	return task
}
