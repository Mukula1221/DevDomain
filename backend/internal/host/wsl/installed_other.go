//go:build !windows

package wsl

// Installed 只有 Windows 才有。
func Installed() []string { return nil }
