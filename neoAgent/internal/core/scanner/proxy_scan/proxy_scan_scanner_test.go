package proxy_scan

import (
	"context"
	"strings"
	"testing"

	"neoagent/internal/core/model"
)

func TestProxyScanScanner_Name(t *testing.T) {
	if got := NewProxyScanScanner().Name(); got != model.TaskTypeProxyScan {
		t.Fatalf("Name() = %q, want proxy_scan", got)
	}
	if model.TaskTypeProxyScan == model.TaskTypeProxy {
		t.Fatal("proxy_scan must be a distinct TaskType from proxy")
	}
}

func TestProxyScanScanner_Run_PlaceholderError(t *testing.T) {
	s := NewProxyScanScanner()
	task := model.NewTask(model.TaskTypeProxyScan, "127.0.0.1")
	_, err := s.Run(context.Background(), task)
	if err == nil {
		t.Fatal("placeholder Run should return an explicit not-implemented error (never fake success)")
	}
	if !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("error %q should say not implemented", err.Error())
	}
}
