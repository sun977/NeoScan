/**
 * Agent任务处理器
 * @author: sun977
 * @date: 2025.10.21
 * @description: 处理 Master/管理端发送的任务状态查询与控制 HTTP 请求
 * @func: 只读查询 + stop/cancel 真实实现；其余能力明确 501 待实现，不返回假成功
 */
package task

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"neoagent/internal/model/base"
	serviceTask "neoagent/internal/service/task"
)

// AgentTaskHandler Agent任务处理器接口
type AgentTaskHandler interface {
	// ==================== Agent任务管理（响应Master端命令） ====================
	GetTaskList(c *gin.Context) // 获取Agent任务列表 [响应Master端GET /:id/tasks]
	CreateTask(c *gin.Context)  // 创建新任务 [响应Master端POST /:id/tasks]
	GetTask(c *gin.Context)     // 获取特定任务信息 [响应Master端GET /:id/tasks/:task_id]
	DeleteTask(c *gin.Context)  // 删除任务 [响应Master端DELETE /:id/tasks/:task_id]

	// ==================== 任务执行控制 ====================
	StartTask(c *gin.Context)     // 启动任务执行
	StopTask(c *gin.Context)      // 停止任务执行
	PauseTask(c *gin.Context)     // 暂停任务执行
	ResumeTask(c *gin.Context)    // 恢复任务执行
	GetTaskStatus(c *gin.Context) // 获取任务执行状态
	CancelTask(c *gin.Context)    // 取消任务执行

	// ==================== 任务查询和监控 ====================
	ListTasks(c *gin.Context)       // 列出所有任务（兼容旧路径；未实现）
	GetTaskProgress(c *gin.Context) // 获取任务进度
	GetTaskLogs(c *gin.Context)     // 获取任务日志（复数形式）

	// ==================== 任务配置管理 ====================
	UpdateTaskConfig(c *gin.Context)   // 更新任务配置
	UpdateTaskPriority(c *gin.Context) // 更新任务优先级

	// ==================== 任务队列管理 ====================
	GetTaskQueue(c *gin.Context)   // 获取任务队列
	ClearTaskQueue(c *gin.Context) // 清空任务队列

	// ==================== 任务统计监控 ====================
	GetTaskStats(c *gin.Context)   // 获取任务统计信息
	GetTaskMetrics(c *gin.Context) // 获取任务指标信息

	// ==================== 任务结果管理 ====================
	GetTaskResult(c *gin.Context) // 获取任务执行结果
	GetTaskLog(c *gin.Context)    // 获取任务执行日志（单数形式）
	CleanupTask(c *gin.Context)   // 清理任务资源
}

// agentTaskHandler Agent任务处理器实现
type agentTaskHandler struct {
	taskService serviceTask.AgentTaskService
}

// NewAgentTaskHandler 创建Agent任务处理器实例
func NewAgentTaskHandler(taskService serviceTask.AgentTaskService) AgentTaskHandler {
	return &agentTaskHandler{taskService: taskService}
}

// ==================== 已实现：任务查询/控制 ====================

// GetTaskList 获取Agent任务列表（当前进程内的运行中与最近终态任务）。
func (h *agentTaskHandler) GetTaskList(c *gin.Context) {
	page := parseIntParam(c, "page", 1)
	if page < 1 {
		page = 1
	}
	size := parseIntParam(c, "size", 10)
	if size < 1 {
		size = 10
	}
	statusFilter := strings.TrimSpace(c.Query("status"))

	tasks, err := h.taskService.GetTaskList(c.Request.Context())
	if err != nil {
		writeInternalError(c, "获取任务列表失败", err)
		return
	}

	if statusFilter != "" {
		filtered := make([]*serviceTask.Task, 0, len(tasks))
		for _, task := range tasks {
			if task != nil && strings.EqualFold(task.Status, statusFilter) {
				filtered = append(filtered, task)
			}
		}
		tasks = filtered
	}

	total := len(tasks)
	start := (page - 1) * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	pagedTasks := tasks[start:end]

	c.JSON(http.StatusOK, base.APIResponse{
		Code:    http.StatusOK,
		Status:  "success",
		Message: "任务列表获取成功",
		Data: map[string]interface{}{
			"tasks": pagedTasks,
			"pagination": map[string]interface{}{
				"page":       page,
				"size":       size,
				"total":      total,
				"total_page": (total + size - 1) / size,
			},
			"filter": map[string]interface{}{
				"status": statusFilter,
			},
		},
	})
}

