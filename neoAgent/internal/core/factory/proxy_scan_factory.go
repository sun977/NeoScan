package factory

import (
	"neoagent/internal/core/scanner/proxy_scan"
)

// NewProxyScanScanner 创建代理服务探测扫描器（proxy_scan 占位骨架；与 TaskTypeProxy
// 「Agent 自身启动代理/端口转发服务」是不同能力，后者当前也仅有占位命令）。
// 当前逻辑未实现，Run 会返回明确“未实现”错误；
// 待发现/验证逻辑完成后，在 RunnerManager 注册即可自动上报 proxyScan 能力。
func NewProxyScanScanner() *proxy_scan.ProxyScanScanner {
	return proxy_scan.NewProxyScanScanner()
}
