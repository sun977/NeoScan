package scan

import (
	"context"
	"fmt"

	"neoagent/internal/core/options"
	"neoagent/internal/core/reporter"
	"neoagent/internal/core/runner"

	"github.com/spf13/cobra"
)

func NewProxyScanCmd() *cobra.Command {
	opts := options.NewProxyScanOptions()

	cmd := &cobra.Command{
		Use:   "proxy_scan",
		Short: "代理服务探测扫描（proxy_scan，占位未实现）",
		Long: `对上游已筛出的疑似代理地址候选进行确认/验证（对应 Master 能力 proxyScan）。

注意：本命令是「确认候选地址是否为可用/开放代理」（HTTP/HTTPS/SOCKS4/SOCKS5，含可用性验证）；
与顶层 neoAgent proxy（Agent 自身启动 SOCKS5/HTTP 代理或端口转发服务）是不同能力。

当前阶段仅提供能力骨架与参数：ProxyScanScanner 已注册到 RunnerManager，会向 Master 上报 proxyScan 能力
（独立功能，不接入 scan run/整体扫描流程）；确认/验证逻辑尚未实现，执行会返回明确的未实现错误。
当前参数仍为早期 --target/--ports 形态，M2 将改为候选输入（--candidates/targets）。`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			// 合并全局输出参数（--oc / --oj）
			opts.Output = globalOutputOptions

			task := opts.ToTask()
			ctx, cancel := context.WithTimeout(cmd.Context(), task.Timeout)
			defer cancel()

			// 与其它扫描子命令一致：通过 RunnerManager 执行（已注册 ProxyScanScanner）。
			// 当前 Run 为占位实现，会返回明确未实现错误；确认/验证逻辑实现后无需再改此处。
			manager := runner.NewRunnerManager()
			results, err := manager.Execute(ctx, task)
			if err != nil {
				return err
			}

			console := reporter.NewConsoleReporter()
			console.PrintResults(results)
			if globalOutputOptions.OutputJson != "" {
				saveJsonResult(globalOutputOptions.OutputJson, results)
			}
			if globalOutputOptions.OutputCsv != "" {
				if err := reporter.SaveCsvResult(globalOutputOptions.OutputCsv, results); err != nil {
					fmt.Printf("[-] Failed to save csv: %v\n", err)
				}
			}
			return nil
		},
	}

	flags := cmd.Flags()
	flags.StringVarP(&opts.Target, "target", "t", opts.Target, "扫描目标 (IP/CIDR/URL)")
	flags.StringVar(&opts.Ports, "ports", opts.Ports, "候选代理端口（逗号分隔）")
	flags.IntVar(&opts.Threads, "threads", opts.Threads, "并发线程数")
	flags.IntVar(&opts.Timeout, "timeout", opts.Timeout, "连接/验证超时（秒）")
	flags.StringVar(&opts.ProxyTypes, "proxy-types", opts.ProxyTypes, "探测的代理类型（http,https,socks4,socks5）")
	flags.StringVar(&opts.TestURL, "test-url", opts.TestURL, "代理验证使用的测试 URL")
	flags.BoolVarP(&opts.Quiet, "quiet", "q", opts.Quiet, "静默模式，关闭过程输出")

	cmd.MarkFlagRequired("target")

	return cmd
}
