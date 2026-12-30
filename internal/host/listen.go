package host

import (
	"net"
	"slices"
	"strconv"

	"devdomain/internal/host/control"
	"devdomain/lang"
)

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
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(o.Port)))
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
