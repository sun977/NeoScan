package scan

import (
	"context"
	"fmt"

	"neoagent/internal/core/options"
	"neoagent/internal/core/reporter"
	"neoagent/internal/core/runner"

	"github.com/spf13/cobra"
)

func NewVulnScanCmd() *cobra.Command {
	opts := options.NewVulnScanOptions()

	cmd := &cobra.Command{
		Use:   "vuln",
		Short: "漏洞扫描 (Nuclei 模板)",
		Long: `使用 Nuclei 模板进行漏洞扫描：调用外部 nuclei 可执行文件（需提前安装 nuclei >= v3 与模板目录）。

可通过 --templates 指定自定义 YAML POC/模板目录（文件/目录，逗号分隔；支持 cves / custom_pocs 逻辑别名）。
非 YAML 的脚本型 POC 由后续独立的 PocScanner（pocScan）支持，不在本命令范围内。`,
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

			// 输出：控制台表格 + 可选 JSON/CSV（与其它扫描命令保持一致）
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
	flags.StringVarP(&opts.Target, "target", "t", opts.Target, "扫描目标 (URL/主机)")
	flags.StringVar(&opts.Templates, "templates", opts.Templates, "模板路径/目录（逗号分隔；支持 cves / custom_pocs 逻辑别名；默认 nuclei 自带模板）")
	flags.StringVar(&opts.Severity, "severity", opts.Severity, "漏洞等级过滤（逗号分隔）")
	flags.StringVar(&opts.Tags, "tags", opts.Tags, "模板标签过滤（逗号分隔，如 wordpress,php）")
	flags.StringVar(&opts.NucleiPath, "nuclei-path", opts.NucleiPath, "nuclei 可执行文件路径（默认从 PATH 查找）")
	flags.IntVar(&opts.RateLimit, "rate-limit", opts.RateLimit, "每秒请求数（nuclei -rl）")
	flags.IntVar(&opts.Concurrency, "concurrency", opts.Concurrency, "模板并发数（nuclei -c）")
	flags.IntVar(&opts.Timeout, "timeout", opts.Timeout, "单请求超时（秒，nuclei -timeout）")
	flags.IntVar(&opts.Retries, "retries", opts.Retries, "请求重试次数（nuclei -retries）")
	flags.BoolVarP(&opts.Quiet, "quiet", "q", opts.Quiet, "静默模式，关闭过程输出")

	cmd.MarkFlagRequired("target")

	return cmd
}
