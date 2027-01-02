package host

import (
	"errors"
	"net"
	"slices"
	"strconv"
	"syscall"
	"time"

	"devdomain/internal/host/control"
	"devdomain/lang"
)

// releaseWait 是 port 被佔用時，最多再試多久。在 macOS 上量到最久 0.25 秒就會放開。
const releaseWait = time.Second

// waitListen 遇到 port 被佔用就再試一下。
// 在 macOS 和 Linux 上開別的程式時，系統會先複製一份自己，連開著的 port 也在裡面，等新的程式換上去才會放掉。
// DevDomain 在 macOS 上一直在開 ps 和 lsof，關掉馬上再打開時，常常剛好碰到。
func waitListen(at string) (net.Listener, error) {
	for end := time.Now().Add(releaseWait); ; time.Sleep(5 * time.Millisecond) {
		l, err := net.Listen("tcp", at)
		if !errors.Is(err, syscall.EADDRINUSE) || time.Now().After(end) {
			return l, err
		}
	}
}

// listen 開好 port。第一個位址是這台電腦自己用的，一定要成功。
// 後面的給 container 連回來用，不在這台電腦上的拿掉，例如 WSL 搭配 Docker Desktop。
func listen(o *control.Options) (out []net.Listener, err error) {
	defer func() {
		if err != nil {
			for _, l := range out {
				l.Close()
			}
		}
	}()
	first := o.Listen[0]
	o.Listen = slices.DeleteFunc(slices.Clone(o.Listen), func(host string) bool { return host != first && !onThis(net.ParseIP(host)) })
	open := func(host string) (net.Listener, error) {
		l, err := waitListen(net.JoinHostPort(host, strconv.Itoa(o.Port)))
		if err != nil {
			return nil, lang.T("無法使用 port {port}，可能已有另一個執行個體：{why}", o.Port, err)
		}
		return l, nil
	}
	for _, host := range o.Listen {
		l, err := open(host)
		if err != nil {
			return out, err
		}
		out = append(out, l)
	}
	if ip := outward(); o.Outward && ip != nil {
		l, err := open(ip.String())
		if err != nil {
			return out, err
		}
		out = append(out, onlySelf{l, onThis})
	}
	return out, nil
}

// onThis 是不是這台電腦的位址。
func onThis(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, _ := net.InterfaceAddrs()
	return slices.ContainsFunc(addrs, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(ip)
	})
}

// outward 是這台電腦對外的位址，沒有網路是 nil。UDP 只是選好要從哪裡出去，不會真的送東西。
func outward() net.IP {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return nil
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP
}

// onlySelf 只接受這台電腦自己連進來的，別台電腦的馬上斷線。
type onlySelf struct {
	net.Listener
	mine func(net.IP) bool
}

func (l onlySelf) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if at, ok := c.RemoteAddr().(*net.TCPAddr); ok && l.mine(at.IP) {
			return c, nil
		}
		c.Close()
	}
}
