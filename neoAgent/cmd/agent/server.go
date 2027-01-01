/*
 * @author: Sun977
 * @date: 2026.01.21
 * @description: Server 模式子命令 (Worker Mode)
 */

package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"neoagent/internal/app/agent"
	"neoagent/internal/config"

	"github.com/spf13/cobra"
)

var (
	masterAddr  string
	tokenSecret string
)

// serverCmd represents the server command
var serverCmd = &cobra.Command{
	Use:   "server",
	Short: "启动 Agent 服务模式 (Cluster Worker)",
	Long: `以守护进程方式启动 Agent,连接 Master 节点并监听任务下发。

可通过配置文件或命令行参数指定配置；命令行参数优先级高于配置文件。
--config 指定精确的配置文件路径；--master 接收完整 URL；--token-secret 对应 master.token_secret。

示例:
  neoAgent server
  neoAgent server --config ./configs/config.yaml
  neoAgent server --master http://10.0.0.1:8123 --token-secret mysecrettoken`,
	Run: func(cmd *cobra.Command, args []string) {
		cfg, err := loadServerConfig()
		if err != nil {
			log.Fatalf("Failed to load config: %v", err)
		}
		if err := applyServerOverrides(cfg, masterAddr, tokenSecret); err != nil {
			log.Fatalf("Invalid server flags: %v", err)
		}
		runServer(cfg)
	},
}

func init() {
	rootCmd.AddCommand(serverCmd)

	// 定义 Flags
	serverCmd.Flags().StringVar(&masterAddr, "master", "", "Master 完整 URL（例如 http://127.0.0.1:8123）")
	serverCmd.Flags().StringVar(&tokenSecret, "token-secret", "", "Master 全局注册密钥（对应 master.token_secret；仅用于注册，不是 Task API 的 X-API-Key，也不是注册后返回的 Agent token）")
}

// runServer 封装了原 main.go 的逻辑
func runServer(cfg *config.Config) {
	// 创建Agent应用实例
	app, err := agent.NewAppWithConfig(cfg)
	if err != nil {
		log.Fatalf("Failed to create agent app: %v", err)
	}

	// 启动Agent应用
	if err2 := app.Start(); err2 != nil {
		log.Fatalf("Failed to start agent app: %v", err2)
	}

	// 等待中断信号以优雅地关闭服务器
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("Shutting down NeoAgent server...")

	// 给服务器5秒钟的时间来完成现有请求
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 停止Agent应用
	if err1 := app.Stop(ctx); err1 != nil {
		log.Fatal("Agent forced to shutdown:", err1)
	}

	// 强制退出以防万一
	if err == context.DeadlineExceeded {
		log.Println("Timeout exceeded, forcing shutdown")
	}

	log.Println("NeoAgent exiting")
}

// loadServerConfig 按优先级加载配置：--config 文件 > NEOAGENT_CONFIG_PATH 目录 > 默认 ./configs/config.yaml。
func loadServerConfig() (*config.Config, error) {
	if cfgFile != "" {
		return config.LoadConfigFromFile(cfgFile)
	}
	return config.LoadConfig()
}

// applyServerOverrides 应用 CLI 覆盖：--master（完整 URL）与 --token-secret。
func applyServerOverrides(cfg *config.Config, masterURL, tokenSecret string) error {
	if cfg == nil {
		return nil
	}
	if cfg.Master == nil {
		cfg.Master = &config.MasterConfig{}
	}
	if strings.TrimSpace(masterURL) != "" {
		if err := applyMasterURL(cfg, masterURL); err != nil {
			return err
		}
	}
	if tokenSecret != "" {
		cfg.Master.TokenSecret = tokenSecret
	}
	return nil
}

// applyMasterURL 解析完整 Master URL（http/https、主机、显式端口；不允许 path/query/fragment/userinfo）。
func applyMasterURL(cfg *config.Config, raw string) error {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid --master URL %q: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("invalid --master URL %q: scheme must be http or https", raw)
	}
	if u.User != nil {
		return fmt.Errorf("invalid --master URL %q: userinfo is not allowed", raw)
	}
	if u.Opaque != "" {
		return fmt.Errorf("invalid --master URL %q", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("invalid --master URL %q: path is not allowed", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("invalid --master URL %q: query/fragment is not allowed", raw)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("invalid --master URL %q: host is required", raw)
	}
	portText := u.Port()
	if portText == "" {
		return fmt.Errorf("invalid --master URL %q: explicit port is required", raw)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid --master URL %q: invalid port %q", raw, portText)
	}
	cfg.Master.Protocol = scheme
	cfg.Master.Address = host
	cfg.Master.Port = port
	return nil
}
