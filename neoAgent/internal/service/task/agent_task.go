/**
 * Agent任务管理服务
 * @author: sun977
 * @date: 2025.10.21
 * @description: 处理Agent与Master端的任务交互（Outbound）和本地任务管理（Inbound）
 * @func:
 *  1. Outbound: 轮询Master任务 -> 转换 -> 执行 -> 上报结果
 *  2. Inbound: 响应API请求 -> 控制任务状态
 */
package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"neoagent/internal/config"
	"neoagent/internal/core/runner"
	modelComm "neoagent/internal/model/client"
	"neoagent/internal/pkg/logger"
	"neoagent/internal/service/adapter"
	"neoagent/internal/service/client"
)

var (
	// ErrTaskNotFound 表示当前进程的任务态缓存中没有该任务（可能不存在、已过期或 Agent 重启）。
	ErrTaskNotFound = errors.New("task not found")
	// ErrTaskNotRunning 表示任务存在但当前不在运行中，不能 stop/cancel。
	ErrTaskNotRunning = errors.New("task not running")
)

// 任务态缓存参数（测试可在同包内调整）。
var (
	maxTaskStateEntries = 256
	taskStateRetention  = time.Hour
)

// taskState 是当前进程内的任务状态快照（不保存结果/日志）。
type taskState struct {
	Task      Task
	Message   string
	UpdatedAt time.Time
}

// AgentTaskService Agent任务管理服务接口
type AgentTaskService interface {
	// ==================== Lifecycle Methods (Outbound 能力) ====================
	// StartWorker 启动任务轮询工作者，负责从Master拉取任务并执行
	StartWorker(ctx context.Context, interval time.Duration)

	// ==================== Agent任务管理（Inbound 能力 - 响应Master端/本地API命令） ====================
	GetTaskList(ctx context.Context) ([]*Task, error)          // 获取Agent任务列表 [响应Master端GET /:id/tasks]
	CreateTask(ctx context.Context, task *Task) (*Task, error) // 创建新任务 [响应Master端POST /:id/tasks]
	GetTask(ctx context.Context, taskID string) (*Task, error) // 获取特定任务信息 [响应Master端GET /:id/tasks/:task_id]
	DeleteTask(ctx context.Context, taskID string) error       // 删除任务 [响应Master端DELETE /:id/tasks/:task_id]

	// ==================== 任务执行控制（Inbound & Internal） ====================
	StartTask(ctx context.Context, taskID string) error                    // 启动任务执行
	StopTask(ctx context.Context, taskID string) error                     // 停止任务执行
	PauseTask(ctx context.Context, taskID string) error                    // 暂停任务执行
	ResumeTask(ctx context.Context, taskID string) error                   // 恢复任务执行
	GetTaskStatus(ctx context.Context, taskID string) (*TaskStatus, error) // 获取任务执行状态

	// ==================== 任务结果管理（Inbound） ====================
	GetTaskResult(ctx context.Context, taskID string) (*TaskResult, error) // 获取任务执行结果
	GetTaskLog(ctx context.Context, taskID string) ([]string, error)       // 获取任务执行日志
	CleanupTask(ctx context.Context, taskID string) error                  // 清理任务资源
}

// agentTaskService Agent任务管理服务实现
type agentTaskService struct {
	masterService client.MasterService
	runnerManager *runner.RunnerManager
	translator    *adapter.TaskTranslator
	config        *config.Config

	// runningTasks 维护正在运行的任务的取消函数
	// Key: TaskID, Value: CancelFunc
	runningTasks map[string]context.CancelFunc
	mu           sync.RWMutex

	// taskStates 是有界的内存任务态缓存（不含结果/日志），供入站 Task API 查询。
	taskStates map[string]*taskState
	stateMu    sync.RWMutex
}

// NewAgentTaskService 创建Agent任务管理服务实例
// 注入必要的依赖：Master通信服务、Runner管理器、任务转换器、配置
func NewAgentTaskService(
	masterService client.MasterService, // Master通信服务
	runnerManager *runner.RunnerManager, // Runner管理器
	translator *adapter.TaskTranslator, // 任务转换器
	cfg *config.Config,
) AgentTaskService {
	return &agentTaskService{
		masterService: masterService,
		runnerManager: runnerManager,
		translator:    translator,
		config:        cfg,
		runningTasks:  make(map[string]context.CancelFunc),
		taskStates:    make(map[string]*taskState),
	}
}

