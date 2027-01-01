/**
 * Agent端配置管理
 * @author: sun977
 * @date: 2025.10.21
 * @description: Agent端配置管理，负责加载和管理所有配置
 * @func: 占位符实现，待后续完善
 */
package config

import (
	"fmt"
	"time"
)

// Config Agent配置
type Config struct {
	// 应用配置
	App *AppConfig `yaml:"app" mapstructure:"app"`

	// 服务器配置
	Server *ServerConfig `yaml:"server" mapstructure:"server"`

	// 日志配置
	Log *LogConfig `yaml:"log" mapstructure:"log"`

	// 数据库配置
	Database *DatabaseConfig `yaml:"database" mapstructure:"database"`

	// Master连接配置
	Master *MasterConfig `yaml:"master" mapstructure:"master"`

	// Agent配置
	Agent *AgentConfig `yaml:"agent" mapstructure:"agent"`

	// 中间件配置
	Middleware *MiddlewareConfig `yaml:"middleware" mapstructure:"middleware"`

	// 执行器配置
	Executor *ExecutorConfig `yaml:"executor" mapstructure:"executor"`

	// 监控配置
	Monitor *MonitorConfig `yaml:"monitor" mapstructure:"monitor"`

	// 安全配置
	Security *SecurityConfig `yaml:"security" mapstructure:"security"`

	// 插件配置（未来模块，当前未接入）
	Plugins *PluginsConfig `yaml:"plugins" mapstructure:"plugins"`

	// Scan 模块配置（未来模块，当前未接入）
	Scan *ScanConfig `yaml:"scan" mapstructure:"scan"`

	// SourceFile 实际加载的配置文件路径（运行时元信息，不参与 YAML 解析/序列化）
	SourceFile string `yaml:"-" mapstructure:"-" json:"-"`
}

// AppConfig 应用配置
type AppConfig struct {
	Name        string `yaml:"name" mapstructure:"name"`               // 应用名称
	Version     string `yaml:"version" mapstructure:"version"`         // 应用版本
	Environment string `yaml:"environment" mapstructure:"environment"` // 运行环境
	Debug       bool   `yaml:"debug" mapstructure:"debug"`             // 调试模式
	Timezone    string `yaml:"timezone" mapstructure:"timezone"`       // 时区
}

// ServerConfig 服务器配置
type ServerConfig struct {
	Host           string        `yaml:"host" mapstructure:"host"`                         // 监听地址
	AdvertiseHost  string        `yaml:"advertise_host" mapstructure:"advertise_host"`     // 对外可达地址（Master 可访问的 IP/域名；区别于监听地址）
	Port           int           `yaml:"port" mapstructure:"port"`                         // 监听端口
	APIVersion     string        `yaml:"api_version" mapstructure:"api_version"`           // API版本
	Prefix         string        `yaml:"prefix" mapstructure:"prefix"`                     // 路由前缀
	ReadTimeout    time.Duration `yaml:"read_timeout" mapstructure:"read_timeout"`         // 读取超时时间
	WriteTimeout   time.Duration `yaml:"write_timeout" mapstructure:"write_timeout"`       // 写入超时时间
	IdleTimeout    time.Duration `yaml:"idle_timeout" mapstructure:"idle_timeout"`         // 空闲超时时间
	MaxHeaderBytes int           `yaml:"max_header_bytes" mapstructure:"max_header_bytes"` // 最大头部字节数
	TLS            TLSConfig     `yaml:"tls" mapstructure:"tls"`                           // TLS配置
}

// TLSConfig TLS配置
type TLSConfig struct {
	Enabled    bool   `yaml:"enabled" mapstructure:"enabled"`         // 是否启用TLS
	CertFile   string `yaml:"cert_file" mapstructure:"cert_file"`     // 证书文件路径
	KeyFile    string `yaml:"key_file" mapstructure:"key_file"`       // 私钥文件路径
	CAFile     string `yaml:"ca_file" mapstructure:"ca_file"`         // CA 证书文件路径
	SkipVerify bool   `yaml:"skip_verify" mapstructure:"skip_verify"` // 是否跳过服务端证书校验（客户端 TLS）
}

