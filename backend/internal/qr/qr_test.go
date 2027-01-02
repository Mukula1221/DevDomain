package qr

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 規格（ISO/IEC 18004）附錄裡的例子。
func TestErrorCorrectionFromTheStandard(t *testing.T) {
	data, _ := hex.DecodeString("10200c566180ec11ec11ec11ec11ec11")
	if got := hex.EncodeToString(correction(data, 10)); got != "a524d4c1ed36c7872c55" {
		t.Errorf("得到 %s", got)
	}
	if got := formatBits(5); got != 0b100000011001110 {
		t.Errorf("容錯 M、遮罩 5 的格式資訊得到 %015b", got)
	}
	if got := versionBits(7); got != 0b000111110010010100 {
		t.Errorf("版本 7 的版本資訊得到 %018b", got)
	}
}

// read 照規格把圖讀回來，跟產生的程式分開寫。只處理沒有髒掉的圖，每一塊的容錯碼都要對。
func read(t *testing.T, c Code) string {
	t.Helper()
	n := c.Size()
	version := (n - 17) / 4
	mask := 0
	for i, at := range [][2]int{{2, 8}, {3, 8}, {4, 8}} { // 格式資訊的第 12 到 10 個 bit，左上角那一份
		if c.Dark(at[0], at[1]) {
			mask |= 4 >> i
		}
	}
	mask ^= 0b101 // 規格規定要先反過來
	flip := []func(x, y int) bool{
		func(x, y int) bool { return (x+y)%2 == 0 }, func(_, y int) bool { return y%2 == 0 }, func(x, _ int) bool { return x%3 == 0 }, func(x, y int) bool { return (x+y)%3 == 0 },
		func(x, y int) bool { return (x/3+y/2)%2 == 0 }, func(x, y int) bool { return x*y%2+x*y%3 == 0 }, func(x, y int) bool { return (x*y%2+x*y%3)%2 == 0 }, func(x, y int) bool { return ((x+y)%2+x*y%3)%2 == 0 },
	}[mask]
	centers := map[int][]int{1: {}, 2: {6, 18}, 3: {6, 22}, 4: {6, 26}, 5: {6, 30}, 6: {6, 34}, 7: {6, 22, 38}, 8: {6, 24, 42}, 9: {6, 26, 46}, 10: {6, 28, 50}}[version]
	fixed := func(x, y int) bool {
		if x == 6 || y == 6 || (x < 9 && y < 9) || (x >= n-8 && y < 9) || (x < 9 && y >= n-8) {
			return true
		}
		if version >= 7 && ((x >= n-11 && y < 6) || (y >= n-11 && x < 6)) {
			return true
		}
		for _, a := range centers {
			for _, b := range centers {
				corner := (a == 6 && b == 6) || (a == 6 && b == n-7) || (a == n-7 && b == 6)
				if !corner && x >= a-2 && x <= a+2 && y >= b-2 && y <= b+2 {
					return true
				}
			}
		}
		return false
	}
	var words []byte
	bits, now := 0, byte(0)
	up := true
	for right := n - 1; right > 0; right -= 2 {
		if right == 6 {
			right--
		}
		for i := range n {
			y := i
			if up {
				y = n - 1 - i
			}
			for _, x := range []int{right, right - 1} {
				if fixed(x, y) {
					continue
				}
				now <<= 1
				if c.Dark(x, y) != flip(x, y) {
					now |= 1
				}
				if bits++; bits%8 == 0 {
					words, now = append(words, now), 0
				}
			}
		}
		up = !up
	}
	shape := layouts[version-1]
	lengths := []int{}
	for i := range shape.short + shape.long {
		size := shape.data
		if i >= shape.short {
			size++
		}
		lengths = append(lengths, size)
	}
	blocks := make([][]byte, len(lengths))
	next := 0
	for col := range shape.data + 1 {
		for i := range blocks {
			if col < lengths[i] {
				blocks[i] = append(blocks[i], words[next])
				next++
			}
		}
	}
	var data []byte
	checks := make([][]byte, len(blocks))
	for range shape.check {
		for i := range blocks {
			checks[i] = append(checks[i], words[next])
			next++
		}
	}
	for i, b := range blocks {
		if !bytes.Equal(correction(b, shape.check), checks[i]) {
			t.Fatalf("第 %d 塊的容錯碼不對", i)
		}
		data = append(data, b...)
	}
	if data[0]>>4 != 4 {
		t.Fatalf("不是位元組模式：%x", data[0])
	}
	shift := func(at int) byte { return data[at]<<4 | data[at+1]>>4 }
	size, from := int(shift(0)), 1
	if version >= 10 {
		size, from = size<<8|int(shift(1)), 2
	}
	out := make([]byte, size)
	for i := range out {
		out[i] = shift(from + i)
	}
	return string(out)
}

func TestEverySizeReadsBack(t *testing.T) {
	seen := map[int]bool{}
	for size := 1; size <= Most; size++ {
		text := ("http://192.168.1.5:50123/" + strings.Repeat("aZ09-_", 40))[:size]
		c, err := Encode(text)
		if err != nil {
			t.Fatal(err)
		}
		seen[c.Size()] = true
		if got := read(t, c); got != text {
			t.Fatalf("%d 個字讀回來是 %q", size, got)
		}
	}
	if len(seen) != 10 {
		t.Errorf("十種大小都要用到，用了 %d 種", len(seen))
	}
	if _, err := Encode(strings.Repeat("x", Most+1)); err == nil {
		t.Error("放不下的要說")
	}
}

// 用真的掃描程式讀。這台沒有裝的話就跳過。
func TestScanner(t *testing.T) {
	scanner, err := exec.LookPath("zbarimg")
	if err != nil {
		t.Skip("沒有 zbarimg")
	}
	for _, size := range []int{10, 20, 40, 60, 71, 84, 100, 120, 150, 180, Most} {
		text := ("http://192.168.1.5:50123/.devdomain/open/" + strings.Repeat("aZ09-_", 40))[:size]
		c, err := Encode(text)
		if err != nil {
			t.Fatal(err)
		}
		const scale, edge = 6, 4
		wide := (c.Size() + 2*edge) * scale
		img := image.NewGray(image.Rect(0, 0, wide, wide))
		for y := range wide {
			for x := range wide {
				a, b := x/scale-edge, y/scale-edge
				shade := color.Gray{Y: 255}
				if a >= 0 && b >= 0 && a < c.Size() && b < c.Size() && c.Dark(a, b) {
					shade.Y = 0
				}
				img.SetGray(x, y, shade)
			}
		}
		file := filepath.Join(t.TempDir(), "code.png")
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		out, err := exec.Command(scanner, "-q", "--raw", file).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != text {
			t.Errorf("%d 個字（%d 格）掃到 %q %v", size, c.Size(), got, err)
		}
	}
}

func TestDrawings(t *testing.T) {
	c, err := Encode("http://a.test")
	if err != nil {
		t.Fatal(err)
	}
	if p := c.Path(); !strings.HasPrefix(p, "M0 0h7v1h-7z") {
		t.Errorf("左上角是連著 7 格黑的，得到 %.40s", p)
	}
	lines := strings.Split(strings.TrimSuffix(c.Text(), "\n"), "\n")
	if want := (c.Size() + 2*2 + 1) / 2; len(lines) != want {
		t.Errorf("兩格畫成一行，應該有 %d 行，得到 %d", want, len(lines))
	}
	for _, l := range lines {
		if n := len([]rune(l)); n != c.Size()+4 {
			t.Errorf("每行要一樣寬，得到 %d", n)
		}
	}
}
