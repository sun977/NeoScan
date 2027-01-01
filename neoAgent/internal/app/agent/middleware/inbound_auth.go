package middleware

import (
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"neoagent/internal/app/agent/auth"
	"neoagent/internal/model/base"
	"neoagent/internal/pkg/utils"
)

const inboundPrincipalKey = "agent_inbound_principal"

// InboundAuth 是 Agent 入站 API 的 Gin 鉴权适配层。
// 它只负责 HTTP 适配：未配置处理、来源 IP 白名单、调用 Authenticator、注入身份与 scope 检查。
type InboundAuth struct {
	authenticator auth.Authenticator
	configErr     error

	whitelistIPs      []string
	skipPaths         []string
	protectedPrefixes []string
}

// NewInboundAuth 创建入站鉴权中间件。
//
// protectedPrefixes 表示绝不允许被 SkipPaths 跳过的路径前缀（例如 Task API 前缀）；
// 即使配置误将 Task 路径写入 skip_paths，也不会绕过鉴权。
func NewInboundAuth(cfg *auth.Config, protectedPrefixes ...string) *InboundAuth {
	m := &InboundAuth{}
	if cfg != nil {
		m.whitelistIPs = trimNonEmpty(cfg.WhitelistIPs)
		m.skipPaths = trimNonEmpty(cfg.SkipPaths)
	}
	for _, p := range protectedPrefixes {
		p = normalizePathPrefix(p)
		if p != "" {
			m.protectedPrefixes = append(m.protectedPrefixes, p)
		}
	}

	authenticator, err := auth.NewAPIKeyAuthenticator(cfg)
	if err != nil {
		m.configErr = err
	} else {
		m.authenticator = authenticator
	}
	return m
}

// Err 返回入站鉴权配置错误（未配置或配置非法）。Router 可用于启动日志告警。
func (m *InboundAuth) Err() error {
	if m == nil {
		return auth.ErrNotConfigured
	}
	return m.configErr
}

// Handler 执行入站鉴权。它不依赖旧的 middleware.auth 占位实现。
func (m *InboundAuth) Handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		if m == nil {
			writeInboundError(c, http.StatusServiceUnavailable, "未配置入站鉴权", "inbound auth is not configured")
			return
		}
		if m.configErr != nil {
			writeInboundError(c, http.StatusServiceUnavailable, "未配置入站鉴权", m.configErr.Error())
			return
		}

		path := c.Request.URL.Path
		if m.shouldSkip(path) {
			c.Next()
			return
		}

		if !m.ipAllowed(c.Request) {
			writeInboundError(c, http.StatusForbidden, "来源 IP 不允许", "source IP is not allowed")
			return
		}

		principal, err := m.authenticator.Authenticate(c.Request)
		if err != nil {
			writeInboundError(c, http.StatusUnauthorized, "unauthorized", "missing or invalid api key")
			return
		}

		c.Set(inboundPrincipalKey, principal)
		c.Next()
	}
}

// RequireScope 校验已认证调用方是否拥有指定 scope。
func (m *InboundAuth) RequireScope(scope string) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := PrincipalFromContext(c)
		if !ok || principal == nil {
			writeInboundError(c, http.StatusUnauthorized, "unauthorized", "missing or invalid api key")
			return
		}
		if !principal.HasScope(scope) {
			writeInboundError(c, http.StatusForbidden, "forbidden", "missing required scope: "+scope)
			return
		}
		c.Next()
	}
}

// PrincipalFromContext 获取入站鉴权中间件注入的调用方身份。
func PrincipalFromContext(c *gin.Context) (*auth.Principal, bool) {
	value, exists := c.Get(inboundPrincipalKey)
	if !exists {
		return nil, false
	}
	principal, ok := value.(*auth.Principal)
	return principal, ok && principal != nil
}

func writeInboundError(c *gin.Context, status int, message, errText string) {
	c.JSON(status, base.APIResponse{
		Code:    status,
		Status:  "failed",
		Message: message,
		Error:   errText,
	})
	c.Abort()
}

func (m *InboundAuth) shouldSkip(path string) bool {
	if m.isProtected(path) {
		return false
	}
	for _, skip := range m.skipPaths {
		if skipPathMatches(path, skip) {
			return true
		}
	}
	return false
}

func (m *InboundAuth) isProtected(path string) bool {
	for _, prefix := range m.protectedPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// skipPathMatches 采用精确匹配或目录段前缀匹配，避免旧的 strings.HasPrefix 宽匹配
// （例如 /health 不应匹配 /healthcheck）。
func skipPathMatches(path, skip string) bool {
	skip = strings.TrimSpace(skip)
	if skip == "" || skip == "/" {
		return false
	}
	skip = strings.TrimRight(skip, "/")
	if skip == "" {
		return false
	}
	return path == skip || strings.HasPrefix(path, skip+"/")
}

func normalizePathPrefix(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return ""
	}
	if prefix == "/" {
		return ""
	}
	return strings.TrimRight(prefix, "/")
}

func trimNonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (m *InboundAuth) ipAllowed(r *http.Request) bool {
	if len(m.whitelistIPs) == 0 {
		return true
	}
	clientIP := clientIPFromRemoteAddr(r.RemoteAddr)
	if clientIP == "" {
		return false
	}
	return utils.IsIPInWhitelist(clientIP, m.whitelistIPs)
}

// clientIPFromRemoteAddr 只从 TCP 对端地址取 IP，不信任客户端可伪造的
// X-Forwarded-For / X-Real-IP。若 Agent 部署在反向代理后，应把代理地址纳入白名单
// 或后续显式配置可信代理。
func clientIPFromRemoteAddr(remoteAddr string) string {
	remoteAddr = strings.TrimSpace(remoteAddr)
	if remoteAddr == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return ip.String()
		}
		return ""
	}
	if ip := net.ParseIP(remoteAddr); ip != nil {
		return ip.String()
	}
	return ""
}
