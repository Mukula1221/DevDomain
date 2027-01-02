package share

import (
	"fmt"
	"net"
	"net/netip"
	"testing"
)

func TestPickAddress(t *testing.T) {
	at := func(name string, flags net.Flags, addrs ...string) card {
		c := card{name: name, flags: flags}
		for _, a := range addrs {
			c.addrs = append(c.addrs, netip.MustParseAddr(a))
		}
		return c
	}
	const up = net.FlagUp | net.FlagBroadcast
	cards := []card{
		at("lo", net.FlagUp|net.FlagLoopback, "127.0.0.1"), at("vEthernet (WSL)", up, "172.20.0.1"), at("docker0", up, "172.17.0.1"), at("tun0", net.FlagUp|net.FlagPointToPoint, "10.8.0.2"),
		at("乙太網路", up, "10.1.2.3", "fe80::1", "169.254.3.4"), at("Wi-Fi", up, "192.168.1.5"), at("藍牙", net.FlagBroadcast, "192.168.9.9"), at("wan", up, "203.0.113.7"),
	}
	if got := fmt.Sprint(pick(cards, netip.MustParseAddr("192.168.1.5"))); got != "[{192.168.1.5 Wi-Fi} {10.1.2.3 乙太網路}]" {
		t.Errorf("得到 %s", got)
	}
	if got := pick(cards[:4], netip.Addr{}); len(got) != 0 {
		t.Errorf("手機連不到的不能列，得到 %v", got)
	}
}
