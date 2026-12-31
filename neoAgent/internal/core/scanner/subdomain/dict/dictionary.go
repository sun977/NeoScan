package dict

import (
	"fmt"
	"strings"
	"sync"

	"neoagent/internal/pkg/logger"
)

const (
	// defaultMaxSize 字典条目上限，防止内存爆炸（与 DirScanner 一致）。
	defaultMaxSize = 500_000
)

// Options 字典构建选项。
type Options struct {
	Wordlists   []string // 用户额外指定的字典文件路径（追加到内置字典）
	SkipBuiltin bool     // 跳过内置字典，仅使用外部字典（--no-builtin）
	MaxSize     int      // 条目上限，<=0 使用 defaultMaxSize
}

// Dictionary 是线程安全的前缀队列迭代器。
//
// design:
//   - main 队列：已去重、规范化的前缀，初始化后只读
//   - Next() 会被多个 worker 并发调用，必须加锁
type Dictionary struct {
	mu    sync.Mutex
	main  []string
	cur   int
	total int
}

// New 创建并初始化字典。加载顺序：
//  1. 内置字典（go:embed wordlists/default.txt），--no-builtin 时跳过
//  2. opts.Wordlists 中用户指定的额外文件
//  3. 运行时自定义字典 rules/subdomain/custom/*.txt
//
// 所有条目统一做规范化（trim、转小写、忽略空行与 # 注释、去重），并受 MaxSize 上限约束。
func New(opts Options) (*Dictionary, error) {
	maxSize := opts.MaxSize
	if maxSize <= 0 {
		maxSize = defaultMaxSize
	}

	seen := make(map[string]struct{})
	main := make([]string, 0, 1024)

	add := func(lines []string) {
		for _, line := range lines {
			if len(main) >= maxSize {
				return
			}
			entry := normalizeEntry(line)
			if entry == "" {
				continue
			}
			if _, exists := seen[entry]; exists {
				continue
			}
			seen[entry] = struct{}{}
			main = append(main, entry)
		}
	}

	// 1. 内置字典（测试场景可通过 SkipBuiltin 跳过）
	if !opts.SkipBuiltin {
		builtin, err := LoadBuiltinWordlist()
		if err != nil {
			logger.Warnf("[SubdomainDict] Failed to load builtin wordlist: %v", err)
		} else {
			add(builtin)
		}
	}

	// 2. 用户额外指定的字典文件（追加）
	// 用户显式通过 -w/--wordlists 指定的文件读取失败时必须报错（fail fast），
	// 不能仅记录日志后继续——否则在 --no-builtin 场景下会静默变成空字典，
	// 最终只输出"未发现扫描结果"，掩盖真实原因。
	for _, wlPath := range opts.Wordlists {
		lines, err := loadExternalWordlist(wlPath)
		if err != nil {
			return nil, fmt.Errorf("load wordlist %q: %w", wlPath, err)
		}
		add(lines)
	}

	// 3. 运行时自定义字典 rules/subdomain/custom/*.txt
	add(loadCustomRules())

	logger.Infof("[SubdomainDict] Dictionary initialized: %d entries (max=%d)", len(main), maxSize)
	return &Dictionary{main: main, total: len(main)}, nil
}

// normalizeEntry 规范化单个前缀：trim、转小写、去首尾点；跳过空行、注释与非法字符。
func normalizeEntry(line string) string {
	entry := strings.TrimSpace(line)
	if entry == "" || strings.HasPrefix(entry, "#") {
		return ""
	}
	entry = strings.ToLower(entry)
	entry = strings.Trim(entry, ".")
	if entry == "" {
		return ""
	}
	// 前缀不应包含空白、路径分隔符或通配符
	if strings.ContainsAny(entry, " \t\r\n/*?") {
		return ""
	}
	return entry
}

// Next 返回下一个前缀；队列耗尽返回 ("", false)。
// 内部加锁，支持多 worker 并发调用（-race 安全）。
func (d *Dictionary) Next() (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cur >= len(d.main) {
		return "", false
	}
	entry := d.main[d.cur]
	d.cur++
	return entry, true
}

// Total 返回字典总条目数。
func (d *Dictionary) Total() int {
	if d == nil {
		return 0
	}
	return d.total
}
