// Package qr 把一段文字畫成 QR code，照 ISO/IEC 18004。
// 只做網址用得到的：位元組模式、版本 1 到 10、容錯 M（髒掉一成五還讀得到）。
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// Most 是最多放幾個 byte。
const Most = 213

var errLong = errors.New("qr: too long")

// layout 是一個版本的資料怎麼分塊。long 那幾塊比 short 多一個 byte。
type layout struct {
	data, check int // 每一塊有幾個資料、幾個容錯碼
	short, long int // 各有幾塊
	centers     []int
}

var layouts = []layout{
	{16, 10, 1, 0, nil}, {28, 16, 1, 0, []int{6, 18}}, {44, 26, 1, 0, []int{6, 22}}, {32, 18, 2, 0, []int{6, 26}}, {43, 24, 2, 0, []int{6, 30}},
	{27, 16, 4, 0, []int{6, 34}}, {31, 18, 4, 0, []int{6, 22, 38}}, {38, 22, 2, 2, []int{6, 24, 42}}, {36, 22, 3, 2, []int{6, 26, 46}}, {43, 26, 4, 1, []int{6, 28, 50}},
}

func (l layout) capacity() int { return l.data*l.short + (l.data+1)*l.long }

// Code 是畫好的圖，一格不是黑的就是白的。四周要留 4 格白的才掃得到。
type Code struct {
	size int
	dark []bool
}

func (c Code) Size() int          { return c.size }
func (c Code) Dark(x, y int) bool { return c.dark[y*c.size+x] }

// Encode 挑放得下的最小版本。
func Encode(text string) (Code, error) {
	for i, l := range layouts {
		version := i + 1
		head := 12 // 模式 4 個 bit，長度 8 個 bit
		if version >= 10 {
			head = 20
		}
		if head+8*len(text) <= 8*l.capacity() {
			return draw(version, spread(l, pack(text, head-4, l.capacity()))), nil
		}
	}
	return Code{}, errLong
}

// pack 照規格排成一串 byte，後面補滿。
func pack(text string, lengthBits, capacity int) []byte {
	out := make([]byte, 0, capacity)
	pending, bits := uint32(0), 0
	put := func(v uint32, n int) {
		pending, bits = pending<<n|v, bits+n
		for ; bits >= 8; bits -= 8 {
			out = append(out, byte(pending>>(bits-8)))
			pending &= 1<<(bits-8) - 1
		}
	}
	put(4, 4)
	put(uint32(len(text)), lengthBits)
	for i := range len(text) {
		put(uint32(text[i]), 8)
	}
	put(0, 4) // 前面剛好差 4 個 bit，補完就是整數個 byte
	for pad := byte(0xec); len(out) < capacity; pad ^= 0xec ^ 0x11 {
		out = append(out, pad)
	}
	return out[:capacity]
}

// spread 分塊算容錯碼，再一塊拿一個交錯排好。這樣髒掉一角時，每一塊都只壞一點。
func spread(l layout, data []byte) []byte {
	var blocks, checks [][]byte
	for i := range l.short + l.long {
		n := l.data
		if i >= l.short {
			n++
		}
		blocks, checks, data = append(blocks, data[:n]), append(checks, correction(data[:n], l.check)), data[n:]
	}
	var out []byte
	for _, list := range [][][]byte{blocks, checks} {
		for col := range l.data + 1 + l.check {
			for _, b := range list {
				if col < len(b) {
					out = append(out, b[col])
				}
			}
		}
	}
	return out
}

// times 是在 GF(2^8) 裡相乘，用的多項式是 0x11d。
func times(a, b byte) byte {
	out := 0
	for i := 7; i >= 0; i-- {
		out = out<<1 ^ (out>>7)*0x11d
		out ^= int(b>>i&1) * int(a)
	}
	return byte(out)
}

// correction 算出 Reed-Solomon 的容錯碼。
func correction(data []byte, n int) []byte {
	divisor := make([]byte, n)
	divisor[n-1] = 1
	root := byte(1)
	for range n {
		for j := range divisor {
			divisor[j] = times(divisor[j], root)
			if j+1 < n {
				divisor[j] ^= divisor[j+1]
			}
		}
		root = times(root, 2)
	}
	out := make([]byte, n)
	for _, b := range data {
		factor := b ^ out[0]
		copy(out, out[1:])
		out[n-1] = 0
		for i, d := range divisor {
			out[i] ^= times(d, factor)
		}
	}
	return out
}

// formatBits 是容錯 M 和用了哪一種遮罩。
func formatBits(mask int) int {
	rest := mask
	for range 10 {
		rest = rest<<1 ^ (rest>>9)*0x537
	}
	return (mask<<10 | rest) ^ 0x5412
}

func versionBits(version int) int {
	rest := version
	for range 12 {
		rest = rest<<1 ^ (rest>>11)*0x1f25
	}
	return version<<12 | rest
}

type canvas struct {
	Code
	fixed []bool // 不能放資料的格子
}

func (c *canvas) set(x, y int, dark bool) {
	if x >= 0 && y >= 0 && x < c.size && y < c.size {
		c.dark[y*c.size+x], c.fixed[y*c.size+x] = dark, true
	}
}

func away(a, b int) int { return max(a-b, b-a) }