// LogConfig 日志配置
type LogConfig struct {
	Level      string `yaml:"level" mapstructure:"level"`             // 日志级别 (debug/info/warn/error)
	Format     string `yaml:"format" mapstructure:"format"`           // 日志格式 (json/text)
	Output     string `yaml:"output" mapstructure:"output"`           // 日志输出 (stdout/file/both)
	FilePath   string `yaml:"file_path" mapstructure:"file_path"`     // 日志文件路径
	MaxSize    int    `yaml:"max_size" mapstructure:"max_size"`       // 最大文件大小（MB）
	MaxBackups int    `yaml:"max_backups" mapstructure:"max_backups"` // 最大备份数
	MaxAge     int    `yaml:"max_age" mapstructure:"max_age"`         // 最大保留天数
	Compress   bool   `yaml:"compress" mapstructure:"compress"`       // 是否压缩
	Caller     bool   `yaml:"caller" mapstructure:"caller"`           // 是否显示调用者信息
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	Type            string        `yaml:"type" mapstructure:"type"`                             // 数据库类型 (mysql/postgres/sqlite)
	Host            string        `yaml:"host" mapstructure:"host"`                             // 主机地址
	Port            int           `yaml:"port" mapstructure:"port"`                             // 端口
	Username        string        `yaml:"username" mapstructure:"username"`                     // 用户名
	Password        string        `yaml:"password" mapstructure:"password"`                     // 密码
	Database        string        `yaml:"database" mapstructure:"database"`                     // 数据库名
	Charset         string        `yaml:"charset" mapstructure:"charset"`                       // 字符集
	ParseTime       bool          `yaml:"parse_time" mapstructure:"parse_time"`                 // 是否解析时间
	Loc             string        `yaml:"loc" mapstructure:"loc"`                               // 时区
	MaxIdleConns    int           `yaml:"max_idle_conns" mapstructure:"max_idle_conns"`         // 最大空闲连接数
	MaxOpenConns    int           `yaml:"max_open_conns" mapstructure:"max_open_conns"`         // 最大打开连接数
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime" mapstructure:"conn_max_lifetime"`   // 连接最大生存时间
	ConnMaxIdleTime time.Duration `yaml:"conn_max_idle_time" mapstructure:"conn_max_idle_time"` // 连接最大空闲时间
	DSN             string        `yaml:"dsn" mapstructure:"dsn"`                               // 数据源名称（可选）
	LogLevel        string        `yaml:"log_level" mapstructure:"log_level"`                   // ORM 日志级别
	SlowThreshold   time.Duration `yaml:"slow_threshold" mapstructure:"slow_threshold"`         // 慢查询阈值
}

// MasterConfig Master连接配置
type MasterConfig struct {
	Address              string        `yaml:"address" mapstructure:"address"`                               // Master地址
	Port                 int           `yaml:"port" mapstructure:"port"`                                     // Master端口
	Protocol             string        `yaml:"protocol" mapstructure:"protocol"`                             // 连接协议 (http/https)
	TLS                  TLSConfig     `yaml:"tls" mapstructure:"tls"`                                       // TLS配置
	ConnectTimeout       time.Duration `yaml:"connect_timeout" mapstructure:"connect_timeout"`               // 连接超时时间
	RequestTimeout       time.Duration `yaml:"request_timeout" mapstructure:"request_timeout"`               // 请求超时时间
	HeartbeatInterval    time.Duration `yaml:"heartbeat_interval" mapstructure:"heartbeat_interval"`         // 心跳间隔
	ReconnectInterval    time.Duration `yaml:"reconnect_interval" mapstructure:"reconnect_interval"`         // 重连间隔
	MaxReconnectAttempts int           `yaml:"max_reconnect_attempts" mapstructure:"max_reconnect_attempts"` // 最大重连次数
	TokenSecret          string        `yaml:"token_secret" mapstructure:"token_secret"`                     // 全局注册密钥
}

// AgentConfig Agent配置
type AgentConfig struct {
	ID                 string         `yaml:"id" mapstructure:"id"`                                     // Agent ID
	Name               string         `yaml:"name" mapstructure:"name"`                                 // Agent名称
	Version            string         `yaml:"version" mapstructure:"version"`                           // Agent版本
	Type               string         `yaml:"type" mapstructure:"type"`                                 // Agent类型
	Tags               []string       `yaml:"tags" mapstructure:"tags"`                                 // Agent标签
	WorkDir            string         `yaml:"work_dir" mapstructure:"work_dir"`                         // 工作目录
	TempDir            string         `yaml:"temp_dir" mapstructure:"temp_dir"`                         // 临时目录
	LogDir             string         `yaml:"log_dir" mapstructure:"log_dir"`                           // 日志目录
	DataDir            string         `yaml:"data_dir" mapstructure:"data_dir"`                         // 数据目录
	MaxConcurrentTasks int            `yaml:"max_concurrent_tasks" mapstructure:"max_concurrent_tasks"` // 最大并发任务数
	TaskTimeout        time.Duration  `yaml:"task_timeout" mapstructure:"task_timeout"`                 // 任务超时时间
	AutoRegister       bool           `yaml:"auto_register" mapstructure:"auto_register"`               // 是否自动注册
	Resources          ResourceConfig `yaml:"resources" mapstructure:"resources"`                       // 资源配置
}

