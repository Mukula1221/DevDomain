// Package tray 在 Windows 右下角放小圖示，左鍵打開管理畫面，右鍵跳出清單。macOS 和 Linux 上不做事。
package tray

// Item 是清單上的一行。沒有文字的是分隔線。
type Item struct {
	Text   string
	Detail string // 寫在右邊
	Icon   rune   // 放在前面，Windows 圖示字型裡的字
	Do     func() // 沒有的話只能看，不能按
	More   []Item // 展開的下一層
}

// 圖示字型裡的字，Windows 10 和 11 的號碼一樣。
const (
	Window = '\uE737'
	Globe  = '\uE774'
	Play   = '\uE768'
	Stop   = '\uE71A'
	Power  = '\uE7E8'
	Update = '\uE896'
)