func draw(version int, words []byte) Code {
	n := 17 + 4*version
	c := &canvas{Code{n, make([]bool, n*n)}, make([]bool, n*n)}
	for i := range n { // 中間那兩條虛線
		c.set(6, i, i%2 == 0)
		c.set(i, 6, i%2 == 0)
	}
	for _, at := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} { // 三個角的方框，外面留一圈白
		for y := at[1] - 4; y <= at[1]+4; y++ {
			for x := at[0] - 4; x <= at[0]+4; x++ {
				ring := max(away(x, at[0]), away(y, at[1]))
				c.set(x, y, ring != 2 && ring != 4)
			}
		}
	}
	centers := layouts[version-1].centers
	for i, a := range centers { // 小方框，跟三個角重疊的不用畫
		for j, b := range centers {
			if last := len(centers) - 1; (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			for y := b - 2; y <= b+2; y++ {
				for x := a - 2; x <= a+2; x++ {
					c.set(x, y, max(away(x, a), away(y, b)) != 1)
				}
			}
		}
	}
	if version >= 7 {
		for i, bits := 0, versionBits(version); i < 18; i++ {
			dark := bits>>i&1 == 1
			c.set(n-11+i%3, i/3, dark)
			c.set(i/3, n-11+i%3, dark)
		}
	}
	c.format(0) // 先佔位置
	c.fill(words)

	best, least := 0, -1
	for mask := range 8 {
		c.mask(mask)
		c.format(mask)
		if bad := c.penalty(); least < 0 || bad < least {
			best, least = mask, bad
		}
		c.mask(mask) // 再做一次就是還原
	}
	c.mask(best)
	c.format(best)
	return c.Code
}

func (c *canvas) format(mask int) {
	bits, n := formatBits(mask), c.size
	at := func(i int) bool { return bits>>i&1 == 1 }
	for i := range 6 {
		c.set(8, i, at(i))
	}
	c.set(8, 7, at(6))
	c.set(8, 8, at(7))
	c.set(7, 8, at(8))
	for i := 9; i < 15; i++ {
		c.set(14-i, 8, at(i))
	}
	for i := range 8 {
		c.set(n-1-i, 8, at(i))
	}
	for i := 8; i < 15; i++ {
		c.set(8, n-15+i, at(i))
	}
	c.set(8, n-8, true)
}

// fill 從右下角開始，兩欄一組上下來回放。
func (c *canvas) fill(words []byte) {
	i := 0
	for right := c.size - 1; right > 0; right -= 2 {
		if right == 6 { // 這一欄是虛線
			right = 5
		}
		for step := range c.size {
			y := step
			if (right+1)&2 == 0 {
				y = c.size - 1 - step
			}
			for _, x := range []int{right, right - 1} {
				if c.fixed[y*c.size+x] || i >= 8*len(words) {
					continue
				}
				c.dark[y*c.size+x] = words[i/8]>>(7-i%8)&1 == 1
				i++
			}
		}
	}
}

// mask 把一部分的格子反過來，才不會有一大片一樣的顏色。
func (c *canvas) mask(kind int) {
	for y := range c.size {
		for x := range c.size {
			var flip bool
			switch kind {
			case 0:
				flip = (x+y)%2 == 0
			case 1:
				flip = y%2 == 0
			case 2:
				flip = x%3 == 0
			case 3:
				flip = (x+y)%3 == 0
			case 4:
				flip = (x/3+y/2)%2 == 0
			case 5:
				flip = x*y%2+x*y%3 == 0
			case 6:
				flip = (x*y%2+x*y%3)%2 == 0
			case 7:
				flip = ((x+y)%2+x*y%3)%2 == 0
			}
			if at := y*c.size + x; flip && !c.fixed[at] {
				c.dark[at] = !c.dark[at]
			}
		}
	}
}

// penalty 是有多難掃，越少越好。四條規則都是規格寫的。
func (c *canvas) penalty() (bad int) {
	n, black := c.size, 0
	line := func(at func(i int) bool) {
		run := 0
		for i := range n {
			if i > 0 && at(i) == at(i-1) {
				run++
			} else {
				run = 1
			}
			if run == 5 {
				bad += 3
			} else if run > 5 {
				bad++
			}
			if i >= 10 { // 長得像角落的方框，旁邊又剛好是白的
				if like := func(want string) bool {
					for j := range want {
						if at(i-10+j) != (want[j] == '1') {
							return false
						}
					}
					return true
				}; like("10111010000") || like("00001011101") {
					bad += 40
				}
			}
		}
	}
	for i := range n {
		line(func(j int) bool { return c.Dark(j, i) })
		line(func(j int) bool { return c.Dark(i, j) })
		for j := range n {
			if c.Dark(i, j) {
				black++
			}
			if i > 0 && j > 0 && c.Dark(i, j) == c.Dark(i-1, j) && c.Dark(i, j) == c.Dark(i, j-1) && c.Dark(i, j) == c.Dark(i-1, j-1) {
				bad += 3
			}
		}
	}
	return bad + 10*(away(20*black, 10*n*n)/(n*n))
}

// Path 是 SVG 的 path，一格是 1。
func (c Code) Path() string {
	var b strings.Builder
	for y := range c.size {
		for x := 0; x < c.size; x++ {
			from := x
			for x < c.size && c.Dark(x, y) {
				x++
			}
			if x > from {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", from, y, x-from, x-from)
			}
		}
	}
	return b.String()
}

// Text 是印在終端機上的，一個字放上下兩格。黑底的終端機也掃得到，所以白的才畫。
func (c Code) Text() string {
	const edge = 2 // 終端機的字比較大，留 2 格就掃得到
	light := func(x, y int) bool { return x < 0 || y < 0 || x >= c.size || y >= c.size || !c.Dark(x, y) }
	var b strings.Builder
	for y := -edge; y < c.size+edge; y += 2 {
		for x := -edge; x < c.size+edge; x++ {
			top, below := light(x, y), y+1 < c.size+edge && light(x, y+1)
			switch {
			case top && below:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case below:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}
