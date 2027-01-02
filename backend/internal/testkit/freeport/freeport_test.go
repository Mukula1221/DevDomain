package freeport

import "testing"

// Windows 的程式編號都是 4 的倍數，只照編號分的話，同時跑的測試很容易分到同一段。
func TestTake(t *testing.T) {
	a, x := take(4)
	b, y := take(4)
	if a == nil || b == nil || x == y {
		t.Fatalf("同時在用的要分到不同段，得到 %d 和 %d", x, y)
	}
	b.Close()
	defer a.Close()
	c, z := take(4)
	if c == nil || z != y {
		t.Fatalf("放掉的那一段要能再用，得到 %d", z)
	}
	c.Close()
}

func TestPick(t *testing.T) {
	seen := map[int]bool{}
	for range 100 {
		port := Pick(t)
		if from := segment(); port <= from || port >= from+block || seen[port] {
			t.Fatalf("要在 %d 後面這一段，而且不能重複，得到 %d", from, port)
		}
		seen[port] = true
	}
}
