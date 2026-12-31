package options

import (
	"fmt"
	"strings"
	"time"

	"neoagent/internal/core/model"
)

// ProxyScanOptions 是 proxy_scan（目标代理服务探测扫描）的 CLI 参数集合。
// 默认值对齐 docs/neoAgent功能设计说明v1.0.md §3.1.7 代理扫描功能(proxy_scan)。
// 注意：与 ProxyOptions（Agent 自身启动代理/端口转发服务，TaskTypeProxy）是不同能力。
type ProxyScanOptions struct {
	Target     string
	Ports      string // 候选代理端口（逗号分隔）
	Threads    int
	Timeout    int    // 连接/验证超时（秒）
	ProxyTypes string // 探测的代理类型（http,https,socks4,socks5）
	TestURL    string // 代理验证使用的测试 URL
	Quiet      bool
	Output     OutputOptions
}

func NewProxyScanOptions() *ProxyScanOptions {
	return &ProxyScanOptions{
		Ports:      "8080,3128,1080,8888",
		Threads:    50,
		Timeout:    10,
		ProxyTypes: "http,https,socks4,socks5",
		TestURL:    "http://httpbin.org/ip",
	}
}

func (o *ProxyScanOptions) Validate() error {
	if strings.TrimSpace(o.Target) == "" {
		return fmt.Errorf("target is required")
	}
	if strings.TrimSpace(o.Ports) == "" {
		return fmt.Errorf("ports is required")
	}
	if strings.TrimSpace(o.ProxyTypes) == "" {
		return fmt.Errorf("proxy-types is required")
	}
	if o.Threads <= 0 {
		return fmt.Errorf("threads must be > 0")
	}
	if o.Timeout <= 0 {
		return fmt.Errorf("timeout must be > 0")
	}
	return nil
}

func (o *ProxyScanOptions) ToTask() *model.Task {
	task := model.NewTask(model.TaskTypeProxyScan, o.Target)
	task.Timeout = 30 * time.Minute

	p := task.Params
	p["proxy_ports"] = o.Ports
	p["threads"] = o.Threads
	p["timeout"] = o.Timeout
	p["proxy_types"] = o.ProxyTypes
	p["test_url"] = o.TestURL
	// 实时进度/过程输出：CLI 默认开启，-q 关闭；server 模式不经过 ToTask，
	// 参数缺省为 false，零侵入。
	p["progress"] = !o.Quiet

	o.Output.ApplyToParams(p)

	return task
}
