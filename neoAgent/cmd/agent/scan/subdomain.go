package scan

import (
	"context"
	"fmt"

	"neoagent/internal/core/options"
	"neoagent/internal/core/reporter"
	"neoagent/internal/core/runner"

	"github.com/spf13/cobra"
)

func NewSubdomainScanCmd() *cobra.Command {
	opts := options.NewSubdomainScanOptions()

	cmd := &cobra.Command{
		Use:   "subdomain",
		Short: "子域名扫描",
		Long:  `基于字典进行 DNS 子域名枚举（A/AAAA/CNAME），内置泛解析检测（默认过滤命中，--keep-wildcard 可保留并标记）。`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			// 合并全局输出参数（--oc / --oj）
			opts.Output = globalOutputOptions

			manager := runner.NewRunnerManager()
			task := opts.ToTask()

			// 整体超时由 task.Timeout 控制（默认 1h）
			ctx, cancel := context.WithTimeout(cmd.Context(), task.Timeout)
			defer cancel()

			results, err := manager.Execute(ctx, task)
			if err != nil {
				return err
			}

			// 输出：控制台表格 + 可选 JSON/CSV（与 dir.go 保持一致）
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
	flags.StringVarP(&opts.Domain, "domain", "d", opts.Domain, "目标主域名（支持 URL 输入，自动规范化）")
	flags.StringVarP(&opts.Wordlists, "wordlists", "w", opts.Wordlists, "自定义字典文件路径（追加到内置字典；逗号分隔多个）")
	flags.BoolVar(&opts.NoBuiltin, "no-builtin", opts.NoBuiltin, "跳过内置字典，仅使用 -w 指定的外部字典")
	flags.IntVar(&opts.Threads, "threads", opts.Threads, "并发线程数")
	flags.IntVar(&opts.Timeout, "timeout", opts.Timeout, "单次 DNS 查询超时（秒）")
	flags.IntVar(&opts.Retries, "retries", opts.Retries, "临时性 DNS 错误的重试次数（NXDOMAIN 不重试）")
	flags.BoolVar(&opts.KeepWildcard, "keep-wildcard", opts.KeepWildcard, "保留泛解析命中的子域名并标记（默认过滤）")
	flags.StringVar(&opts.DNSServers, "dns-server", opts.DNSServers, "自定义 DNS 服务器（逗号分隔，按顺序失败切换；默认使用系统 DNS）")
	flags.BoolVarP(&opts.Quiet, "quiet", "q", opts.Quiet, "静默模式，关闭过程输出")

	cmd.MarkFlagRequired("domain")

	return cmd
}
