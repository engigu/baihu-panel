package utils

import (
	"testing"
)

func TestGitIgnoreMatcher(t *testing.T) {
	rules := []string{
		".git/",
		"node_modules/",
		"__pycache__/",
		"*.log",
		"!important.log",
		"build/output",
	}

	m := CompileGitIgnore(rules)

	tests := []struct {
		path     string
		isDir    bool
		expected bool
	}{
		{".git", true, true},
		{".git", false, false}, // .git/ only matches dir
		{"node_modules", true, true},
		{"src/node_modules", true, true},
		{"test.log", false, true},
		{"sub/dir/app.log", false, true},
		{"important.log", false, false}, // negated by !important.log
		{"sub/important.log", false, false},
		{"build/output", false, true},
		{"src/main.go", false, false},
		{"dist/bundle.js", false, false},
	}

	for _, tt := range tests {
		got := m.Match(tt.path, tt.isDir)
		if got != tt.expected {
			t.Errorf("Match(%q, isDir=%v) = %v; want %v", tt.path, tt.isDir, got, tt.expected)
		}
	}
}

// 预期结果均与 git check-ignore 一致
func TestGitIgnoreMatcher_GitSemantics(t *testing.T) {
	tests := []struct {
		rules    []string
		path     string
		isDir    bool
		expected bool
	}{
		// 上级目录被忽略时，其中的文件也被忽略
		{[]string{"logs/"}, "logs/app.txt", false, true},
		{[]string{"logs/"}, "src/logs/2026/app.txt", false, true},
		{[]string{"logs/"}, "logs", false, false},
		{[]string{"/build"}, "build/out/a.js", false, true},
		{[]string{"/build"}, "src/build/a.js", false, false},
		{[]string{"logs/", "!logs/keep.txt"}, "logs/keep.txt", false, true},
		{[]string{"logs/*", "!logs/keep.txt"}, "logs/keep.txt", false, false},
		// **/ 匹配零个或多个目录
		{[]string{"src/**/dist"}, "src/dist", true, true},
		{[]string{"src/**/dist"}, "src/a/b/dist", true, true},
		{[]string{"src/**/dist"}, "src/a/mydist", true, false},
		{[]string{"**/dist"}, "dist", true, true},
		{[]string{"src/**"}, "src", true, false},
		{[]string{"src/**"}, "src/a/b.js", false, true},
		// 未独占路径段的 ** 等同于 *
		{[]string{"src/a**b"}, "src/a/b", false, false},
		// [!...] 取反字符组
		{[]string{"file[!0-9].txt"}, "fileA.txt", false, true},
		{[]string{"file[!0-9].txt"}, "file1.txt", false, false},
		{[]string{"src/a[!b]c"}, "src/a/c", false, false},
	}

	for _, tt := range tests {
		got := CompileGitIgnore(tt.rules).Match(tt.path, tt.isDir)
		if got != tt.expected {
			t.Errorf("rules=%q Match(%q, isDir=%v) = %v; want %v", tt.rules, tt.path, tt.isDir, got, tt.expected)
		}
	}
}
