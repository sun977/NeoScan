/**
 * 路由:节点agent路由
 * @author: sun977
 * @date: 2025.10.10
 * @description: 节点agent路由模块
 * @func: 未完成
 */
package router

import (
	"neomaster/internal/pkg/logger"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (r *Router) setupAgentRoutes(v1 *gin.RouterGroup) {
	// Agent公开路由组（不需要认证）
	agentPublicGroup := v1.Group("/agent")
	{
		// ==================== Agent公开接口（不需要认证） ====================
		agentPublicGroup.POST("/register", r.agentHandler.RegisterAgent) // 注册新Agent/更新Agent信息 - 公开接口
		// Agent 从心跳接口可以获得规则版本信息(包含HASH),Agent需要把HASH和本地HASH进行对比，如果HASH不一致则调用Master接口下载新的指纹库快照
	}

	// ==================== Agent主动调用（Agent Pull Master） ====================
	// 说明：
	// - 这部分接口由 Agent 侧主动调用，用于从 Master 拉取规则/文件更新。
	// - 鉴权使用 agent_auth 中间件（GinAgentAuthMiddleware），不要混用用户 JWT。
	agentPullGroup := v1.Group("/agent")
	agentPullGroup.Use(r.middlewareManager.GinAgentAuthMiddleware())
	{
		agentPullGroup.POST("/heartbeat", r.agentHandler.ProcessHeartbeat) // 处理Agent心跳 - 需Agent认证

		// 指纹规则下载接口
		fingerprintGroup := agentPullGroup.Group("/rules")
		{
			fingerprintGroup.GET("/version", r.agentHandler.GetFingerprintVersion)
			fingerprintGroup.GET("/download", r.agentHandler.DownloadFingerprintSnapshot) // 下载指纹库快照(仅下载指纹快照-其他的规则后续补充)
		}
		// POC规则下载接口(预留)
		// pocGroup := agentPullGroup.Group("/poc")
		// {
		// 	pocGroup.GET("/version", r.agentHandler.GetPocVersion)
		// 	pocGroup.GET("/download", r.agentHandler.DownloadPocSnapshot) // 下载POC规则库快照(仅下载POC快照-其他的规则后续补充)
		// }
		// 其他规则下载接口(预留)
	}

	// Agent管理路由组（需要认证）
	agentManageGroup := v1.Group("/agent")
	agentManageGroup.Use(r.middlewareManager.GinJWTAuthMiddleware())
	agentManageGroup.Use(r.middlewareManager.GinUserActiveMiddleware())
	// agentManageGroup.Use(r.middlewareManager.GinRequireAnyRole("user")) // 用户权限检查,用户是否具有user角色
	{
		// ==================== Agent基础管理接口(Master端完全独立实现) ====================
		agentManageGroup.GET("", r.agentHandler.GetAgentList)                   // 获取Agent列表 - 支持分页、status 状态过滤、keyword 关键字模糊查询、tags 标签过滤、capabilities 功能模块过滤 [Master端数据库查询]
		agentManageGroup.GET("/:id", r.agentHandler.GetAgentInfo)               // 根据ID获取Agent信息 [Master端数据库查询]
		agentManageGroup.PATCH("/:id/status", r.agentHandler.UpdateAgentStatus) // 更新Agent状态 - PATCH 对现有资源进行部分修改 [Master端数据库操作]
		agentManageGroup.DELETE("/:id", r.agentHandler.DeleteAgent)             // 删除Agent [Master端数据库操作]

		// ==================== Agent进程控制路由（🔴 需要Agent端配合实现 - 控制Agent进程生命周期） ====================
		agentManageGroup.POST("/:id/start", r.agentStartPlaceholder)     // 🔴 启动Agent进程 [需要Master->Agent通信协议，发送启动命令]
		agentManageGroup.POST("/:id/stop", r.agentStopPlaceholder)       // 🔴 停止Agent进程 [需要Master->Agent通信协议，发送停止命令]
		agentManageGroup.POST("/:id/restart", r.agentRestartPlaceholder) // 🔴 重启Agent进程 [需要Master->Agent通信协议，发送重启命令]
		agentManageGroup.GET("/:id/status", r.agentStatusPlaceholder)    // 🔴 获取Agent实时状态 [需要Agent端实时响应状态信息]

		// ==================== Agent配置管理路由（🟡 混合实现 - Master端存储+Agent端应用） ====================
		agentManageGroup.GET("/:id/config", r.agentGetConfigPlaceholder)    // ✅ 获取Agent配置 [Master端从数据库读取配置]
		agentManageGroup.PUT("/:id/config", r.agentUpdateConfigPlaceholder) // 🟡 更新Agent配置 [Master端存储配置 + 🔴 推送到Agent端应用]

		// ==================== Agent任务管理路由 ====================
		// ============== Agent任务管理路由（🔴 需要Agent端配合实现 - Agent端执行任务） ====================
		// agentManageGroup.GET("/:id/tasks", r.agentHandler.FetchTasks)                        // 🔴 获取Agent当前任务 [需要Agent端返回正在执行的任务状态]
		// agentManageGroup.POST("/:id/tasks/:task_id/status", r.agentHandler.UpdateTaskStatus) // 🔴 更新任务状态 [Agent端上报任务状态]
		// agentManageGroup.POST("/:id/tasks", r.agentCreateTaskPlaceholder)                    // 🔴 分配任务给Agent [需要Master->Agent通信，下发扫描任务]
		// agentManageGroup.GET("/:id/tasks/:task_id", r.agentGetTaskPlaceholder)               // 🔴 获取任务执行状态 [需要Agent端返回任务执行进度和结果]
		// agentManageGroup.DELETE("/:id/tasks/:task_id", r.agentDeleteTaskPlaceholder)         // 🔴 取消Agent任务 [需要Master->Agent通信，取消正在执行的任务]
		// 注意：Agent任务管理路由已迁移至 Orchestrator 模块 (orchestrator_routers.go)
		// 路径保持 /agent/:id/tasks 不变，但由 Orchestrator 的 AgentTaskHandler 处理
		// 此处不再注册，避免路由冲突

		// ==================== Agent性能指标管理路由（🟡 混合实现 - Master读库 + Agent接口） ====================
		// 设计说明：
		// 1) 只读查询走 Master 端数据库（agent_metrics 快照表），不依赖 Agent 实时接口；
		// 2) 拉取动作（pull）需要 Master 主动访问 Agent 的 /metrics 接口，然后将最新数据写回 Master 的 agent_metrics 表；
		// 3) 不保留历史数据（单快照模型），agent_metrics 针对每个 agent_id 仅维护一条最新记录（upsert）。
		agentManageGroup.GET("/:id/metrics", r.agentHandler.GetAgentMetrics)       // 获取指定Agent性能快照 [Master端从AgentMetrics表查询]
		agentManageGroup.GET("/metrics", r.agentHandler.GetAgentListAllMetrics)    // 获取所有Agent性能快照列表 [Master端从AgentMetrics表分页查询]
		agentManageGroup.POST("/:id/metrics/pull", r.agentPullMetricsPlaceholder)  // 🔴 从Agent端拉取该Agent性能并更新 [Master->Agent接口 + Master端数据库更新]
		agentManageGroup.POST("/metrics/pull", r.agentBatchPullMetricsPlaceholder) // 🔴 批量拉取所有Agent性能并更新 [Master->Agent接口并发 + Master端数据库更新]
		agentManageGroup.POST("/:id/metrics", r.agentHandler.CreateAgentMetrics)   // 创建/上报Agent性能指标记录 [Master端数据库插入] Agent/采集器主动上报（push）入库（保留，受限权限）
		agentManageGroup.PUT("/:id/metrics", r.agentHandler.UpdateAgentMetrics)    // 更新Agent性能指标快照 [Master端数据库更新] 手动修复/回填最新快照（保留，受限权限）
		// agentManageGroup.GET("/:id/metrics/history", r.agentGetMetricsHistoryPlaceholder) // 已弃用：历史性能数据（当前为单快照模型，不保留历史）

		// ==================== Agent高级查询和统计路由（Master端完全独立实现 - 数据分析） ====================
		agentManageGroup.GET("/statistics", r.agentHandler.GetAgentStatistics)           // 获取Agent统计信息 [Master端聚合查询：在线数量、状态分布、性能统计]
		agentManageGroup.GET("/load-balance", r.agentHandler.GetAgentLoadBalance)        // 获取Agent负载均衡信息 [Master端计算：任务分配、资源使用率]
		agentManageGroup.GET("/performance", r.agentHandler.GetAgentPerformanceAnalysis) // 获取Agent性能分析 [Master端分析：分布与TopN]
		agentManageGroup.GET("/capacity", r.agentHandler.GetAgentCapacityAnalysis)       // 获取Agent容量分析 [Master端计算：可用容量、扩容建议]

		// ==================== Agent标签管理路由(Master端完全独立实现 - 元数据管理) ====================
		// ----- 分组管理 -----
		// (已移除 AgentGroup 相关路由，“组”功能由标签系统替代，不再保留“组”概念，统一使用标签来实现分组功能)
		// ----- 标签管理 -----
		agentManageGroup.GET("/:id/tags", r.agentHandler.GetAgentTags)      // 获取Agent标签 [Master端查询Agent标签]
		agentManageGroup.POST("/:id/tags", r.agentHandler.AddAgentTag)      // 添加Agent标签 [Master端更新单个标签]
		agentManageGroup.PUT("/:id/tags", r.agentHandler.UpdateAgentTags)   // 更新Agent标签列表（覆盖更新为指定列表）
		agentManageGroup.DELETE("/:id/tags", r.agentHandler.RemoveAgentTag) // 移除Agent标签 [Master端删除指定标签]

		// ==================== Agent通信和控制路由（🔴 需要Agent端配合实现 - 跨网络通信） ====================
		agentManageGroup.POST("/:id/command", r.agentSendCommandPlaceholder)             // 🔴 发送控制命令到Agent [需要Master->Agent通信协议，发送自定义命令]
		agentManageGroup.GET("/:id/command/:cmd_id", r.agentGetCommandStatusPlaceholder) // 🔴 获取命令执行状态 [需要Agent端返回命令执行结果]
		agentManageGroup.POST("/:id/sync", r.agentSyncConfigPlaceholder)                 // 🔴 同步配置到Agent [需要Master->Agent推送配置并确认应用]
		agentManageGroup.POST("/:id/upgrade", r.agentUpgradePlaceholder)                 // 🔴 升级Agent版本 [需要Agent端支持版本升级机制]
		agentManageGroup.POST("/:id/reset", r.agentResetPlaceholder)                     // 🔴 重置Agent配置 [需要Agent端重置到默认配置]

		// ==================== Agent监控和告警路由（🔴 需要Agent端配合实现 - 实时监控） ====================
		agentManageGroup.GET("/:id/alerts", r.agentGetAlertsPlaceholder)                // 🟡 获取Agent告警信息 [Master端存储告警 + 🔴 Agent端实时告警]
		agentManageGroup.POST("/:id/alerts", r.agentCreateAlertPlaceholder)             // ✅ 创建Agent告警规则 [Master端存储告警规则]
		agentManageGroup.PUT("/:id/alerts/:alert_id", r.agentUpdateAlertPlaceholder)    // ✅ 更新Agent告警规则 [Master端更新告警规则]
		agentManageGroup.DELETE("/:id/alerts/:alert_id", r.agentDeleteAlertPlaceholder) // ✅ 删除Agent告警规则 [Master端删除告警规则]
		agentManageGroup.GET("/:id/monitor", r.agentGetMonitorPlaceholder)              // 🔴 获取Agent监控状态 [需要Agent端返回实时监控数据]
		agentManageGroup.POST("/:id/monitor/start", r.agentStartMonitorPlaceholder)     // 🔴 启动Agent监控 [需要Agent端启动监控进程]
		agentManageGroup.POST("/:id/monitor/stop", r.agentStopMonitorPlaceholder)       // 🔴 停止Agent监控 [需要Agent端停止监控进程]

		// ==================== Agent日志管理路由（🟡 混合实现 - 日志收集） ====================
		agentManageGroup.GET("/:id/logs", r.agentGetLogsPlaceholder) // 🟡 获取Agent日志 [✅ Master端存储的日志 或 🔴 Agent端实时日志]

		// ==================== Agent健康检查路由（🟡 混合实现 - 连通性检查） ====================
		agentManageGroup.GET("/:id/health", r.agentHealthCheckPlaceholder) // 🔴 Agent健康检查 [需要Agent端响应健康状态]
		agentManageGroup.GET("/:id/ping", r.agentPingPlaceholder)          // ✅ Agent连通性检查 [Master端可通过网络ping检测]
	}
}

// ==================== Agent基础管理占位符（已实现的功能移除占位符） ====================

// 以下占位符函数保留，用于未来功能扩展

// agentStartPlaceholder 启动Agent占位符
func (r *Router) agentStartPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "启动Agent功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// agentStopPlaceholder 停止Agent占位符
func (r *Router) agentStopPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "停止Agent功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// agentRestartPlaceholder 重启Agent占位符
func (r *Router) agentRestartPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "重启Agent功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// agentStatusPlaceholder 获取Agent状态占位符
func (r *Router) agentStatusPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "获取Agent状态功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// ==================== Agent配置管理占位符 ====================

// agentGetConfigPlaceholder 获取Agent配置占位符
func (r *Router) agentGetConfigPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "获取Agent配置功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// agentUpdateConfigPlaceholder 更新Agent配置占位符
func (r *Router) agentUpdateConfigPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "更新Agent配置功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// ==================== Agent任务管理占位符 ====================

// ==================== Agent日志管理占位符 ====================

// agentGetLogsPlaceholder 获取Agent日志占位符
func (r *Router) agentGetLogsPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "获取Agent日志功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// ==================== Agent健康检查占位符 ====================

// agentHealthCheckPlaceholder Agent健康检查占位符
func (r *Router) agentHealthCheckPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "Agent健康检查功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// agentPingPlaceholder Agent连通性检查占位符
func (r *Router) agentPingPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "Agent连通性检查功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
	})
}

