package scan

import (
	"context"
	"fmt"

	"neoagent/internal/core/factory"
	"neoagent/internal/core/options"
	"neoagent/internal/core/reporter"

	"github.com/spf13/cobra"
)

func NewProxyScanCmd() *cobra.Command {
	opts := options.NewProxyScanOptions()

	cmd := &cobra.Command{
		Use:   "proxy_scan",
		Short: "代理服务探测扫描（proxy_scan，占位未实现）",
		Long: `对目标主机进行代理服务发现与验证扫描（对应 Master 能力 proxyScan）。

注意：本命令是「扫描目标是否运行开放/违规代理」（HTTP/HTTPS/SOCKS4/SOCKS5，含可用性与匿名性验证）；
与顶层 neoAgent proxy（Agent 自身启动 SOCKS5/HTTP 代理或端口转发服务）是不同能力。

当前阶段仅提供能力骨架与参数，发现/验证逻辑尚未实现：执行会返回明确的未实现错误，
不注册 RunnerManager、不会向 Master 上报 proxyScan 能力。`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			// 合并全局输出参数（--oc / --oj）
			opts.Output = globalOutputOptions

			task := opts.ToTask()
			ctx, cancel := context.WithTimeout(cmd.Context(), task.Timeout)
			defer cancel()

			// 占位阶段直接调用骨架 Scanner（Run 返回明确未实现错误）；
			// 发现/验证逻辑实现后改为注册 RunnerManager 并走 Execute。
			scanner := factory.NewProxyScanScanner()
			results, err := scanner.Run(ctx, task)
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
