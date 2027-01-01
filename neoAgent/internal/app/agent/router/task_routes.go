/**
 * 路由:任务管理路由
 * @author: sun977
 * @date: 2025.10.21
 * @description: Agent端任务管理路由（入站 API，供 Master/运维查询与控制）
 * @func: 任务管理相关路由注册；所有 Task 路由均需独立入站鉴权与 scope 校验
 */
package router

import (
	"path"

	"neoagent/internal/app/agent/auth"
	"neoagent/internal/app/agent/middleware"
	"neoagent/internal/handler/task"
	"neoagent/internal/pkg/logger"

	"github.com/gin-gonic/gin"
)

// setupTaskRoutes 设置任务管理路由。
//
// 所有 Task 路由都经过独立入站鉴权（默认 API Key，X-API-Key）；未配置鉴权时
// 返回 503，不匿名放行。只读接口要求 task:read，控制接口要求 task:control。
func setupTaskRoutes(apiGroup *gin.RouterGroup, taskHandler task.AgentTaskHandler, inboundAuth *middleware.InboundAuth) {
	logger.Info("注册任务管理路由开始")

	if inboundAuth == nil {
		// 防御：即使调用方漏传，也不能让 Task 路由无鉴权运行
		inboundAuth = middleware.NewInboundAuth(nil, path.Join(apiGroup.BasePath(), "task"))
	}

	requireRead := inboundAuth.RequireScope(auth.ScopeTaskRead)
	requireControl := inboundAuth.RequireScope(auth.ScopeTaskControl)

	taskGroup := apiGroup.Group("/task")
	taskGroup.Use(inboundAuth.Handler())
	{
		// 任务生命周期管理
		taskGroup.POST("/create", requireControl, taskHandler.CreateTask)
		taskGroup.POST("/start", requireControl, taskHandler.StartTask)
		taskGroup.POST("/pause", requireControl, taskHandler.PauseTask)
		taskGroup.POST("/resume", requireControl, taskHandler.ResumeTask)
		taskGroup.POST("/stop", requireControl, taskHandler.StopTask)
		taskGroup.POST("/cancel", requireControl, taskHandler.CancelTask)

		// 任务查询和状态（只读）
		taskGroup.GET("/list", requireRead, taskHandler.GetTaskList)
		taskGroup.GET("/:id", requireRead, taskHandler.GetTask)
		taskGroup.GET("/:id/status", requireRead, taskHandler.GetTaskStatus)
		taskGroup.GET("/:id/progress", requireRead, taskHandler.GetTaskProgress)
		taskGroup.GET("/:id/result", requireRead, taskHandler.GetTaskResult)
		taskGroup.GET("/:id/logs", requireRead, taskHandler.GetTaskLogs)

		// 任务配置和更新（控制）
		taskGroup.PUT("/:id/config", requireControl, taskHandler.UpdateTaskConfig)
		taskGroup.PUT("/:id/priority", requireControl, taskHandler.UpdateTaskPriority)

		// 任务队列管理
		taskGroup.GET("/queue", requireRead, taskHandler.GetTaskQueue)
		taskGroup.POST("/queue/clear", requireControl, taskHandler.ClearTaskQueue)

		// 任务统计和监控（只读）
		taskGroup.GET("/stats", requireRead, taskHandler.GetTaskStats)
		taskGroup.GET("/metrics", requireRead, taskHandler.GetTaskMetrics)
	}

	logger.Info("任务管理路由注册完成")
}