// ==================== Agent性能指标管理占位符（🟡 混合实现：Master读库 + Agent接口） ====================

// agentGetMetricsPlaceholder 获取Agent性能指标占位符
// agentGetMetricsHistoryPlaceholder 获取Agent历史性能数据占位符
// agentCreateMetricsPlaceholder 创建Agent性能指标记录占位符
// agentUpdateMetricsPlaceholder 更新Agent性能指标占位符
// agentListAllMetricsPlaceholder 获取所有Agent性能快照列表占位符

// agentPullMetricsPlaceholder 从Agent端拉取该Agent的性能并更新占位符
// 说明：
// - 路由：POST /api/v1/agent/:id/metrics/pull
// - 职责：Master主动调用Agent的 /metrics 接口获取实时性能数据，并将结果upsert到Master端的 agent_metrics 表。
// - 分层：Handler/Router → Service（agentMonitorService.PullAndUpdateOne）→ Agent HTTP Client（GetMetrics）→ Repo（UpdateAgentMetrics）→ DB
// - 注意：需要Agent端实现 /metrics 接口；建议限制权限，仅管理员可触发。
func (r *Router) agentPullMetricsPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "从Agent端拉取该Agent性能并更新功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"timestamp": logger.NowFormatted(),
		"note":      "需要Agent端实现 /metrics 接口；此操作将更新Master库",
	})
}

