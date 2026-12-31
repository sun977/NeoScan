package engine

import (
	"context"
	"errors"
	"net"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeDNS 用于单元测试注入 DNSQuerier。
type fakeDNS struct {
	mu         sync.Mutex
	ipFn       func(ctx context.Context, host string) ([]net.IP, error)
	cnameFn    func(ctx context.Context, host string) (string, error)
	ipCalls    int
	cnameCalls int
}

func (f *fakeDNS) LookupIP(ctx context.Context, network, host string) ([]net.IP, error) {
	f.mu.Lock()
	f.ipCalls++
	f.mu.Unlock()
	if f.ipFn != nil {
		return f.ipFn(ctx, host)
	}
	return nil, &net.DNSError{IsNotFound: true, Err: "no such host", Name: host}
}

func (f *fakeDNS) LookupCNAME(ctx context.Context, host string) (string, error) {
	f.mu.Lock()
	f.cnameCalls++
	f.mu.Unlock()
	if f.cnameFn != nil {
		return f.cnameFn(ctx, host)
	}
	return host, nil
}

func (f *fakeDNS) calls() (ip, cname int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ipCalls, f.cnameCalls
}

func TestResolver_Query_SplitsIPsAndCNAME(t *testing.T) {
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			return []net.IP{
				net.ParseIP("2001:db8::1"),
				net.ParseIP("2.2.2.2"),
				net.ParseIP("1.1.1.1"),
				net.ParseIP("1.1.1.1"),
			}, nil
		},
		cnameFn: func(ctx context.Context, host string) (string, error) {
			return "target.example.com.", nil
		},
	}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Retries: 0, Querier: f})
	entry, err := r.Query(context.Background(), "api.example.com")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if entry.Subdomain != "api.example.com" {
		t.Fatalf("Subdomain = %q", entry.Subdomain)
	}
	if !reflect.DeepEqual(entry.IPv4, []string{"1.1.1.1", "2.2.2.2"}) {
		t.Fatalf("IPv4 = %v, want sorted deduped v4 addresses", entry.IPv4)
	}
	if !reflect.DeepEqual(entry.IPv6, []string{"2001:db8::1"}) {
		t.Fatalf("IPv6 = %v", entry.IPv6)
	}
	if entry.CNAME != "target.example.com" {
		t.Fatalf("CNAME = %q, want target.example.com", entry.CNAME)
	}
	if entry.RTT <= 0 {
		t.Fatalf("RTT = %d, want > 0", entry.RTT)
	}
	if ip, cname := f.calls(); ip != 1 || cname != 1 {
		t.Fatalf("calls ip=%d cname=%d, want 1/1", ip, cname)
	}
}

func TestResolver_Query_NoCNAMEWhenLookupReturnsSelf(t *testing.T) {
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("1.1.1.1")}, nil
		},
		cnameFn: func(ctx context.Context, host string) (string, error) {
			// 无 CNAME 时 Go 的 LookupCNAME 返回查询域名本身（可能带尾点/大小写差异）
			return host + ".", nil
		},
	}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Querier: f})
	entry, err := r.Query(context.Background(), "api.example.com")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if entry.CNAME != "" {
		t.Fatalf("CNAME = %q, want empty when LookupCNAME returns the queried name", entry.CNAME)
	}
}

func TestResolver_Query_NotFoundNotRetried(t *testing.T) {
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			return nil, &net.DNSError{IsNotFound: true, Err: "no such host", Name: host}
		},
	}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Retries: 2, Querier: f})
	_, err := r.Query(context.Background(), "missing.example.com")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if ip, _ := f.calls(); ip != 1 {
		t.Fatalf("LookupIP calls = %d, want 1 (NXDOMAIN must not retry)", ip)
	}
}

