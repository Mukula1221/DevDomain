package share

import (
	"net"
	"net/netip"
	"slices"
	"strings"

	"devdomain/internal/host/view"
)

// card 是一張網路卡。
type card struct {
	name  string
	flags net.Flags
	addrs []netip.Addr
}

// Addresses 是手機可能連得到的位址，平常上網用的排最前面。
func Addresses() []view.Address {
	cards, err := net.Interfaces()
	if err != nil {
		return []view.Address{}
	}
	var list []card
	for _, x := range cards {
		c := card{name: x.Name, flags: x.Flags}
		addrs, _ := x.Addrs() // 剛好拔掉的查不到，跳過就好
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				c.addrs = append(c.addrs, p.Addr().Unmap())
			}
		}
		list = append(list, c)
	}
	return pick(list, outward())
}

// outward 是平常上網用的位址。UDP 不會真的送東西出去，只是問系統會走哪一張網路卡。
func outward() netip.Addr {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr()
}

// 虛擬機器和 container 用的網路卡，手機連不到。
var virtual = []string{"vethernet", "docker", "podman", "br-", "veth", "virbr", "vmnet", "vmware", "virtualbox", "vboxnet", "bridge", "utun", "tun", "tap", "wsl"}

// pick 只留家裡和公司用的那幾段位址。真的在網際網路上的不列，不能開給全世界看。
func pick(cards []card, first netip.Addr) []view.Address {
	out := []view.Address{}
	for _, c := range cards {
		if c.flags&net.FlagUp == 0 || c.flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		name := strings.ToLower(c.name)
		if slices.ContainsFunc(virtual, func(v string) bool { return strings.HasPrefix(name, v) }) {
			continue
		}
		for _, a := range c.addrs {
			if a.Is4() && a.IsPrivate() {
				out = append(out, view.Address{IP: a.String(), Name: c.name})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b view.Address) int { return rank(b, first) - rank(a, first) })
	return out
}

func rank(a view.Address, first netip.Addr) int {
	if a.IP == first.String() {
		return 1
	}
	return 0
}
