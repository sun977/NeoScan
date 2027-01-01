// Package auth 定义 Agent 入站 API 的鉴权抽象。
//
// 与 Agent→Master 的注册 token 完全分离；Phase 1 只实现 API Key 鉴权，
// 后续可在不改 Task handler 的前提下接入 mTLS / JWT 等其他 Authenticator。
package auth

import (
	"errors"
	"net/http"
)

// Agent 入站 API 权限 scope。
const (
	ScopeTaskRead    = "task:read"
	ScopeTaskControl = "task:control"
)

// 鉴权错误。Middleware 需根据这些错误映射 401 / 503 等状态码。
var (
	ErrUnauthenticated = errors.New("missing or invalid api key")
	ErrNotConfigured   = errors.New("inbound auth is not configured")
	ErrInvalidConfig   = errors.New("invalid inbound auth configuration")
)

// Principal 表示通过鉴权的调用方身份。
type Principal struct {
	ID     string
	Scopes []string
}

// HasScope 判断调用方是否具有指定权限。
func (p *Principal) HasScope(scope string) bool {
	if p == nil {
		return false
	}
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// Authenticator 校验 HTTP 请求凭证并返回调用方身份。
// 不同鉴权方式（API Key / mTLS / JWT）实现同一接口。
type Authenticator interface {
	Authenticate(r *http.Request) (*Principal, error)
}

// Config 是 Agent 入站鉴权的统一配置。
type Config struct {
	Mode         string     // 当前仅支持 api_key
	Header       string     // API Key 请求头，默认 X-API-Key
	Keys         []KeyEntry // 至少一个
	WhitelistIPs []string   // IP/CIDR/IPv6 白名单；为空表示不按 IP 限制
	SkipPaths    []string   // 仅用于跳过非受保护路径；Task 路由不可被跳过
}

// KeyEntry 表示一个入站 API Key 及其权限范围。
type KeyEntry struct {
	ID     string
	Key    string
	Scopes []string
}
