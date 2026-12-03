package model

import (
	"fmt"
	"time"
)

// IpAliveResult IP存活扫描结果
type IpAliveResult struct {
	IP       string        `json:"ip"`
	Alive    bool          `json:"alive"`
	RTT      time.Duration `json:"rtt,omitempty"`
	TTL      int           `json:"ttl,omitempty"`
	Hostname string        `json:"hostname,omitempty"`
	OS       string        `json:"os,omitempty"`
}

// Headers 实现 TabularData 接口
// RTT 单位 毫秒 ms
// IP        | Status | OS    | RTT  | TTL | Hostname
// 127.0.0.1 | UP     | Linux | 10ms | 64  | localhost
func (r IpAliveResult) Headers() []string {
	// 表头列
	return []string{"IP", "Status", "OS", "RTT", "TTL", "Hostname"}
}

// Rows 实现 TabularData 接口
func (r IpAliveResult) Rows() [][]string {
	status := "DOWN"
	if r.Alive {
		status = "UP"
	}

	rtt := "N/A"
	if r.RTT > 0 {
		// 统一使用 ms 单位，保留两位小数
		// 不要使用 r.RTT.String()，因为它会自动切换单位(µs/ms/s)，导致列表对齐混乱
		rtt = fmt.Sprintf("%.2fms", float64(r.RTT.Microseconds())/1000.0)
	}

	ttl := "N/A"
	if r.TTL > 0 {
		ttl = fmt.Sprintf("%d", r.TTL)
	}

	return [][]string{{r.IP, status, r.OS, rtt, ttl, r.Hostname}}
}

// PortServiceResult 端口服务扫描结果
type PortServiceResult struct {
	IP         string `json:"ip"`
	Port       int    `json:"port"`
	Protocol   string `json:"protocol"`
	Status     string `json:"status"` // Open/Closed
	Service    string `json:"service"`
	Product    string `json:"product,omitempty"`
	Version    string `json:"version,omitempty"`
	Info       string `json:"info,omitempty"`
	Hostname   string `json:"hostname,omitempty"`
	OS         string `json:"os,omitempty"`
	DeviceType string `json:"device_type,omitempty"`
	CPE        string `json:"cpe,omitempty"`
	Banner     string `json:"banner,omitempty"`
}

func (r PortServiceResult) Headers() []string {
	return []string{"IP", "Port", "Proto", "State", "Service", "Version", "OS"}
}

func (r PortServiceResult) Rows() [][]string {
	version := r.Product
	if r.Version != "" {
		version += " " + r.Version
	}
	if r.Info != "" {
		version += " (" + r.Info + ")"
	}
	return [][]string{{r.IP, fmt.Sprintf("%d", r.Port), r.Protocol, r.Status, r.Service, version, r.OS}}
}

// OsInfo 操作系统识别结果
type OsInfo struct {
	Name           string `json:"name"`            // OS名称 (Windows, Linux, etc.)
	Family         string `json:"family"`          // OS家族 (Windows, Unix, Cisco, etc.)
	Version        string `json:"version"`         // 版本号
	Accuracy       int    `json:"accuracy"`        // 置信度 (0-100)
	Fingerprint    string `json:"fingerprint"`     // 指纹摘要 (用于 CLI 展示)
	RawFingerprint string `json:"raw_fingerprint"` // 完整指纹数据 (用于导出/调试)
	Source         string `json:"source"`          // 识别来源 (TTL, Service, Stack)
}

func (r OsInfo) Headers() []string {
	return []string{"Name", "Family", "Version", "Accuracy", "Source", "Fingerprint"}
}

func (r OsInfo) Rows() [][]string {
	return [][]string{{r.Name, r.Family, r.Version, fmt.Sprintf("%d%%", r.Accuracy), r.Source, r.Fingerprint}}
}
