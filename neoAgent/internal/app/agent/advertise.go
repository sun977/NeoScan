package agent

import (
	"fmt"
	"net"
	"strings"

	"neoagent/internal/config"
)

const (
	advertiseSourceConfig = "server.advertise_host"
	advertiseSourceListen = "server.host"
	advertiseSourceDetect = "auto-detected"
)

// localIPDetector 可被测试替换。
var localIPDetector = detectLocalIP

// resolveAdvertiseHost 解析应上报给 Master 的 Agent 可达地址。
//
// 规则（已确认的实施计划 §3.5.1）：
//  1. 优先使用 server.advertise_host（IP/域名，不含端口/协议）；
//  2. 未配置时，若 server.host 是具体非 wildcard 地址，可作为回退；
//  3. 监听地址为 0.0.0.0/:: 且未配置 advertise_host 时，自动检测本机非回环地址并记录告警；
//     检测不到则报错，绝不把 0.0.0.0/:: 上报给 Master；
//  4. 生产环境不上报回环地址。
func resolveAdvertiseHost(cfg *config.Config) (host, source string, err error) {
	if cfg == nil || cfg.Server == nil {
		return "", "", fmt.Errorf("server config is nil")
	}

	production := cfg.App != nil && isProductionEnvironment(cfg.App.Environment)

	if advertise := strings.TrimSpace(cfg.Server.AdvertiseHost); advertise != "" {
		if err := validateAdvertiseHost(advertise); err != nil {
			return "", "", fmt.Errorf("invalid server.advertise_host: %w", err)
		}
		if production && isLoopbackHost(advertise) {
			return "", "", fmt.Errorf("server.advertise_host %q is loopback and cannot be used in production", advertise)
		}
		return advertise, advertiseSourceConfig, nil
	}

	if listenHost := strings.TrimSpace(cfg.Server.Host); listenHost != "" && !isUnspecifiedHost(listenHost) {
		if production && isLoopbackHost(listenHost) {
			return "", "", fmt.Errorf("server.host %q is loopback and cannot be advertised in production; configure server.advertise_host", listenHost)
		}
		return listenHost, advertiseSourceListen, nil
	}

	detected, detectErr := localIPDetector()
	if detectErr != nil {
		return "", "", fmt.Errorf("server.advertise_host is not configured and server.host is %q (wildcard); cannot determine a Master-reachable address: %w", cfg.Server.Host, detectErr)
	}
	if production && isLoopbackHost(detected) {
		return "", "", fmt.Errorf("auto-detected address %q is loopback and cannot be used in production; configure server.advertise_host", detected)
	}
	return detected, advertiseSourceDetect, nil
}

func validateAdvertiseHost(host string) error {
	if host == "" {
		return fmt.Errorf("empty value")
	}
	if strings.Contains(host, "://") || strings.ContainsAny(host, " \t\r\n/") {
		return fmt.Errorf("must be an IP or hostname without scheme/port/path")
	}
	if isUnspecifiedHost(host) {
		return fmt.Errorf("unspecified address %q is not reachable", host)
	}
	if ip := net.ParseIP(host); ip == nil && strings.Contains(host, ":") {
		return fmt.Errorf("must be an IP or hostname without a port")
	}
	return nil
}

func isUnspecifiedHost(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsUnspecified()
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isProductionEnvironment(env string) bool {
	env = strings.ToLower(strings.TrimSpace(env))
	return env == "production" || env == "prod"
}

// detectLocalIP 返回第一个可用的非回环本机 IP（优先 IPv4，其次 IPv6）。
func detectLocalIP() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	var ipv6 string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		ip := ipNet.IP
		if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			return v4.String(), nil
		}
		if ipv6 == "" && ip.IsGlobalUnicast() {
			ipv6 = ip.String()
		}
	}
	if ipv6 != "" {
		return ipv6, nil
	}
	return "", fmt.Errorf("no non-loopback interface address found")
}
