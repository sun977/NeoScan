package task

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func newStateTestService() *agentTaskService {
	return &agentTaskService{
		runningTasks: make(map[string]context.CancelFunc),
		taskStates:   make(map[string]*taskState),
	}
}

func TestTaskStateCache_Transitions(t *testing.T) {
	s := newStateTestService()
	ctx := context.Background()

	s.markTaskRunning("t1", "dir_scan")
	tasks, err := s.GetTaskList(ctx)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "t1" || tasks[0].Status != "running" {
		t.Fatalf("after mark running: tasks=%+v err=%v", tasks, err)
	}
	if tasks[0].StartedAt == nil || tasks[0].StartedAt.IsZero() {
		t.Fatal("running task should have started_at")
	}

	task, err := s.GetTask(ctx, "t1")
	if err != nil || task.Type != "dir_scan" || task.Status != "running" {
		t.Fatalf("GetTask=%+v err=%v", task, err)
	}
	status, err := s.GetTaskStatus(ctx, "t1")
	if err != nil || status.Status != "running" || status.StartedAt == nil || status.FinishedAt != nil {
		t.Fatalf("GetTaskStatus=%+v err=%v", status, err)
	}

	s.finishTask("t1", "completed", "")
	status, err = s.GetTaskStatus(ctx, "t1")
	if err != nil || status.Status != "completed" || status.FinishedAt == nil || status.ErrorMsg != "" {
		t.Fatalf("completed status=%+v err=%v", status, err)
	}
	task, _ = s.GetTask(ctx, "t1")
	if task.CompletedAt == nil || task.Status != "completed" {
		t.Fatalf("completed task=%+v", task)
	}

	s.markTaskRunning("t2", "vuln_scan")
	s.finishTask("t2", "failed", "scan failed")
	status, err = s.GetTaskStatus(ctx, "t2")
	if err != nil || status.Status != "failed" || status.ErrorMsg != "scan failed" || status.Message != "scan failed" {
		t.Fatalf("failed status=%+v err=%v", status, err)
	}

	if _, err := s.GetTask(ctx, "missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("GetTask missing err=%v", err)
	}
	if _, err := s.GetTaskStatus(ctx, "missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("GetTaskStatus missing err=%v", err)
	}
}

func TestTaskStateCache_StopTaskCancellationWins(t *testing.T) {
	s := newStateTestService()
	ctx := context.Background()
	cancelled := false
	s.runningTasks["t1"] = func() { cancelled = true }
	s.markTaskRunning("t1", "dir_scan")

	if err := s.StopTask(ctx, "t1"); err != nil {
		t.Fatalf("StopTask err=%v", err)
	}
	if !cancelled {
		t.Fatal("StopTask should call cancel func")
	}
	status, err := s.GetTaskStatus(ctx, "t1")
	if err != nil || status.Status != "cancelled" {
		t.Fatalf("after stop status=%+v err=%v", status, err)
	}

	// 后续 processTask 的执行失败回调不得覆盖 cancelled
	s.finishTask("t1", "failed", "context canceled")
	status, _ = s.GetTaskStatus(ctx, "t1")
	if status.Status != "cancelled" {
		t.Fatalf("terminal state = %s, want cancelled", status.Status)
	}

	// 已有终态/不存在的任务
	if err := s.StopTask(ctx, "missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("missing StopTask err=%v", err)
	}
	s.markTaskRunning("t2", "dir_scan")
	s.finishTask("t2", "completed", "")
	if err := s.StopTask(ctx, "t2"); !errors.Is(err, ErrTaskNotRunning) {
		t.Fatalf("completed StopTask err=%v", err)
	}
}

func TestTaskStateCache_PruneTTLAndCapacity(t *testing.T) {
	oldMax, oldRetention := maxTaskStateEntries, taskStateRetention
	defer func() {
		maxTaskStateEntries, taskStateRetention = oldMax, oldRetention
	}()

	now := time.Now()
	s := newStateTestService()
	maxTaskStateEntries = 3
	taskStateRetention = time.Hour

	s.stateMu.Lock()
	s.taskStates = map[string]*taskState{
		"expired": {Task: Task{ID: "expired", Status: "completed"}, UpdatedAt: now.Add(-2 * time.Hour)},
		"old":     {Task: Task{ID: "old", Status: "completed"}, UpdatedAt: now.Add(-30 * time.Minute)},
		"middle":  {Task: Task{ID: "middle", Status: "failed"}, UpdatedAt: now.Add(-20 * time.Minute)},
		"newest":  {Task: Task{ID: "newest", Status: "completed"}, UpdatedAt: now.Add(-10 * time.Minute)},
		"longrun": {Task: Task{ID: "longrun", Status: "running"}, UpdatedAt: now.Add(-5 * time.Hour)},
	}
	s.pruneTaskStatesLocked(now)
	s.stateMu.Unlock()

	if _, ok := s.taskStates["expired"]; ok {
		t.Fatal("TTL-expired terminal state should be pruned")
	}
	if _, ok := s.taskStates["longrun"]; !ok {
		t.Fatal("running state must not be pruned by TTL/capacity")
	}
	// 容量上限 3：running + 2 个最新终态；最旧的 old 应被淘汰
	if _, ok := s.taskStates["old"]; ok {
		t.Fatal("oldest terminal state should be evicted by capacity")
	}
	if len(s.taskStates) != 3 {
		t.Fatalf("state count = %d, want 3: %+v", len(s.taskStates), s.taskStates)
	}
}

func TestTaskStateCache_ConcurrentAccess(t *testing.T) {
	s := newStateTestService()
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("t%d", i)
			s.markTaskRunning(id, "dir_scan")
			_, _ = s.GetTaskList(ctx)
			_, _ = s.GetTaskStatus(ctx, id)
			s.finishTask(id, "completed", "")
			_, _ = s.GetTask(ctx, id)
		}(i)
	}
	wg.Wait()

	tasks, err := s.GetTaskList(ctx)
	if err != nil || len(tasks) != 20 {
		t.Fatalf("tasks=%d err=%v", len(tasks), err)
	}
}
