package setup

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"neoagent/internal/app/agent/auth"
	"neoagent/internal/app/agent/middleware"
	"neoagent/internal/app/agent/router"
	"neoagent/internal/config"
	"neoagent/internal/service/task"
)

// SetupServer 初始化服务器模块
func SetupServer(cfg *config.Config, taskService task.AgentTaskService) *ServerModule {
	// 创建路由器配置
	routerConfig := &router.RouterConfig{
		Debug:            cfg.App.Debug,
		APIVersion:       cfg.Server.APIVersion,
		Prefix:           cfg.Server.Prefix,
		EnableMiddleware: true,
		MiddlewareConfig: createMiddlewareConfig(cfg),
	}

	r := router.NewRouter(routerConfig, taskService)

	// 监听地址：server.host（0.0.0.0 / :: 表示全部网卡），端口 server.port。
	// server.advertise_host 只用于向 Master 上报可达地址，不改变本机监听绑定。
	host := strings.TrimSpace(cfg.Server.Host)
	addr := ":" + strconv.Itoa(cfg.Server.Port)
	if host != "" {
		addr = net.JoinHostPort(host, strconv.Itoa(cfg.Server.Port))
	}
	httpServer := &http.Server{
		Addr:           addr,
		Handler:        r.GetEngine(),
		ReadTimeout:    cfg.Server.ReadTimeout,
		WriteTimeout:   cfg.Server.WriteTimeout,
		IdleTimeout:    cfg.Server.IdleTimeout,
		MaxHeaderBytes: cfg.Server.MaxHeaderBytes,
	}

	return &ServerModule{
		Router:     r,
		HTTPServer: httpServer,
	}
}

// createMiddlewareConfig 创建中间件配置
// 将全局配置转换为中间件特定的配置结构体
func createMiddlewareConfig(cfg *config.Config) *router.MiddlewareConfig {
	middlewareConfig := &router.MiddlewareConfig{}

	// Agent 入站 API 独立鉴权配置（middleware.inbound_auth；旧 middleware.auth 已废弃）
	if cfg.Middleware != nil && cfg.Middleware.InboundAuth != nil {
		inbound := cfg.Middleware.InboundAuth
		keys := make([]auth.KeyEntry, 0, len(inbound.Keys))
		for _, k := range inbound.Keys {
			keys = append(keys, auth.KeyEntry{
				ID:     k.ID,
				Key:    k.Key,
				Scopes: append([]string(nil), k.Scopes...),
			})
		}
		middlewareConfig.InboundAuth = &auth.Config{
			Mode:         inbound.Mode,
			Header:       inbound.Header,
			Keys:         keys,
			WhitelistIPs: append([]string(nil), inbound.WhitelistIPs...),
			SkipPaths:    append([]string(nil), inbound.SkipPaths...),
		}
	}

	// 检查并设置日志中间件配置
	if cfg.Middleware != nil && cfg.Middleware.Logging != nil {
		logging := cfg.Middleware.Logging
		middlewareConfig.Logging = &middleware.LoggingConfig{
			EnableRequestLog:     logging.EnableRequestLog,
			EnableResponseLog:    logging.EnableResponseLog,
			LogRequestBody:       logging.LogRequestBody,
			LogResponseBody:      logging.LogResponseBody,
			SlowRequestThreshold: logging.SlowRequestThreshold,
			MaxRequestBodySize:   logging.MaxRequestBodySize,
			MaxResponseBodySize:  logging.MaxResponseBodySize,
			SkipPaths:            append([]string(nil), logging.SkipPaths...),
		}
	} else {
		// 默认日志配置
		middlewareConfig.Logging = &middleware.LoggingConfig{
			EnableRequestLog:     true,
			EnableResponseLog:    false,
			LogRequestBody:       false,
			LogResponseBody:      false,
			SlowRequestThreshold: 2 * time.Second,
			MaxRequestBodySize:   1024 * 1024, // 1MB
			MaxResponseBodySize:  1024 * 1024, // 1MB
			SkipPaths:            []string{"/health", "/ping"},
		}
	}

	// 检查并设置CORS中间件配置
	if cfg.Middleware != nil && cfg.Middleware.CORS != nil {
		cors := cfg.Middleware.CORS
		middlewareConfig.CORS = &middleware.CORSConfig{
			Enabled:          cors.Enabled,
			AllowAllOrigins:  cors.AllowAllOrigins,
			AllowOrigins:     append([]string(nil), cors.AllowOrigins...),
			AllowMethods:     append([]string(nil), cors.AllowMethods...),
			AllowHeaders:     append([]string(nil), cors.AllowHeaders...),
			ExposeHeaders:    append([]string(nil), cors.ExposeHeaders...),
			AllowCredentials: cors.AllowCredentials,
			MaxAge:           cors.MaxAge,
		}
	} else {
		// 默认CORS配置
		middlewareConfig.CORS = &middleware.CORSConfig{
			Enabled:         true,
			AllowAllOrigins: true,
			AllowOrigins:    []string{"*"},
			AllowMethods:    []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowHeaders:    []string{"Origin", "Content-Type", "Authorization", "X-API-Key"},
			MaxAge:          12 * time.Hour,
		}
	}

	// 检查并设置限流中间件配置
	if cfg.Middleware != nil && cfg.Middleware.RateLimit != nil {
		rl := cfg.Middleware.RateLimit
		middlewareConfig.RateLimit = &middleware.RateLimitConfig{
			Enabled:           rl.Enabled,
			RequestsPerSecond: rl.RequestsPerSecond,
			BurstSize:         rl.BurstSize,
			WindowSize:        rl.WindowSize,
			Strategy:          middleware.RateLimitStrategy(rl.Strategy),
			SkipPaths:         append([]string(nil), rl.SkipPaths...),
			SkipIPs:           append([]string(nil), rl.SkipIPs...),
			Message:           rl.Message,
			StatusCode:        rl.StatusCode,
		}
	} else {
		// 默认限流配置
		middlewareConfig.RateLimit = &middleware.RateLimitConfig{
			RequestsPerSecond: 100,
			BurstSize:         200,
		}
	}

	return middlewareConfig
}
