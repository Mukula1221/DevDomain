package edge

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"

	"devdomain/internal/config"
)

// proxySign 是第二版固定的開頭，不會跟別的協定撞在一起。
var proxySign = []byte("\r\n\r\n\x00\r\nQUIT\n")

// proxyHeader 告訴目標真正的來源。from 是連進來的，to 是它連到的位址。
// 規格在 https://www.haproxy.org/download/3.0/doc/proxy-protocol.txt
func proxyHeader(version string, from, to netip.AddrPort) []byte {
	from, to = netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), netip.AddrPortFrom(to.Addr().Unmap(), to.Port())
	four := from.Addr().Is4() && to.Addr().Is4()
	if version == config.ProxyV1 {
		family := "TCP6"
		if four {
			family = "TCP4"
		}
		return fmt.Appendf(nil, "PROXY %s %s %s %d %d\r\n", family, from.Addr().WithZone(""), to.Addr().WithZone(""), from.Port(), to.Port())
	}
	const proxied, tcp4, tcp6 = 0x21, 0x11, 0x21
	family, a, b := byte(tcp4), from.Addr().AsSlice(), to.Addr().AsSlice()
	if !four {
		six, other := from.Addr().As16(), to.Addr().As16()
		family, a, b = tcp6, six[:], other[:]
	}
	body := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(slices.Concat(a, b), from.Port()), to.Port())
	head := binary.BigEndian.AppendUint16(append(slices.Clone(proxySign), proxied, family), uint16(len(body)))
	return append(head, body...)
}
