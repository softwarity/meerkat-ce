package limits

import "net/netip"

// AddressKey is what a bound per address counts a client address by: an IPv4
// address as it is, an IPv6 one by its /64.
//
// A /64 is what one subscriber, one host or one virtual machine is given: the
// smallest prefix a provider hands out, and the one a single machine draws
// fresh addresses from at will (privacy extensions, or simply asking for
// more). Counted per address, one client holding a /64 has eighteen
// quintillion allowances; counted per /64 it has one, like an IPv4 client.
//
// An IPv4 address written in IPv6 (::ffff:192.0.2.1) is the IPv4 client it
// names. Anything that does not parse is kept as it is: a key still, just not
// one that can be widened.
func AddressKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}