// ==================== Lifecycle Methods (Outbound 能力) ====================

// StartWorker 启动任务轮询工作者
// 这是一个阻塞调用（通常在goroutine中运行），直到ctx被取消
func (s *agentTaskService) StartWorker(ctx context.Context, interval time.Duration) {
	logger.LogSystemEvent("TaskService", "Worker", "Starting task worker loop...", logger.InfoLevel, nil)

	// 1. 启动 Poller 获取任务通道
	taskChan := s.masterService.StartTaskPoller(ctx, interval)

	// 2. 消费任务
	for {
		select {
		case <-ctx.Done():
			logger.LogSystemEvent("TaskService", "Worker", "Task worker loop stopped", logger.InfoLevel, nil)
			return
		case tasks, ok := <-taskChan:
			if !ok {
				return
			}
			// 处理一批任务
			for _, task := range tasks {
				// 并发处理任务
				go s.processTask(ctx, task)
			}
		}
	}
}

// processTask 处理单个任务（Outbound 核心逻辑）
func (s *agentTaskService) processTask(parentCtx context.Context, task modelComm.Task) {
	taskID := task.TaskID
	logger.LogSystemEvent("TaskService", "ProcessTask", fmt.Sprintf("Processing task: %s (%s)", taskID, task.TaskType), logger.InfoLevel, nil)

	taskType := task.TaskType
	if taskType == "" {
		taskType = task.ToolName
	}
	s.markTaskRunning(taskID, taskType)

	// 1. 上报状态：Running
	if err := s.masterService.ReportTask(parentCtx, taskID, "running", "", ""); err != nil {
		logger.LogSystemEvent("TaskService", "ReportTask", fmt.Sprintf("Failed to report running status for task %s: %v", taskID, err), logger.ErrorLevel, nil)
		// 即使上报失败，也尝试继续执行，或者选择终止
	}

	// 2. 创建任务上下文（用于支持取消）
	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.runningTasks[taskID] = cancel
	s.mu.Unlock()

	// 确保任务结束时清理
	defer func() {
		s.mu.Lock()
		delete(s.runningTasks, taskID)
		s.mu.Unlock()
		cancel()
	}()

	// 3. 转换任务模型 (Master Model -> Core Model)
	coreTask, err := s.translator.ToCoreTask(&task)
	if err != nil {
		errMsg := fmt.Sprintf("Failed to translate task: %v", err)
		logger.LogSystemEvent("TaskService", "TranslateTask", fmt.Sprintf("%s: %v", errMsg, err), logger.ErrorLevel, nil)
		s.masterService.ReportTask(parentCtx, taskID, "failed", "", errMsg)
		s.finishTask(taskID, "failed", errMsg)
		return
	}

	// 4. 执行任务
	results, err := s.runnerManager.Execute(ctx, coreTask)

	// 5. 处理结果并上报
	if err != nil {
		// 任务执行失败
		errMsg := fmt.Sprintf("Task execution failed: %v", err)
		logger.LogSystemEvent("TaskService", "ExecuteTask", fmt.Sprintf("%s: %v", errMsg, err), logger.ErrorLevel, nil)
		s.masterService.ReportTask(parentCtx, taskID, "failed", "", errMsg)
		s.finishTask(taskID, "failed", errMsg)
	} else {
		// 任务执行成功
		s.finishTask(taskID, "completed", "")
		// 序列化结果
		resultJSON, _ := json.Marshal(results)
		// 注意：ReportTask 的 result 字段可能需要根据 Master 的期望格式进行调整
		// 这里简单将 coreModel.TaskResult 数组序列化后上报
		if err := s.masterService.ReportTask(parentCtx, taskID, "completed", string(resultJSON), ""); err != nil {
			logger.LogSystemEvent("TaskService", "ReportResult", fmt.Sprintf("Failed to report completion for task %s: %v", taskID, err), logger.ErrorLevel, nil)
		} else {
			logger.LogSystemEvent("TaskService", "TaskCompleted", fmt.Sprintf("Task %s completed successfully", taskID), logger.InfoLevel, nil)
		}
	}
}

