package listener

import (
	"net"
	"net/netip"
	"slices"
	"strings"
)

// Kinds of address, best first.
const (
	Tailnet  = "tailnet"  // Tailscale's own ranges
	Private  = "private"  // a home or office network
	Public   = "public"   // may be reachable from the whole internet
	Loopback = "loopback" // this computer only, for example behind an SSH tunnel
)

// Address is one that this computer has.
type Address struct {
	Address   string `json:"address"`
	Interface string `json:"interface"`
	Kind      string `json:"kind"`
}

var (
	tailnet4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnet6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	order    = []string{Tailnet, Private, Public, Loopback}
)

func kind(a netip.Addr) string {
	switch {
	case a.IsLoopback():
		return Loopback
	case tailnet4.Contains(a), tailnet6.Contains(a):
		return Tailnet
	case a.IsPrivate():
		return Private
	}
	return Public
}

// Addresses lists this computer's addresses, best first. It leaves out
// link-local ones, which don't work without naming the interface.
func Addresses() []Address {
	out := []Address{}
	interfaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		list, _ := i.Addrs()
		for _, a := range list {
			prefix, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			if ip := prefix.Addr().Unmap(); !ip.IsLinkLocalUnicast() && !ip.IsMulticast() {
				out = append(out, Address{Address: ip.String(), Interface: i.Name, Kind: kind(ip)})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Address) int {
		if d := slices.Index(order, a.Kind) - slices.Index(order, b.Kind); d != 0 {
			return d
		}
		return strings.Count(a.Address, ":") - strings.Count(b.Address, ":") // IPv4 first
	})
	return out
}

// best is the address most likely to work from another computer.
func best(list []Address) string {
	for _, a := range list {
		if a.Kind != Loopback {
			return a.Address
		}
	}
	return ""
}