// ResourceConfig 资源配置
type ResourceConfig struct {
	CPU    string `yaml:"cpu" mapstructure:"cpu"`       // CPU限制
	Memory string `yaml:"memory" mapstructure:"memory"` // 内存限制
	Disk   string `yaml:"disk" mapstructure:"disk"`     // 磁盘限制
}

// MiddlewareConfig 中间件配置
type MiddlewareConfig struct {
	// Agent 入站 API（Task API 等）独立鉴权配置（原 middleware.auth 已废弃）
	InboundAuth *InboundAuthConfig `yaml:"inbound_auth" mapstructure:"inbound_auth" json:"inbound_auth"`

	// 日志中间件配置
	Logging *LoggingConfig `yaml:"logging" mapstructure:"logging" json:"logging"`

	// CORS中间件配置
	CORS *CORSConfig `yaml:"cors" mapstructure:"cors" json:"cors"`

	// 限流中间件配置
	RateLimit *RateLimitConfig `yaml:"rate_limit" mapstructure:"rate_limit" json:"rate_limit"`
}

// InboundAuthConfig Agent 入站 API（Task API 等）鉴权配置。
// 独立于 Agent→Master 的注册 token / token_secret；当前仅支持 API Key。
type InboundAuthConfig struct {
	Mode         string                `yaml:"mode" mapstructure:"mode" json:"mode"`                            // api_key（当前唯一支持）
	Header       string                `yaml:"header" mapstructure:"header" json:"header"`                      // 默认 X-API-Key；只支持单一 Header 入口
	Keys         []InboundAPIKeyConfig `yaml:"keys" mapstructure:"keys" json:"keys"`                            // 入站 API Key 列表（至少一个）
	WhitelistIPs []string              `yaml:"whitelist_ips" mapstructure:"whitelist_ips" json:"whitelist_ips"` // IP/CIDR/IPv6 白名单；为空表示不按 IP 限制
	SkipPaths    []string              `yaml:"skip_paths" mapstructure:"skip_paths" json:"skip_paths"`          // 安全匹配；Task 路由不可跳过
}

// InboundAPIKeyConfig 单个入站 API Key 及其权限范围。
type InboundAPIKeyConfig struct {
	ID     string   `yaml:"id" mapstructure:"id" json:"id"`             // 调用方标识（审计用，可留空自动生成）
	Key    string   `yaml:"key" mapstructure:"key" json:"key"`          // 随机密钥（不要提交真实值）
	Scopes []string `yaml:"scopes" mapstructure:"scopes" json:"scopes"` // 例如 task:read / task:control
}

// LoggingConfig 日志中间件配置（字段与 middleware.LoggingConfig 运行结构保持一致）。
type LoggingConfig struct {
	EnableRequestLog     bool          `yaml:"enable_request_log" mapstructure:"enable_request_log" json:"enable_request_log"`
	EnableResponseLog    bool          `yaml:"enable_response_log" mapstructure:"enable_response_log" json:"enable_response_log"`
	LogRequestBody       bool          `yaml:"log_request_body" mapstructure:"log_request_body" json:"log_request_body"`
	LogResponseBody      bool          `yaml:"log_response_body" mapstructure:"log_response_body" json:"log_response_body"`
	SlowRequestThreshold time.Duration `yaml:"slow_request_threshold" mapstructure:"slow_request_threshold" json:"slow_request_threshold"`
	MaxRequestBodySize   int64         `yaml:"max_request_body_size" mapstructure:"max_request_body_size" json:"max_request_body_size"`
	MaxResponseBodySize  int64         `yaml:"max_response_body_size" mapstructure:"max_response_body_size" json:"max_response_body_size"`
	SkipPaths            []string      `yaml:"skip_paths" mapstructure:"skip_paths" json:"skip_paths"`
}

