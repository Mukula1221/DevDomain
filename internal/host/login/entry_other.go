//go:build !windows

package login

// Supported 是這個系統能不能用。
const Supported = false

func hidden(host string) string { return host }

func (e Entry) On() bool          { return false }
func (e Entry) Set(on bool) error { return nil }
