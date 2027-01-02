package project

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/host/scan"
)

// 參考了這些套件，或寫明 IsTestProject 的，是 .NET 的測試專案。
var testPackages = regexp.MustCompile(`(?i)<IsTestProject>\s*true|Include="(?:Microsoft\.NET\.Test\.Sdk|xunit(?:\.v3|\.core)?|NUnit|MSTest(?:\.TestFramework)?|TUnit)"|Sdk="MSTest\.Sdk`)

// testProgram 是照 .NET 慣例取名的測試程式，例如 Shop.App.Tests.exe。編譯好的放到別的資料夾之後，旁邊沒有專案檔可以看。
var testProgram = regexp.MustCompile(`\.(?:[A-Za-z]*[a-z])?Tests?(?:\.(?:exe|dll))?$`)

// IsTest 是不是跑測試時開起來的程式。測試常常會開假的主機，不是使用者要打開的網站。
func IsTest(at Place, p scan.Process) bool {
	if inTests(at.Server) {
		return true
	}
	for _, file := range dotnetProjects(filepath.Join(at.Root, filepath.FromSlash(at.Server))) {
		if b, err := os.ReadFile(file); err == nil && testPackages.Match(b) {
			return true
		}
	}
	script := scriptIn(p.Command)
	if all := words(p.Command); len(all) > 0 && testProgram.MatchString(strings.Trim(all[0], `"'`)) || testProgram.MatchString(script) {
		return true
	}
	if script == "" {
		return false
	}
	if !filepath.IsAbs(script) {
		script = filepath.Join(p.Folder, script)
	}
	rel, err := filepath.Rel(at.Root, script) // 專案本身可能就放在叫 tests 的資料夾裡，只看專案裡面的
	return err == nil && inTests(filepath.ToSlash(rel))
}

func inTests(path string) bool {
	parts := strings.Split(strings.ToLower(path), "/")
	if parts[0] == ".." || slices.Contains(parts, "node_modules") {
		return false
	}
	return slices.ContainsFunc(parts, func(name string) bool { return name == "test" || name == "tests" || name == "__tests__" })
}

var scriptFile = regexp.MustCompile(`(?i)\.(?:[cm]?[jt]sx?|py|rb|php|dll)$`)

// scriptIn 是指令執行的檔案，例如 node test/run.js 的 test/run.js。後面的參數不算。
func scriptIn(command string) string {
	all := words(command)
	for _, word := range all[min(1, len(all)):] {
		if word = strings.Trim(word, `"'`); scriptFile.MatchString(word) {
			return filepath.FromSlash(Native(strings.ReplaceAll(word, `\`, "/")))
		}
	}
	return ""
}