func TestResolver_Query_TimeoutRetriedThenSuccess(t *testing.T) {
	var calls int32
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			if atomic.AddInt32(&calls, 1) == 1 {
				return nil, &net.DNSError{IsTimeout: true, Err: "i/o timeout", Name: host}
			}
			return []net.IP{net.ParseIP("1.1.1.1")}, nil
		},
	}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Retries: 1, Querier: f})
	entry, err := r.Query(context.Background(), "api.example.com")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if entry == nil || len(entry.IPv4) != 1 {
		t.Fatalf("entry = %+v", entry)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("LookupIP calls = %d, want 2 (timeout retried once)", got)
	}
}

func TestResolver_Query_QueryFailedRetriedThenSuccess(t *testing.T) {
	var calls int32
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			if atomic.AddInt32(&calls, 1) == 1 {
				return nil, errors.New("SERVFAIL")
			}
			return []net.IP{net.ParseIP("1.1.1.1")}, nil
		},
	}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Retries: 1, Querier: f})
	if _, err := r.Query(context.Background(), "api.example.com"); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("LookupIP calls = %d, want 2", got)
	}
}

func TestResolver_Query_TimeoutExhausted(t *testing.T) {
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			return nil, &net.DNSError{IsTimeout: true, Err: "i/o timeout", Name: host}
		},
	}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Retries: 1, Querier: f})
	_, err := r.Query(context.Background(), "api.example.com")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if ip, _ := f.calls(); ip != 2 {
		t.Fatalf("LookupIP calls = %d, want 2", ip)
	}
}

func TestResolver_Query_PerAttemptTimeout(t *testing.T) {
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	r := NewResolver(ResolverConfig{Timeout: 20 * time.Millisecond, Retries: 0, Querier: f})
	start := time.Now()
	_, err := r.Query(context.Background(), "slow.example.com")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Query took %v, expected per-attempt timeout ~20ms", elapsed)
	}
}

func TestResolver_Query_ParentCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeDNS{}
	r := NewResolver(ResolverConfig{Timeout: time.Second, Querier: f})
	_, err := r.Query(ctx, "api.example.com")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if ip, _ := f.calls(); ip != 0 {
		t.Fatalf("LookupIP calls = %d, want 0 after parent cancel", ip)
	}
}

func TestDialAddr(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"8.8.8.8", "8.8.8.8:53"},
		{"8.8.8.8:5353", "8.8.8.8:5353"},
		{"::1", "[::1]:53"},
		{"[::1]:5353", "[::1]:5353"},
		{"dns.example.com", "dns.example.com:53"},
	}
	for _, tt := range tests {
		if got := dialAddr(tt.in); got != tt.want {
			t.Errorf("dialAddr(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNewDNSServerDial_Fallback(t *testing.T) {
	// 第一个 server 指向一个已关闭的端口（连接失败），第二个 server 是本地监听（应成功）
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen closed port: %v", err)
	}
	closedAddr := closedLn.Addr().String()
	closedLn.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen live port: %v", err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil && c != nil {
			c.Close()
		}
	}()

	dial := newDNSServerDial([]string{closedAddr, ln.Addr().String()})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := dial(ctx, "tcp", "ignored:53")
	if err != nil {
		t.Fatalf("dial should fall back to the second server: %v", err)
	}
	conn.Close()
}

func TestNewDNSServerDial_NoServers(t *testing.T) {
	dial := newDNSServerDial(nil)
	if _, err := dial(context.Background(), "udp", "ignored:53"); err == nil {
		t.Fatal("expected error when no servers configured")
	}
}

func TestSplitIPs_IgnoresNilAndInvalid(t *testing.T) {
	v4, v6 := splitIPs([]net.IP{nil, net.ParseIP("2.2.2.2"), net.ParseIP("1.1.1.1"), net.ParseIP("2.2.2.2")})
	if !reflect.DeepEqual(v4, []string{"1.1.1.1", "2.2.2.2"}) {
		t.Fatalf("v4 = %v", v4)
	}
	if len(v6) != 0 {
		t.Fatalf("v6 = %v, want empty", v6)
	}
}