// GetTask 获取特定任务信息。
func (h *agentTaskHandler) GetTask(c *gin.Context) {
	taskID, ok := taskIDFromRequest(c)
	if !ok {
		writeMissingTaskID(c)
		return
	}
	task, err := h.taskService.GetTask(c.Request.Context(), taskID)
	if err != nil {
		if errors.Is(err, serviceTask.ErrTaskNotFound) {
			writeNotFound(c, "任务不存在或已过期")
			return
		}
		writeInternalError(c, "获取任务信息失败", err)
		return
	}
	c.JSON(http.StatusOK, base.APIResponse{
		Code:    http.StatusOK,
		Status:  "success",
		Message: "任务信息获取成功",
		Data:    task,
	})
}

// GetTaskStatus 获取任务执行状态。
func (h *agentTaskHandler) GetTaskStatus(c *gin.Context) {
	taskID, ok := taskIDFromRequest(c)
	if !ok {
		writeMissingTaskID(c)
		return
	}
	status, err := h.taskService.GetTaskStatus(c.Request.Context(), taskID)
	if err != nil {
		if errors.Is(err, serviceTask.ErrTaskNotFound) {
			writeNotFound(c, "任务不存在或已过期")
			return
		}
		writeInternalError(c, "获取任务状态失败", err)
		return
	}
	c.JSON(http.StatusOK, base.APIResponse{
		Code:    http.StatusOK,
		Status:  "success",
		Message: "任务状态获取成功",
		Data:    status,
	})
}

// StopTask 停止任务执行（发送取消信号）。
func (h *agentTaskHandler) StopTask(c *gin.Context) {
	h.controlTask(c, "停止", "stopping")
}

// CancelTask 取消任务执行（当前语义与 stop 相同，发送取消信号）。
func (h *agentTaskHandler) CancelTask(c *gin.Context) {
	h.controlTask(c, "取消", "cancelling")
}

func (h *agentTaskHandler) controlTask(c *gin.Context, action, status string) {
	taskID, ok := taskIDFromRequest(c)
	if !ok {
		writeMissingTaskID(c)
		return
	}
	if err := h.taskService.StopTask(c.Request.Context(), taskID); err != nil {
		switch {
		case errors.Is(err, serviceTask.ErrTaskNotFound):
			writeNotFound(c, "任务不存在")
		case errors.Is(err, serviceTask.ErrTaskNotRunning):
			c.JSON(http.StatusConflict, base.APIResponse{
				Code:    http.StatusConflict,
				Status:  "failed",
				Message: action + "任务失败：任务不在运行中",
				Error:   err.Error(),
			})
		default:
			writeInternalError(c, action+"任务失败", err)
		}
		return
	}
	c.JSON(http.StatusOK, base.APIResponse{
		Code:    http.StatusOK,
		Status:  "success",
		Message: "任务" + action + "信号已发送",
		Data: map[string]interface{}{
			"task_id": taskID,
			"status":  status,
			"time":    time.Now(),
		},
	})
}

// ==================== 不支持/待实现能力：统一 501 ====================

