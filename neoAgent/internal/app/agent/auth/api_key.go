package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"
)

const defaultAPIKeyHeader = "X-API-Key"

type apiKeyEntry struct {
	id     string
	hash   [sha256.Size]byte
	scopes []string
}

// APIKeyAuthenticator 基于 Agent 侧独立入站 API Key 的 Authenticator。
//
// 只读取配置的单一请求头（默认 X-API-Key，原始 Key，不接受 Bearer 前缀，
// 不提供 Authorization/JWT 入口）；Key 仅以 SHA-256 摘要形式保存在内存中，
// 比较使用常量时间比较，不记录 Key 明文。
type APIKeyAuthenticator struct {
	header  string
	entries []apiKeyEntry
}

// NewAPIKeyAuthenticator 根据配置构建 APIKeyAuthenticator。
func NewAPIKeyAuthenticator(cfg *Config) (*APIKeyAuthenticator, error) {
	if cfg == nil || len(cfg.Keys) == 0 {
		return nil, ErrNotConfigured
	}

	mode := strings.TrimSpace(cfg.Mode)
	if mode == "" {
		mode = "api_key"
	}
	if mode != "api_key" {
		return nil, fmt.Errorf("%w: unsupported mode %q (only api_key is supported)", ErrInvalidConfig, mode)
	}

	header := strings.TrimSpace(cfg.Header)
	if header == "" {
		header = defaultAPIKeyHeader
	}

	entries := make([]apiKeyEntry, 0, len(cfg.Keys))
	for i, k := range cfg.Keys {
		if k.Key == "" {
			return nil, fmt.Errorf("%w: key #%d has empty value", ErrInvalidConfig, i+1)
		}
		id := strings.TrimSpace(k.ID)
		if id == "" {
			id = fmt.Sprintf("api-key-%d", i+1)
		}
		scopes := make([]string, 0, len(k.Scopes))
		for _, scope := range k.Scopes {
			scope = strings.TrimSpace(scope)
			if scope == "" {
				continue
			}
			scopes = append(scopes, scope)
		}
		entries = append(entries, apiKeyEntry{
			id:     id,
			hash:   sha256.Sum256([]byte(k.Key)),
			scopes: scopes,
		})
	}

	return &APIKeyAuthenticator{
		header:  header,
		entries: entries,
	}, nil
}

// Header 返回当前使用的 API Key 请求头名称（用于测试/审计等，不包含 Key）。
func (a *APIKeyAuthenticator) Header() string {
	if a == nil {
		return defaultAPIKeyHeader
	}
	return a.header
}

// Authenticate 校验请求头中的 API Key。
func (a *APIKeyAuthenticator) Authenticate(r *http.Request) (*Principal, error) {
	if a == nil || r == nil {
		return nil, ErrUnauthenticated
	}

	provided := r.Header.Get(a.header)
	if provided == "" {
		return nil, ErrUnauthenticated
	}

	providedHash := sha256.Sum256([]byte(provided))
	var principal *Principal
	for i := range a.entries {
		entry := &a.entries[i]
		if subtle.ConstantTimeCompare(providedHash[:], entry.hash[:]) == 1 {
			principal = &Principal{
				ID:     entry.id,
				Scopes: append([]string(nil), entry.scopes...),
			}
		}
	}
	if principal == nil {
		return nil, ErrUnauthenticated
	}
	return principal, nil
}
