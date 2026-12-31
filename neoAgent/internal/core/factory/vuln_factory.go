package factory

import (
	"neoagent/internal/core/scanner/vuln"
)

// NewVulnScanner 创建 Nuclei 漏洞扫描器（外部 nuclei 二进制封装）。
// 签名无参数，与 RunnerManager 的注册调用一致（原子扫描器隔离原则）。
func NewVulnScanner() *vuln.VulnScanner {
	return vuln.NewVulnScanner()
}