func (h *agentTaskHandler) CreateTask(c *gin.Context)       { notImplemented(c, "创建任务") }
func (h *agentTaskHandler) DeleteTask(c *gin.Context)       { notImplemented(c, "删除任务") }
func (h *agentTaskHandler) StartTask(c *gin.Context)        { notImplemented(c, "启动任务") }
func (h *agentTaskHandler) PauseTask(c *gin.Context)        { notImplemented(c, "暂停任务") }
func (h *agentTaskHandler) ResumeTask(c *gin.Context)       { notImplemented(c, "恢复任务") }
func (h *agentTaskHandler) ListTasks(c *gin.Context)        { notImplemented(c, "列出全部任务") }
func (h *agentTaskHandler) GetTaskProgress(c *gin.Context)  { notImplemented(c, "获取任务进度") }
func (h *agentTaskHandler) GetTaskResult(c *gin.Context)    { notImplemented(c, "获取任务结果") }
func (h *agentTaskHandler) GetTaskLogs(c *gin.Context)      { notImplemented(c, "获取任务日志") }
func (h *agentTaskHandler) GetTaskLog(c *gin.Context)       { notImplemented(c, "获取任务日志") }
func (h *agentTaskHandler) CleanupTask(c *gin.Context)      { notImplemented(c, "清理任务资源") }
func (h *agentTaskHandler) UpdateTaskConfig(c *gin.Context) { notImplemented(c, "更新任务配置") }
func (h *agentTaskHandler) UpdateTaskPriority(c *gin.Context) {
	notImplemented(c, "更新任务优先级")
}
func (h *agentTaskHandler) GetTaskQueue(c *gin.Context)   { notImplemented(c, "获取任务队列") }
func (h *agentTaskHandler) ClearTaskQueue(c *gin.Context) { notImplemented(c, "清空任务队列") }
func (h *agentTaskHandler) GetTaskStats(c *gin.Context)   { notImplemented(c, "获取任务统计") }
func (h *agentTaskHandler) GetTaskMetrics(c *gin.Context) { notImplemented(c, "获取任务指标") }

// ==================== 辅助函数 ====================

func notImplemented(c *gin.Context, feature string) {
	c.JSON(http.StatusNotImplemented, base.APIResponse{
		Code:    http.StatusNotImplemented,
		Status:  "failed",
		Message: feature + " 待实现（暂未实现）",
		Error:   "not implemented",
	})
}

func writeMissingTaskID(c *gin.Context) {
	c.JSON(http.StatusBadRequest, base.APIResponse{
		Code:    http.StatusBadRequest,
		Status:  "failed",
		Message: "任务ID不能为空",
	})
}

func writeNotFound(c *gin.Context, message string) {
	c.JSON(http.StatusNotFound, base.APIResponse{
		Code:    http.StatusNotFound,
		Status:  "failed",
		Message: message,
	})
}

func writeInternalError(c *gin.Context, message string, err error) {
	c.JSON(http.StatusInternalServerError, base.APIResponse{
		Code:    http.StatusInternalServerError,
		Status:  "failed",
		Message: message,
		Error:   err.Error(),
	})
}

// taskIDFromRequest 从路径参数、query 或 JSON body 读取任务 ID。
// 兼容现有 GET /task/:id 与 POST /task/stop、/task/cancel（task_id 放在 query/body）。
func taskIDFromRequest(c *gin.Context) (string, bool) {
	for _, key := range []string{"id", "task_id"} {
		if id := strings.TrimSpace(c.Param(key)); id != "" {
			return id, true
		}
	}
	if id := strings.TrimSpace(c.Query("task_id")); id != "" {
		return id, true
	}
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		var payload struct {
			TaskID string `json:"task_id"`
		}
		if err := c.ShouldBindJSON(&payload); err == nil {
			if id := strings.TrimSpace(payload.TaskID); id != "" {
				return id, true
			}
		}
	}
	return "", false
}

// parseIntParam 解析整数参数（非法时使用默认值）。
func parseIntParam(c *gin.Context, paramName string, defaultValue int) int {
	if paramStr := c.Query(paramName); paramStr != "" {
		if value, err := strconv.Atoi(paramStr); err == nil {
			return value
		}
	}
	return defaultValue
}
