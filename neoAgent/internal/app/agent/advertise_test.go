package agent

import (
	"errors"
	"testing"

	"neoagent/internal/config"
)

func advertiseTestConfig(env, listen, advertise string) *config.Config {
	return &config.Config{
		App:    &config.AppConfig{Environment: env},
		Server: &config.ServerConfig{Host: listen, AdvertiseHost: advertise},
	}
}

func TestResolveAdvertiseHost_ExplicitWins(t *testing.T) {
	host, source, err := resolveAdvertiseHost(advertiseTestConfig("production", "0.0.0.0", "10.0.0.5"))
	if err != nil || host != "10.0.0.5" || source != advertiseSourceConfig {
		t.Fatalf("host=%q source=%q err=%v", host, source, err)
	}
}

func TestResolveAdvertiseHost_RejectsUnspecifiedOrBad(t *testing.T) {
	for _, advertise := range []string{"0.0.0.0", "::", "http://10.0.0.5", "10.0.0.5:8321"} {
		if _, _, err := resolveAdvertiseHost(advertiseTestConfig("development", "0.0.0.0", advertise)); err == nil {
			t.Fatalf("advertise_host %q should be rejected", advertise)
		}
	}
}

func TestResolveAdvertiseHost_FallbackToSpecificListenHost(t *testing.T) {
	host, source, err := resolveAdvertiseHost(advertiseTestConfig("development", "10.0.0.7", ""))
	if err != nil || host != "10.0.0.7" || source != advertiseSourceListen {
		t.Fatalf("host=%q source=%q err=%v", host, source, err)
	}
}

func TestResolveAdvertiseHost_DetectWhenWildcard(t *testing.T) {
	old := localIPDetector
	localIPDetector = func() (string, error) { return "10.9.8.7", nil }
	defer func() { localIPDetector = old }()

	host, source, err := resolveAdvertiseHost(advertiseTestConfig("development", "0.0.0.0", ""))
	if err != nil || host != "10.9.8.7" || source != advertiseSourceDetect {
		t.Fatalf("host=%q source=%q err=%v", host, source, err)
	}
}

func TestResolveAdvertiseHost_DetectFailureErrors(t *testing.T) {
	old := localIPDetector
	localIPDetector = func() (string, error) { return "", errors.New("no network") }
	defer func() { localIPDetector = old }()

	if _, _, err := resolveAdvertiseHost(advertiseTestConfig("development", "0.0.0.0", "")); err == nil {
		t.Fatal("wildcard listen + detect failure should return error (must not report 0.0.0.0)")
	}
}

func TestResolveAdvertiseHost_LoopbackRejectedInProduction(t *testing.T) {
	if _, _, err := resolveAdvertiseHost(advertiseTestConfig("production", "127.0.0.1", "")); err == nil {
		t.Fatal("loopback listen host must be rejected in production")
	}
	if host, _, err := resolveAdvertiseHost(advertiseTestConfig("development", "127.0.0.1", "")); err != nil || host != "127.0.0.1" {
		t.Fatalf("dev loopback fallback host=%q err=%v", host, err)
	}
	if _, _, err := resolveAdvertiseHost(advertiseTestConfig("production", "0.0.0.0", "127.0.0.1")); err == nil {
		t.Fatal("loopback advertise host must be rejected in production")
	}
}
