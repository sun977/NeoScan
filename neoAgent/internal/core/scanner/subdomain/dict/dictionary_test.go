package dict

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp wordlist: %v", err)
	}
	return p
}

func TestLoadBuiltinWordlist(t *testing.T) {
	lines, err := LoadBuiltinWordlist()
	if err != nil {
		t.Fatalf("LoadBuiltinWordlist: %v", err)
	}
	if len(lines) < 1000 {
		t.Fatalf("builtin wordlist has %d lines, want >= 1000", len(lines))
	}
}

func TestNormalizeEntry(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"  API  ", "api"},
		{"WWW", "www"},
		{"api.example.com.", "api.example.com"},
		{"", ""},
		{"# comment", ""},
		{"bad/path", ""},
		{"bad*name", ""},
		{"bad name", ""},
		{"...", ""},
	}
	for _, tt := range tests {
		if got := normalizeEntry(tt.in); got != tt.want {
			t.Errorf("normalizeEntry(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDictionary_ExternalWordlist_AppendAndDedup(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	wl := writeTemp(t, "  API \n# comment\napi\nweb\n\nwww\n")

	d, err := New(Options{Wordlists: []string{wl}, SkipBuiltin: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if d.Total() != 3 {
		t.Fatalf("Total() = %d, want 3", d.Total())
	}

	var got []string
	for {
		entry, ok := d.Next()
		if !ok {
			break
		}
		got = append(got, entry)
	}
	want := []string{"api", "web", "www"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("entries = %v, want %v", got, want)
	}
}

func TestDictionary_SkipBuiltin(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	d, err := New(Options{SkipBuiltin: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if d.Total() != 0 {
		t.Fatalf("Total() = %d, want 0 when skipping builtin and no external wordlist", d.Total())
	}
	if _, ok := d.Next(); ok {
		t.Fatal("Next() should return false for empty dictionary")
	}
}

func TestDictionary_MissingExternalWordlistReturnsError(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	missing := filepath.Join(t.TempDir(), "missing.txt")
	_, err := New(Options{Wordlists: []string{missing}, SkipBuiltin: true})
	if err == nil {
		t.Fatal("missing user wordlist should return error")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Fatalf("error %q should mention the missing path %q", err.Error(), missing)
	}
}

func TestDictionary_BuiltinPlusExternal(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	wl := writeTemp(t, "custom-prefix-xyz\n")

	d, err := New(Options{Wordlists: []string{wl}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if d.Total() < 1001 {
		t.Fatalf("Total() = %d, want >= 1001 (builtin + 1 external)", d.Total())
	}
}

func TestDictionary_MaxSize(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	wl := writeTemp(t, "a\nb\nc\nd\n")
	d, err := New(Options{Wordlists: []string{wl}, SkipBuiltin: true, MaxSize: 2})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if d.Total() != 2 {
		t.Fatalf("Total() = %d, want 2 (MaxSize cap)", d.Total())
	}
}

func TestDictionary_CustomRulesFromEnv(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "custom.txt"), []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatalf("write custom rules: %v", err)
	}
	t.Setenv("NEOSCAN_RULES_DIR", dir)

	d, err := New(Options{SkipBuiltin: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if d.Total() != 2 {
		t.Fatalf("Total() = %d, want 2 from custom rules dir", d.Total())
	}
}

func TestDictionary_ConcurrentNext(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	wl := writeTemp(t, "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n")
	d, err := New(Options{Wordlists: []string{wl}, SkipBuiltin: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const workers = 8
	var mu sync.Mutex
	seen := make(map[string]int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				entry, ok := d.Next()
				if !ok {
					return
				}
				mu.Lock()
				seen[entry]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(seen) != d.Total() {
		t.Fatalf("concurrent Next returned %d unique entries, want %d", len(seen), d.Total())
	}
	for entry, count := range seen {
		if count != 1 {
			t.Fatalf("entry %q returned %d times, want 1", entry, count)
		}
	}
}
