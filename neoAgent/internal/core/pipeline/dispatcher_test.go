package pipeline

import (
	"reflect"
	"testing"

	"neoagent/internal/core/model"
	vulnresult "neoagent/internal/core/scanner/vuln/result"
)

func TestVulnTargetsFromContext_WebResults(t *testing.T) {
	ctx := NewPipelineContext("10.0.0.1")
	ctx.AddWebResult(&model.WebResult{URL: "https://b.example.com"})
	ctx.AddWebResult(&model.WebResult{URL: "https://a.example.com"})
	ctx.AddWebResult(&model.WebResult{URL: "https://b.example.com"})
	ctx.AddWebResult(nil)

	got := vulnTargetsFromContext(ctx)
	want := []string{"https://a.example.com", "https://b.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("vulnTargetsFromContext() = %v, want %v", got, want)
	}
}

func TestVulnTargetsFromContext_FallbackToWebServices(t *testing.T) {
	ctx := NewPipelineContext("10.0.0.1")
	ctx.SetService(22, &model.PortServiceResult{Service: "ssh"})
	ctx.SetService(80, &model.PortServiceResult{Service: "http"})
	ctx.SetService(443, &model.PortServiceResult{Service: "https"})
	ctx.SetService(8443, &model.PortServiceResult{Service: "ssl/http"})

	got := vulnTargetsFromContext(ctx)
	want := []string{"http://10.0.0.1:80", "https://10.0.0.1:443", "https://10.0.0.1:8443"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("vulnTargetsFromContext() = %v, want %v", got, want)
	}
}

func TestVulnTargetsFromContext_Empty(t *testing.T) {
	if got := vulnTargetsFromContext(NewPipelineContext("10.0.0.1")); len(got) != 0 {
		t.Fatalf("expected no targets, got %v", got)
	}
	if got := vulnTargetsFromContext(nil); len(got) != 0 {
		t.Fatalf("expected no targets for nil context, got %v", got)
	}
}

func TestTechStackTags(t *testing.T) {
	ctx := NewPipelineContext("10.0.0.1")
	ctx.AddWebResult(&model.WebResult{TechStack: []string{"Nginx", "PHP", "Spring Boot", "nginx", "  "}})
	ctx.AddWebResult(nil)
	ctx.AddWebResult(&model.WebResult{TechStack: []string{"Java"}})

	got := techStackTags(ctx)
	want := []string{"java", "nginx", "php", "spring-boot"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("techStackTags() = %v, want %v", got, want)
	}
}

func TestVulnFindingToModel(t *testing.T) {
	f := &vulnresult.VulnFinding{ID: "tpl-1", Name: "Example", Severity: "high", Description: "d", Reference: "r"}
	got := vulnFindingToModel(f)
	want := &model.VulnResult{ID: "tpl-1", Name: "Example", Severity: "high", Description: "d", Reference: "r"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("vulnFindingToModel() = %+v, want %+v", got, want)
	}

	// 有 CVE 时优先作为 ID
	got = vulnFindingToModel(&vulnresult.VulnFinding{ID: "tpl-2", CVE: "CVE-2024-0001"})
	if got.ID != "CVE-2024-0001" || got.Name != "tpl-2" {
		t.Fatalf("CVE fallback mapping = %+v", got)
	}
	if got := vulnFindingToModel(nil); got == nil {
		t.Fatal("nil finding should return non-nil empty model")
	}
}