// ==================== Agent任务管理实现 (Inbound 能力) ====================

// GetTaskList 获取Agent任务列表（当前进程内的运行中与最近终态任务，不含结果/日志）。
func (s *agentTaskService) GetTaskList(ctx context.Context) ([]*Task, error) {
	now := time.Now()
	s.stateMu.Lock()
	s.ensureTaskStatesLocked()
	s.pruneTaskStatesLocked(now)
	tasks := make([]*Task, 0, len(s.taskStates))
	for _, st := range s.taskStates {
		tasks = append(tasks, copyTask(&st.Task))
	}
	s.stateMu.Unlock()

	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].CreatedAt.Equal(tasks[j].CreatedAt) {
			return tasks[i].ID < tasks[j].ID
		}
		return tasks[i].CreatedAt.Before(tasks[j].CreatedAt)
	})
	return tasks, nil
}

// CreateTask 创建新任务 (通常用于 Debug 或 本地触发)
func (s *agentTaskService) CreateTask(ctx context.Context, task *Task) (*Task, error) {
	// 实际场景中，Agent 主要被动接收 Master 任务。
	// 如果支持本地创建，逻辑类似 processTask，但需要先构造 modelComm.Task
	return nil, fmt.Errorf("CreateTask not fully implemented for local trigger yet")
}

// GetTask 获取特定任务信息（仅来自当前进程的任务态缓存）。
func (s *agentTaskService) GetTask(ctx context.Context, taskID string) (*Task, error) {
	s.stateMu.Lock()
	s.ensureTaskStatesLocked()
	s.pruneTaskStatesLocked(time.Now())
	st, ok := s.taskStates[taskID]
	if ok {
		task := copyTask(&st.Task)
		s.stateMu.Unlock()
		return task, nil
	}
	s.stateMu.Unlock()
	return nil, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
}

// DeleteTask 删除任务 (通常意味着停止并清理)
func (s *agentTaskService) DeleteTask(ctx context.Context, taskID string) error {
	return s.StopTask(ctx, taskID)
}

// ==================== 任务执行控制实现 ====================

// StartTask 启动任务执行 (用于重试或手动启动，暂未实现)
func (s *agentTaskService) StartTask(ctx context.Context, taskID string) error {
	return fmt.Errorf("StartTask not implemented, use Master distribution for new tasks")
}

// StopTask 停止任务执行 (Inbound -> Outbound Control)
func (s *agentTaskService) StopTask(ctx context.Context, taskID string) error {
	s.mu.Lock()
	cancel, ok := s.runningTasks[taskID]
	s.mu.Unlock()

	s.stateMu.Lock()
	s.ensureTaskStatesLocked()
	now := time.Now()
	s.pruneTaskStatesLocked(now)
	st, stateExists := s.taskStates[taskID]
	if !ok {
		s.stateMu.Unlock()
		if stateExists {
			return fmt.Errorf("%w: %s", ErrTaskNotRunning, taskID)
		}
		return fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}

	if st == nil {
		st = &taskState{Task: Task{ID: taskID, CreatedAt: now}}
		s.taskStates[taskID] = st
	}
	if st.Task.Status == "running" || st.Task.Status == "" {
		st.Task.Status = "cancelled"
		st.Task.CompletedAt = &now
		st.Message = "cancelled by API"
		st.UpdatedAt = now
	}
	s.stateMu.Unlock()

	// 调用 cancel 函数，这将导致 processTask 中的 runnerManager.Execute 接收到 context done 信号
	cancel()
	logger.LogSystemEvent("TaskService", "StopTask", fmt.Sprintf("Stop signal sent to task: %s", taskID), logger.InfoLevel, nil)
	return nil
}

// PauseTask 暂停任务执行
func (s *agentTaskService) PauseTask(ctx context.Context, taskID string) error {
	return fmt.Errorf("PauseTask functionality not supported by current runners")
}

