package host

import (
	"slices"
	"sync/atomic"
	"time"

	"devdomain/internal/host/wsl"
)

// podmanRest 是讀不到 log 之後多久不要問 podman。它的服務閒置 5 秒會關掉，多留 1 秒。
var podmanRest = 6 * time.Second

// pause 是先不要定時問，讓 podman 的服務關掉，原因在 containers.ErrUnreadable。
// 使用者按的啟動和停止不受影響。
type pause struct{ until atomic.Int64 }

func (p *pause) begin() { p.until.Store(time.Now().Add(podmanRest).UnixNano()) }

// left 是還要停多久，沒有在停是 0。
func (p *pause) left() time.Duration {
	return max(0, time.Until(time.Unix(0, p.until.Load())))
}

// on 是這個指令現在要不要停。docker 指令可能也是連到 podman，所以一起停。WSL 裡的是另外一套，不用。
func (p *pause) on(program string) bool {
	_, distro := wsl.Split(program)
	return distro == "" && p.left() > 0
}

// awake 是這幾個裡現在可以問的。
func (p *pause) awake(programs []string) []string {
	return slices.DeleteFunc(slices.Clone(programs), p.on)
}
