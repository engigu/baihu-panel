package utils

import (
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultGitIgnoreRules 默认提供的几个过滤目录与文件规则
var DefaultGitIgnoreRules = []string{
	".git/",
	"node_modules/",
	"__pycache__/",
	".idea/",
	".vscode/",
	"*.log",
	".DS_Store",
}

// GitIgnoreRule 单条解析后的 gitignore 规则
type GitIgnoreRule struct {
	Raw     string
	Negate  bool           // 是否为取反规则 (!)
	OnlyDir bool           // 是否只匹配目录 (以 / 结尾)
	Regex   *regexp.Regexp // 编译后的正则表达式
}

// GitIgnoreMatcher gitignore 规则匹配器
type GitIgnoreMatcher struct {
	rules []GitIgnoreRule
}

// CompileGitIgnore 将规则字符串列表编译为匹配器
func CompileGitIgnore(rules []string) *GitIgnoreMatcher {
	matcher := &GitIgnoreMatcher{}
	for _, raw := range rules {
		rule, ok := parseGitIgnoreRule(raw)
		if ok {
			matcher.rules = append(matcher.rules, rule)
		}
	}
	return matcher
}

func parseGitIgnoreRule(raw string) (GitIgnoreRule, bool) {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, "#") {
		return GitIgnoreRule{}, false
	}

	negate := false
	if strings.HasPrefix(line, "!") {
		negate = true
		line = strings.TrimPrefix(line, "!")
		line = strings.TrimSpace(line)
		if line == "" {
			return GitIgnoreRule{}, false
		}
	}

	onlyDir := false
	if strings.HasSuffix(line, "/") {
		onlyDir = true
		line = strings.TrimSuffix(line, "/")
	}

	isRooted := strings.HasPrefix(line, "/")
	if isRooted {
		line = strings.TrimPrefix(line, "/")
	}

	hasSlash := strings.Contains(line, "/")

	re := patternToRegex(line, hasSlash || isRooted)
	if re == nil {
		return GitIgnoreRule{}, false
	}

	return GitIgnoreRule{
		Raw:     raw,
		Negate:  negate,
		OnlyDir: onlyDir,
		Regex:   re,
	}, true
}

func patternToRegex(pattern string, rooted bool) *regexp.Regexp {
	var sb strings.Builder
	if rooted {
		sb.WriteString(`^`)
	} else {
		sb.WriteString(`(?:^|/)`)
	}

	chars := []rune(pattern)
	n := len(chars)
	for i := 0; i < n; i++ {
		c := chars[i]
		if c == '*' {
			start := i
			for i+1 < n && chars[i+1] == '*' {
				i++
			}
			// 仅当 ** 独占一个路径段时才能跨目录匹配，否则等同于单个 *
			isSegment := i-start == 1 && (start == 0 || chars[start-1] == '/') && (i+1 == n || chars[i+1] == '/')
			switch {
			case !isSegment:
				sb.WriteString(`[^/]*`)
			case i+1 < n:
				// **/ 匹配零个或多个目录
				i++
				sb.WriteString(`(?:.+/)?`)
			default:
				sb.WriteString(`.*`)
			}
		} else if c == '[' && i+1 < n && chars[i+1] == '!' {
			// [!a] 为 gitignore 的取反写法，对应正则的 [^a]，且不匹配路径分隔符
			i++
			sb.WriteString(`[^/`)
		} else if c == '?' {
			sb.WriteString(`[^/]`)
		} else if c == '.' || c == '+' || c == '(' || c == ')' || c == '{' || c == '}' || c == '^' || c == '$' || c == '|' || c == '\\' {
			sb.WriteRune('\\')
			sb.WriteRune(c)
		} else {
			sb.WriteRune(c)
		}
	}
	sb.WriteString(`$`)

	re, err := regexp.Compile(sb.String())
	if err != nil {
		return nil
	}
	return re
}

// Match 检查给定的相对路径是否应该被忽略
// 与 git 一致：上级目录被忽略时，其下所有内容都被忽略，且无法再用 ! 规则恢复
func (m *GitIgnoreMatcher) Match(relPath string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}

	cleanPath := filepath.ToSlash(filepath.Clean(relPath))
	cleanPath = strings.TrimPrefix(cleanPath, "/")
	cleanPath = strings.TrimSuffix(cleanPath, "/")

	if cleanPath == "" || cleanPath == "." {
		return false
	}

	for i, c := range cleanPath {
		if c == '/' && m.matchPath(cleanPath[:i], true) {
			return true
		}
	}
	return m.matchPath(cleanPath, isDir)
}

// matchPath 仅按路径自身匹配规则，不检查其上级目录
func (m *GitIgnoreMatcher) matchPath(cleanPath string, isDir bool) bool {
	matched := false
	for _, rule := range m.rules {
		if rule.OnlyDir && !isDir {
			continue
		}
		if rule.Regex.MatchString(cleanPath) {
			matched = !rule.Negate
		}
	}
	return matched
}