// agentBatchPullMetricsPlaceholder 批量拉取所有Agent的性能并更新占位符
// 说明：
// - 路由：POST /api/v1/agent/metrics/pull
// - 职责：遍历所有已注册Agent，批量调用其 /metrics 接口获取实时性能，并统一upsert到Master端的 agent_metrics 表。
// - 分层：Handler/Router → Service（agentMonitorService.BatchPullAndUpdate）→ Agent HTTP Client（并发GetMetrics）→ Repo（UpdateAgentMetrics）→ DB
// - 注意：需要并发控制、超时与失败统计；建议限制权限，仅管理员可触发。
func (r *Router) agentBatchPullMetricsPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "批量拉取Agent性能并更新功能待实现",
		"status":    "placeholder",
		"timestamp": logger.NowFormatted(),
		"note":      "需要Agent端实现 /metrics 接口；此路由将并发拉取并更新Master库",
	})
}

// ==================== Agent高级查询和统计占位符（Master端独立实现） ====================
// agentGetStatisticsPlaceholder 获取Agent统计信息占位符
// agentGetLoadBalancePlaceholder 获取Agent负载均衡信息占位符
// agentGetPerformancePlaceholder 获取Agent性能分析占位符
// agentGetCapacityPlaceholder 获取Agent容量分析占位符

