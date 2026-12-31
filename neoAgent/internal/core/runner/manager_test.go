package runner

import (
	"context"
	"reflect"
	"testing"

	"neoagent/internal/core/model"
)

type stubRunner struct {
	name model.TaskType
}

func (s *stubRunner) Name() model.TaskType { return s.name }

func (s *stubRunner) Run(ctx context.Context, task *model.Task) ([]*model.TaskResult, error) {
	return nil, nil
}

func TestRunnerManager_SupportedTaskTypes(t *testing.T) {
	m := &RunnerManager{runners: make(map[model.TaskType]Runner)}
	m.Register(&stubRunner{name: model.TaskTypeWebScan})
	m.Register(&stubRunner{name: model.TaskTypeDirScan})
	m.Register(&stubRunner{name: model.TaskTypePortScan})

	got := m.SupportedTaskTypes()
	want := []model.TaskType{model.TaskTypeDirScan, model.TaskTypePortScan, model.TaskTypeWebScan}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedTaskTypes() = %v, want %v", got, want)
	}

	// 返回的必须是副本：调用方修改不应影响 RunnerManager 内部状态。
	got[0] = model.TaskTypeRawCmd
	if again := m.SupportedTaskTypes(); !reflect.DeepEqual(again, want) {
		t.Fatalf("SupportedTaskTypes() was affected by caller mutation: %v, want %v", again, want)
	}
}

func TestNewRunnerManager_RegistersExpectedTaskTypes(t *testing.T) {
	m := NewRunnerManager()
	want := []model.TaskType{
		model.TaskTypeApiScan,
		model.TaskTypeBrute,
		model.TaskTypeDirScan,
		model.TaskTypeIpAliveScan,
		model.TaskTypeOsScan,
		model.TaskTypePortScan,
		model.TaskTypeProxyScan,
		model.TaskTypeServiceScan,
		model.TaskTypeSubdomain,
		model.TaskTypeVulnScan,
		model.TaskTypeWebScan,
	}
	if got := m.SupportedTaskTypes(); !reflect.DeepEqual(got, want) {
		t.Fatalf("NewRunnerManager registered task types = %v, want %v", got, want)
	}
}
