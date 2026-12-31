// Package dict 提供 SubdomainScanner 的前缀字典管理能力。
// 内置字典通过 go:embed 编译进二进制，零配置启动；
// 用户字典通过 -w/--wordlists 追加；
// 运行时自定义字典从 rules/subdomain/custom/*.txt 加载。
//
// 注意：此包仅供 scanner/subdomain 包内部使用，不对其他扫描器暴露（原子扫描器隔离原则）。
package dict

import (
	"bufio"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed wordlists
var wordlistsFS embed.FS

// LoadBuiltinWordlist 加载内置前缀字典 wordlists/default.txt。
// 返回原始行（含注释/空行），由 Dictionary 统一做规范化与去重。
func LoadBuiltinWordlist() ([]string, error) {
	f, err := wordlistsFS.Open("wordlists/default.txt")
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	// 单行最长 1MB，防御异常大行
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

// loadExternalWordlist 读取外部字典文件。
// 空行与 # 开头的注释行会被跳过（此处至少跳过 # 注释；空白规范化在 Dictionary 中做）。
func loadExternalWordlist(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, scanner.Err()
}

// loadCustomRules 从 rules/subdomain/custom/*.txt 加载运行时自定义字典。
// 多路径 fallback 依次尝试（覆盖不同运行目录），命中第一个存在的目录即加载；
// NEOSCAN_RULES_DIR 环境变量作为最高优先级路径（与 DirScanner 的约定一致，
// 指向自定义字典目录本身）。不引用任何其他扫描器的代码（原子扫描器隔离原则）。
func loadCustomRules() []string {
	candidateDirs := []string{}
	if envDir := os.Getenv("NEOSCAN_RULES_DIR"); envDir != "" {
		candidateDirs = append(candidateDirs, envDir)
	}
	candidateDirs = append(candidateDirs,
		"rules/subdomain/custom",
		"../rules/subdomain/custom",
		"../../rules/subdomain/custom",
		"../../../rules/subdomain/custom",
		"../../../../rules/subdomain/custom",
		"../../../../../rules/subdomain/custom",
		"neoAgent/rules/subdomain/custom",
	)

	for _, dir := range candidateDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue // 目录不存在或无法读取，尝试下一个
		}

		var all []string
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
				continue
			}
			fullPath := filepath.Join(dir, entry.Name())
			lines, loadErr := loadExternalWordlist(fullPath)
			if loadErr != nil {
				continue
			}
			all = append(all, lines...)
		}
		if len(all) > 0 {
			return all
		}
		// 目录已确认存在但无可用文件，不继续 fallback
		return nil
	}
	return nil
}