// ==================== Agent分组和标签管理占位符（Master端独立实现） ====================

// agentGetGroupsPlaceholder 获取Agent分组列表占位符
// agentCreateGroupPlaceholder 创建Agent分组占位符
// agentUpdateGroupPlaceholder 更新Agent分组占位符
// agentDeleteGroupPlaceholder 删除Agent分组占位符
// agentAddToGroupPlaceholder 将Agent添加到分组占位符
// agentRemoveFromGroupPlaceholder 从分组中移除Agent占位符
// agentGetTagsPlaceholder 获取Agent标签占位符
// agentAddTagsPlaceholder 添加Agent标签占位符

// ==================== Agent通信和控制占位符（需要Agent端配合实现） ====================

// agentSendCommandPlaceholder 发送控制命令到Agent占位符
func (r *Router) agentSendCommandPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "发送控制命令到Agent功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentGetCommandStatusPlaceholder 获取命令执行状态占位符
func (r *Router) agentGetCommandStatusPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "获取命令执行状态功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"cmd_id":    c.Param("cmd_id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentSyncConfigPlaceholder 同步配置到Agent占位符
func (r *Router) agentSyncConfigPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "同步配置到Agent功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentUpgradePlaceholder 升级Agent版本占位符
func (r *Router) agentUpgradePlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "升级Agent版本功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentResetPlaceholder 重置Agent配置占位符
func (r *Router) agentResetPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "重置Agent配置功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// ==================== Agent监控和告警占位符（需要Agent端配合实现） ====================

