package factory

import (
	"neoagent/internal/core/scanner/subdomain"
)

// NewSubdomainScanner 创建一个标准的子域名扫描器。
// 签名无参数，与 RunnerManager 的注册调用一致（原子扫描器隔离原则）。
func NewSubdomainScanner() *subdomain.SubdomainScanner {
	return subdomain.NewSubdomainScanner()
}
