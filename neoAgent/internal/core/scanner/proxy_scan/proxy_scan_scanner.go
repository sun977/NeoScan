// Package proxy_scan 实现「目标主机代理服务发现/验证扫描」（proxy_scan）的独立能力骨架。
//
// 与 TaskTypeProxy（Agent 自身启动 SOCKS5/HTTP 代理或端口转发服务）不同：
// proxy_scan 是「对上游已筛出的疑似代理地址候选做确认/验证」的能力，对应 Master 的 proxyScan。
//
// 当前阶段：仅搭建独立能力骨架并保留占位符，具体代理确认/验证/匿名性判定逻辑
// 待方案讨论确认后实现（设计提案见 docs/原子模块设计/代理扫描设计/ProxyScan模块设计文档.md）。
// 在此之前：
//   - Run 返回明确“未实现”错误（绝不假装成功）；
//   - 已注册到 RunnerManager → 会向 Master 上报 proxyScan 能力（独立功能，不接入 scan run/pipeline）；
//     因此在确认/验证逻辑实现前，Master 下发该任务会在执行时收到明确“未实现”错误。
//
// 依赖本包自身实现，不与其他扫描器共享内部实现（原子扫描器隔离原则）。
package proxy_scan

import (
	"context"
	"fmt"

	"neoagent/internal/core/model"
)

// ProxyScanScanner 是目标代理服务发现扫描器（占位骨架），实现 runner.Runner 接口。
type ProxyScanScanner struct{}

// NewProxyScanScanner 创建 ProxyScanScanner。
func NewProxyScanScanner() *ProxyScanScanner {
	return &ProxyScanScanner{}
}

// Name 返回扫描器对应的任务类型。
func (s *ProxyScanScanner) Name() model.TaskType {
	return model.TaskTypeProxyScan
}

// Run 执行代理服务发现扫描（当前为占位实现）。
//
// TODO（方案评审确认后实现）：
//  1. 解析 task.Params：proxy_ports / threads / timeout / proxy_types / test_url / progress
//  2. 候选端口探测：HTTP(S) 代理（绝对 URI 请求 / CONNECT 方法）、SOCKS4/SOCKS5 握手识别代理类型
//  3. 可用性验证：通过可配置 test_url 获取出口 IP，确认代理真实可用（避免 HTTP 服务误报）
//  4. 匿名性判定：透明/匿名/高匿（基于代理响应头 Via/X-Forwarded-For 与出口 IP 对比）
//  5. 结果模型：字段对齐 Master ETL ProxyDetectionAttributes（ip/port/type/open/auth_required/banner/latency）
//  6. 并发控制（AdaptiveLimiter/Worker 池）、超时/取消、去重排序、reporter.TabularData
//  7. 接入：factory + RunnerManager 注册（注册后 TaskSupport 自动上报 proxyScan）+ CLI scan proxy_scan
func (s *ProxyScanScanner) Run(ctx context.Context, task *model.Task) ([]*model.TaskResult, error) {
	return nil, fmt.Errorf("proxy_scan is not implemented yet: proxy discovery/verification logic placeholder")
}