// CORSConfig CORS中间件配置。
type CORSConfig struct {
	Enabled          bool          `yaml:"enabled" mapstructure:"enabled" json:"enabled"`
	AllowAllOrigins  bool          `yaml:"allow_all_origins" mapstructure:"allow_all_origins" json:"allow_all_origins"`
	AllowOrigins     []string      `yaml:"allow_origins" mapstructure:"allow_origins" json:"allow_origins"`
	AllowMethods     []string      `yaml:"allow_methods" mapstructure:"allow_methods" json:"allow_methods"`
	AllowHeaders     []string      `yaml:"allow_headers" mapstructure:"allow_headers" json:"allow_headers"`
	ExposeHeaders    []string      `yaml:"expose_headers" mapstructure:"expose_headers" json:"expose_headers"`
	AllowCredentials bool          `yaml:"allow_credentials" mapstructure:"allow_credentials" json:"allow_credentials"`
	MaxAge           time.Duration `yaml:"max_age" mapstructure:"max_age" json:"max_age"`
}

// RateLimitConfig 限流中间件配置（与 middleware.RateLimitConfig 对齐，不含运行时的函数字段）。
type RateLimitConfig struct {
	Enabled           bool          `yaml:"enabled" mapstructure:"enabled" json:"enabled"`
	RequestsPerSecond int           `yaml:"requests_per_second" mapstructure:"requests_per_second" json:"requests_per_second"`
	BurstSize         int           `yaml:"burst_size" mapstructure:"burst_size" json:"burst_size"`
	WindowSize        time.Duration `yaml:"window_size" mapstructure:"window_size" json:"window_size"`
	Strategy          string        `yaml:"strategy" mapstructure:"strategy" json:"strategy"`
	SkipPaths         []string      `yaml:"skip_paths" mapstructure:"skip_paths" json:"skip_paths"`
	SkipIPs           []string      `yaml:"skip_ips" mapstructure:"skip_ips" json:"skip_ips"`
	Message           string        `yaml:"message" mapstructure:"message" json:"message"`
	StatusCode        int           `yaml:"status_code" mapstructure:"status_code" json:"status_code"`
}

// ExecutorConfig 执行器配置
type ExecutorConfig struct {
	// 执行器类型
	Types []string `yaml:"types" mapstructure:"types" json:"types"`

	// 默认执行器
	Default string `yaml:"default" mapstructure:"default" json:"default"`

	// 执行器配置
	Configs map[string]interface{} `yaml:"configs" mapstructure:"configs" json:"configs"`

	// 资源限制
	ResourceLimits *ResourceLimitsConfig `yaml:"resource_limits" mapstructure:"resource_limits" json:"resource_limits"`

	// 工具路径
	ToolPaths map[string]string `yaml:"tool_paths" mapstructure:"tool_paths" json:"tool_paths"`
}

// ResourceLimitsConfig 资源限制配置
type ResourceLimitsConfig struct {
	// CPU限制（核数）
	CPU float64 `yaml:"cpu" mapstructure:"cpu" json:"cpu"`

	// 内存限制（MB）
	Memory int64 `yaml:"memory" mapstructure:"memory" json:"memory"`

	// 磁盘限制（MB）
	Disk int64 `yaml:"disk" mapstructure:"disk" json:"disk"`

	// 网络带宽限制（Mbps）
	Network int64 `yaml:"network" mapstructure:"network" json:"network"`

	// 进程数限制
	Processes int `yaml:"processes" mapstructure:"processes" json:"processes"`

	// 文件描述符限制
	FileDescriptors int `yaml:"file_descriptors" mapstructure:"file_descriptors" json:"file_descriptors"`
}

// MonitorConfig 监控配置
type MonitorConfig struct {
	// 是否启用监控
	Enabled bool `yaml:"enabled" mapstructure:"enabled" json:"enabled"`

	// 监控间隔
	Interval time.Duration `yaml:"interval" mapstructure:"interval" json:"interval"`

	// 指标收集器
	Collectors []string `yaml:"collectors" mapstructure:"collectors" json:"collectors"`

	// 告警规则
	AlertRules []AlertRuleConfig `yaml:"alert_rules" mapstructure:"alert_rules" json:"alert_rules"`

	// 数据保留时间
	RetentionPeriod time.Duration `yaml:"retention_period" mapstructure:"retention_period" json:"retention_period"`
}