// ResumeTask 恢复任务执行
func (s *agentTaskService) ResumeTask(ctx context.Context, taskID string) error {
	return fmt.Errorf("ResumeTask functionality not supported by current runners")
}

// GetTaskStatus 获取任务执行状态。
func (s *agentTaskService) GetTaskStatus(ctx context.Context, taskID string) (*TaskStatus, error) {
	s.stateMu.Lock()
	s.ensureTaskStatesLocked()
	s.pruneTaskStatesLocked(time.Now())
	st, ok := s.taskStates[taskID]
	if !ok {
		s.stateMu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	status := &TaskStatus{
		TaskID:     taskID,
		Status:     st.Task.Status,
		Progress:   0,
		Message:    st.Message,
		ErrorMsg:   st.Task.ErrorMsg,
		Timestamp:  st.UpdatedAt,
		StartedAt:  copyTimePtr(st.Task.StartedAt),
		FinishedAt: copyTimePtr(st.Task.CompletedAt),
	}
	s.stateMu.Unlock()
	return status, nil
}

// ==================== 任务结果管理实现 ====================

// GetTaskResult 获取任务执行结果
func (s *agentTaskService) GetTaskResult(ctx context.Context, taskID string) (*TaskResult, error) {
	return nil, fmt.Errorf("local result storage not implemented, please check Master")
}

// GetTaskLog 获取任务执行日志
func (s *agentTaskService) GetTaskLog(ctx context.Context, taskID string) ([]string, error) {
	return []string{}, fmt.Errorf("local log storage not implemented")
}

// CleanupTask 清理任务资源
func (s *agentTaskService) CleanupTask(ctx context.Context, taskID string) error {
	// StopTask 已经包含了基本的清理（通过 defer）
	// 如果有额外的磁盘文件清理，可以在这里实现
	return nil
}

// ==================== 任务态缓存内部实现 ====================

func (s *agentTaskService) ensureTaskStatesLocked() {
	if s.taskStates == nil {
		s.taskStates = make(map[string]*taskState)
	}
}

func (s *agentTaskService) markTaskRunning(taskID, taskType string) {
	if taskID == "" {
		return
	}
	now := time.Now()
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.ensureTaskStatesLocked()
	if st, ok := s.taskStates[taskID]; ok {
		st.Task.Status = "running"
		st.Task.StartedAt = &now
		st.Task.CompletedAt = nil
		st.Task.ErrorMsg = ""
		st.Message = ""
		st.UpdatedAt = now
		if st.Task.Type == "" {
			st.Task.Type = taskType
		}
	} else {
		s.taskStates[taskID] = &taskState{
			Task: Task{
				ID:        taskID,
				Type:      taskType,
				Status:    "running",
				CreatedAt: now,
				StartedAt: &now,
			},
			UpdatedAt: now,
		}
	}
	s.pruneTaskStatesLocked(now)
}

func (s *agentTaskService) finishTask(taskID, status, errorMsg string) {
	if taskID == "" {
		return
	}
	now := time.Now()
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.ensureTaskStatesLocked()
	st, ok := s.taskStates[taskID]
	if !ok {
		st = &taskState{Task: Task{ID: taskID, CreatedAt: now}}
		s.taskStates[taskID] = st
	}
	// 已通过 stop/cancel 标记取消的任务，不让后续执行结果覆盖“cancelled”。
	if st.Task.Status == "cancelled" {
		st.UpdatedAt = now
		return
	}
	st.Task.Status = status
	st.Task.CompletedAt = &now
	st.Task.ErrorMsg = errorMsg
	st.Message = errorMsg
	st.UpdatedAt = now
	s.pruneTaskStatesLocked(now)
}

// pruneTaskStatesLocked 清理过期终态记录，并在超出容量上限时淘汰最旧的终态记录。
// 运行中任务不会被淘汰；调用方必须持有 stateMu 写锁。
func (s *agentTaskService) pruneTaskStatesLocked(now time.Time) {
	if len(s.taskStates) == 0 {
		return
	}
	for id, st := range s.taskStates {
		if st == nil || st.Task.Status == "running" {
			continue
		}
		if now.Sub(st.UpdatedAt) > taskStateRetention {
			delete(s.taskStates, id)
		}
	}
	if maxTaskStateEntries <= 0 || len(s.taskStates) <= maxTaskStateEntries {
		return
	}
	type entry struct {
		id      string
		updated time.Time
	}
	terminated := make([]entry, 0, len(s.taskStates))
	for id, st := range s.taskStates {
		if st == nil || st.Task.Status == "running" {
			continue
		}
		terminated = append(terminated, entry{id: id, updated: st.UpdatedAt})
	}
	sort.Slice(terminated, func(i, j int) bool {
		return terminated[i].updated.Before(terminated[j].updated)
	})
	for _, e := range terminated {
		if len(s.taskStates) <= maxTaskStateEntries {
			break
		}
		delete(s.taskStates, e.id)
	}
}

func copyTask(src *Task) *Task {
	if src == nil {
		return nil
	}
	dst := *src
	dst.StartedAt = copyTimePtr(src.StartedAt)
	dst.CompletedAt = copyTimePtr(src.CompletedAt)
	return &dst
}

func copyTimePtr(src *time.Time) *time.Time {
	if src == nil {
		return nil
	}
	v := *src
	return &v
}

// ==================== 数据模型定义 (Service Level DTOs) ====================

// Task 任务信息 (API Response Object)
type Task struct {
	ID          string                 `json:"id"`                     // 任务ID
	Name        string                 `json:"name,omitempty"`         // 任务名称
	Type        string                 `json:"type,omitempty"`         // 任务类型：scan, monitor, update等
	Status      string                 `json:"status"`                 // 任务状态：running, completed, failed, cancelled
	Priority    int                    `json:"priority"`               // 任务优先级
	Config      map[string]interface{} `json:"config,omitempty"`       // 任务配置参数
	CreatedAt   time.Time              `json:"created_at"`             // 首次记录时间
	StartedAt   *time.Time             `json:"started_at,omitempty"`   // 开始时间
	CompletedAt *time.Time             `json:"completed_at,omitempty"` // 完成时间
	ErrorMsg    string                 `json:"error_msg,omitempty"`    // 错误摘要（仅终态失败/取消失败等）
	// TODO: 添加更多任务字段
	// Target      string    `json:"target"`       // 扫描目标
	// Progress    int       `json:"progress"`     // 执行进度
	// ErrorMsg    string    `json:"error_msg"`    // 错误信息
}

// TaskStatus 任务执行状态
type TaskStatus struct {
	TaskID     string     `json:"task_id"`               // 任务ID
	Status     string     `json:"status"`                // 执行状态：running, completed, failed, cancelled
	Progress   int        `json:"progress"`              // 执行进度（当前无真实进度来源，固定 0）
	Message    string     `json:"message,omitempty"`     // 状态描述/错误摘要
	ErrorMsg   string     `json:"error_msg,omitempty"`   // 错误摘要（失败时）
	Timestamp  time.Time  `json:"timestamp"`             // 状态更新时间
	StartedAt  *time.Time `json:"started_at,omitempty"`  // 开始时间
	FinishedAt *time.Time `json:"finished_at,omitempty"` // 结束时间
	// TODO: 添加更多状态字段
	// CPUUsage    float64 `json:"cpu_usage"`    // CPU使用率
	// MemoryUsage float64 `json:"memory_usage"` // 内存使用率
	// NetworkIO   int64   `json:"network_io"`   // 网络IO
}

// TaskResult 任务执行结果
type TaskResult struct {
	TaskID    string    `json:"task_id"`   // 任务ID
	Status    string    `json:"status"`    // 执行状态：success, failed
	Message   string    `json:"message"`   // 结果描述
	Data      any       `json:"data"`      // 结果数据
	Timestamp time.Time `json:"timestamp"` // 结果时间戳
	// TODO: 添加更多结果字段
	// Duration    time.Duration `json:"duration"`     // 执行耗时
	// ResultCount int           `json:"result_count"` // 结果数量
	// ErrorCount  int           `json:"error_count"`  // 错误数量
}
