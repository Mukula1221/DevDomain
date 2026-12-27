//go:build !windows

package tray

import "errors"

// Tray 在 macOS 和 Linux 上什麼都不做。
type Tray struct{}

func New(string, func() []Item, func() func()) *Tray { return &Tray{} }

func (t *Tray) Show() error { return nil }

func (t *Tray) Notify(title, text string, click func()) {}

func (t *Tray) Ask(title, text string) bool { return false }

func (t *Tray) Close() {}

func Open(url string) error { return errors.ErrUnsupported }