// AlertRuleConfig 告警规则配置
type AlertRuleConfig struct {
	// 规则名称
	Name string `yaml:"name" mapstructure:"name" json:"name"`

	// 指标名称
	Metric string `yaml:"metric" mapstructure:"metric" json:"metric"`

	// 条件
	Condition string `yaml:"condition" mapstructure:"condition" json:"condition"`

	// 阈值
	Threshold float64 `yaml:"threshold" mapstructure:"threshold" json:"threshold"`

	// 持续时间
	Duration time.Duration `yaml:"duration" mapstructure:"duration" json:"duration"`

	// 告警级别
	Severity string `yaml:"severity" mapstructure:"severity" json:"severity"`

	// 告警消息
	Message string `yaml:"message" mapstructure:"message" json:"message"`
}

// SecurityConfig 安全配置
type SecurityConfig struct {
	// API密钥
	APIKey string `yaml:"api_key" mapstructure:"api_key" json:"api_key" env:"AGENT_API_KEY"`

	// JWT密钥
	JWTSecret string `yaml:"jwt_secret" mapstructure:"jwt_secret" json:"jwt_secret" env:"JWT_SECRET"`

	// JWT过期时间
	JWTExpiration time.Duration `yaml:"jwt_expiration" mapstructure:"jwt_expiration" json:"jwt_expiration"`

	// 加密密钥
	EncryptionKey string `yaml:"encryption_key" mapstructure:"encryption_key" json:"encryption_key" env:"ENCRYPTION_KEY"`

	// IP白名单
	IPWhitelist []string `yaml:"ip_whitelist" mapstructure:"ip_whitelist" json:"ip_whitelist"`

	// 是否启用IP白名单
	EnableIPWhitelist bool `yaml:"enable_ip_whitelist" mapstructure:"enable_ip_whitelist" json:"enable_ip_whitelist"`
}

// PluginsConfig 插件模块配置（未来规划，当前未接入）。
type PluginsConfig struct {
	Enabled       bool   `yaml:"enabled" mapstructure:"enabled" json:"enabled"`
	Path          string `yaml:"path" mapstructure:"path" json:"path"`
	AutoLoad      bool   `yaml:"auto_load" mapstructure:"auto_load" json:"auto_load"`
	MaxConcurrent int    `yaml:"max_concurrent" mapstructure:"max_concurrent" json:"max_concurrent"`
}

// ScanConfig Scan 模块配置（未来规划，当前未接入）。
type ScanConfig struct {
	Enabled           bool              `yaml:"enabled" mapstructure:"enabled" json:"enabled"`
	AssetScan         *ScanModuleConfig `yaml:"asset_scan" mapstructure:"asset_scan" json:"asset_scan"`
	VulnerabilityScan *ScanModuleConfig `yaml:"vulnerability_scan" mapstructure:"vulnerability_scan" json:"vulnerability_scan"`
	PortScan          *ScanModuleConfig `yaml:"port_scan" mapstructure:"port_scan" json:"port_scan"`
}

// ScanModuleConfig Scan 子模块配置（未来规划）。
type ScanModuleConfig struct {
	Enabled  bool          `yaml:"enabled" mapstructure:"enabled" json:"enabled"`
	Interval time.Duration `yaml:"interval" mapstructure:"interval" json:"interval"`
	Targets  []string      `yaml:"targets" mapstructure:"targets" json:"targets"`
}

// LoadConfig 加载配置
func LoadConfig(configPath ...string) (*Config, error) {
	// 使用新的配置加载器
	var path string
	if len(configPath) > 0 && configPath[0] != "" {
		path = configPath[0]
	}

	loader := NewConfigLoader(path, "NEOAGENT")
	config, err := loader.LoadConfig()
	if err != nil {
		return nil, err
	}

	// 设置全局配置
	globalConfig = config
	return config, nil
}

// GetConfig 获取配置（单例模式）
var globalConfig *Config

func GetConfig() *Config {
	if globalConfig == nil {
		var err error
		globalConfig, err = LoadConfig("")
		if err != nil {
			panic(fmt.Sprintf("Failed to load config: %v", err))
		}
	}
	return globalConfig
}

// ReloadConfig 重新加载配置
func ReloadConfig() error {
	newConfig, err := LoadConfig("")
	if err != nil {
		return err
	}

	globalConfig = newConfig
	return nil
}