// agentGetAlertsPlaceholder 获取Agent告警信息占位符
func (r *Router) agentGetAlertsPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "获取Agent告警信息功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentCreateAlertPlaceholder 创建Agent告警规则占位符
func (r *Router) agentCreateAlertPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "创建Agent告警规则功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentUpdateAlertPlaceholder 更新Agent告警规则占位符
func (r *Router) agentUpdateAlertPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "更新Agent告警规则功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"alert_id":  c.Param("alert_id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentDeleteAlertPlaceholder 删除Agent告警规则占位符
func (r *Router) agentDeleteAlertPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "删除Agent告警规则功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"alert_id":  c.Param("alert_id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentGetMonitorPlaceholder 获取Agent监控状态占位符
func (r *Router) agentGetMonitorPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "获取Agent监控状态功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentStartMonitorPlaceholder 启动Agent监控占位符
func (r *Router) agentStartMonitorPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "启动Agent监控功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}

// agentStopMonitorPlaceholder 停止Agent监控占位符
func (r *Router) agentStopMonitorPlaceholder(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message":   "停止Agent监控功能待实现",
		"status":    "placeholder",
		"agent_id":  c.Param("id"),
		"note":      "需要Agent端配合实现",
		"timestamp": logger.NowFormatted(),
	})
}
