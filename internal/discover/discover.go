// Package discover finds Earshot and Mouthpiece servers that announce
// themselves on the local network with mDNS (RFC 6762 and 6763).
//
// Anyone on the network can announce anything, so what it finds is only for a
// person to choose from.
package discover

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// Server is one that was found.
type Server struct {
	Name  string `json:"name"` // of its computer
	URL   string `json:"url"`
	Token bool   `json:"token"` // it needs one
}

const (
	most    = 50 // servers, and records of a kind
	answers = 2 * time.Second
)

// Finder looks for servers. Its zero value looks on every network of this
// computer.
type Finder struct {
	to      *net.UDPAddr // a test's stand-in for the network
	wait    time.Duration
	resolve func(ctx context.Context, host string) bool // whether this computer knows the name
}

// Find looks for "earshot" or "mouthpiece" for two seconds.
func (f Finder) Find(ctx context.Context, kind string) ([]Server, error) {
	service, err := dnsmessage.NewName("_" + kind + "._tcp.local.")
	if err != nil {
		return nil, err
	}
	if f.wait == 0 {
		f.wait = answers
	}
	if f.resolve == nil {
		f.resolve = func(ctx context.Context, host string) bool {
			ctx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			found, err := net.DefaultResolver.LookupHost(ctx, host)
			return err == nil && len(found) > 0
		}
	}
	sockets, err := f.open()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, f.wait)
	defer cancel()
	packets := make(chan []byte)
	for _, s := range sockets {
		defer s.Close()
		go func() {
			for {
				buf := make([]byte, 9000) // the largest that mDNS allows
				n, _, err := s.ReadFrom(buf)
				if err != nil {
					return
				}
				select {
				case packets <- buf[:n]:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	k := newKnown(service)
	again := time.NewTicker(f.wait / 4) // packets get lost
	defer again.Stop()
	var sent error
	ask := func() {
		message, err := k.questions()
		if err != nil {
			sent = err
			return
		}
		ok := false
		for _, s := range sockets {
			_, err := s.WriteTo(message, f.to)
			ok = ok || err == nil
			sent = cmp.Or(sent, err)
		}
		if ok {
			sent = nil
		}
	}
	if f.to == nil {
		f.to = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	}
	ask()
	for {
		select {
		case p := <-packets:
			k.add(p)
			continue
		case <-again.C:
			ask()
			continue
		case <-ctx.Done():
		}
		break
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, ctx.Err()
	}
	found := k.servers(func(host string) bool { return f.resolve(context.WithoutCancel(ctx), host) })
	if len(found) == 0 && sent != nil {
		return nil, errors.New("this computer can't search the local network: " + sent.Error())
	}
	return found, nil
}

// open returns a socket for each network. They don't use the port 5353, so
// servers answer to them alone and the computer's own mDNS service is not
// disturbed.
func (f Finder) open() ([]net.PacketConn, error) {
	if f.to != nil {
		s, err := net.ListenPacket("udp4", "127.0.0.1:0")
		return []net.PacketConn{s}, err
	}
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var sockets []net.PacketConn
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addresses, _ := i.Addrs()
		at := slices.IndexFunc(addresses, func(a net.Addr) bool { n, ok := a.(*net.IPNet); return ok && n.IP.To4() != nil })
		if at < 0 {
			continue
		}
		s, err := net.ListenPacket("udp4", net.JoinHostPort(addresses[at].(*net.IPNet).IP.String(), "0"))
		if err != nil {
			continue
		}
		p := ipv4.NewPacketConn(s)
		if p.SetMulticastInterface(&i) != nil {
			s.Close()
			continue
		}
		_ = p.SetMulticastTTL(255)
		_ = p.SetMulticastLoopback(true) // a server on this computer counts too
		sockets = append(sockets, s)
	}
	if len(sockets) == 0 {
		return nil, errors.New("this computer is not on a local network")
	}
	return sockets, nil
}

type place struct {
	host string // with a dot at its end
	port uint16
}

// known is what the answers said so far. Names are in lower case.
type known struct {
	service   dnsmessage.Name
	instances map[string]string // as they were written
	places    map[string]place
	texts     map[string]map[string]string
	addresses map[string]netip.Addr
}

func newKnown(service dnsmessage.Name) *known {
	return &known{service, map[string]string{}, map[string]place{}, map[string]map[string]string{}, map[string]netip.Addr{}}
}

// questions asks for the service, and for what is missing about its instances.
func (k *known) questions() ([]byte, error) {
	const unicast = dnsmessage.ClassINET | 1<<15 // please answer only to me
	m := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: k.service, Type: dnsmessage.TypePTR, Class: unicast}}}
	for id, name := range k.instances {
		n, err := dnsmessage.NewName(name)
		if err != nil || len(m.Questions) > 10 {
			continue
		}
		if _, ok := k.places[id]; !ok {
			m.Questions = append(m.Questions, dnsmessage.Question{Name: n, Type: dnsmessage.TypeSRV, Class: unicast})
		}
		if _, ok := k.texts[id]; !ok {
			m.Questions = append(m.Questions, dnsmessage.Question{Name: n, Type: dnsmessage.TypeTXT, Class: unicast})
		}
	}
	return m.Pack()
}

// add takes what it understands from an answer, and ignores the rest.
func (k *known) add(packet []byte) {
	var p dnsmessage.Parser
	h, err := p.Start(packet)
	if err != nil || !h.Response || p.SkipAllQuestions() != nil {
		return
	}
	for _, section := range []struct {
		next func() (dnsmessage.Resource, error)
	}{{p.Answer}, {p.Authority}, {p.Additional}} {
		for {
			r, err := section.next()
			if errors.Is(err, dnsmessage.ErrSectionDone) {
				break
			}
			if err != nil {
				return
			}
			k.record(r)
		}
	}
}

func (k *known) record(r dnsmessage.Resource) {
	if r.Header.TTL == 0 { // it says goodbye
		return
	}
	id := strings.ToLower(r.Header.Name.String())
	ours := strings.HasSuffix(id, "."+strings.ToLower(k.service.String()))
	switch b := r.Body.(type) {
	case *dnsmessage.PTRResource:
		name := b.PTR.String()
		if strings.EqualFold(id, k.service.String()) && strings.HasSuffix(strings.ToLower(name), "."+id) {
			put(k.instances, strings.ToLower(name), name)
		}
	case *dnsmessage.SRVResource:
		if ours {
			put(k.places, id, place{b.Target.String(), b.Port})
		}
	case *dnsmessage.TXTResource:
		if ours {
			put(k.texts, id, pairs(b.TXT))
		}
	case *dnsmessage.AResource:
		put(k.addresses, id, netip.AddrFrom4(b.A))
	}
}

func put[V any](m map[string]V, key string, value V) {
	if _, ok := m[key]; ok || len(m) < most {
		m[key] = value
	}
}

// pairs reads a TXT record. Of a key that comes twice, the first counts.
func pairs(texts []string) map[string]string {
	out := map[string]string{}
	for _, t := range texts {
		key, value, _ := strings.Cut(t, "=")
		key = strings.ToLower(key)
		if _, ok := out[key]; !ok {
			out[key] = value
		}
	}
	return out
}

// servers returns the ones that this version of Shotcaller can use, by name.
// resolves says whether this computer can find a host's address by itself.
func (k *known) servers(resolves func(host string) bool) []Server {
	out := []Server{}
	for id, name := range k.instances {
		at, placed := k.places[id]
		text := k.texts[id]
		if !placed || text["txtvers"] != "1" || text["api"] != "1" {
			continue
		}
		host := strings.TrimSuffix(cmp.Or(text["host"], at.host), ".")
		if !hostname(host) {
			continue
		}
		// Not every Linux computer finds names in .local.
		if a, ok := k.addresses[strings.ToLower(at.host)]; ok && text["host"] == "" && !resolves(host) {
			host = a.String()
		}
		address, ok := join(text["scheme"], host, at.port, text["path"])
		if !ok {
			continue
		}
		s := Server{Name: label(name[:len(name)-len(k.service.String())-1]), URL: address, Token: text["auth"] != "none"}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Server) int { return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.URL, b.URL)) })
	return out
}

// hostname allows a DNS name or an IPv4 address, and nothing that would mean
// something else in a URL.
func hostname(host string) bool {
	return host != "" && len(host) < 254 && !strings.ContainsFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	})
}

func join(scheme, host string, port uint16, path string) (string, bool) {
	usual := map[string]uint16{"http": 80, "https": 443}[scheme]
	if usual == 0 || port == 0 || len(path) > 200 {
		return "", false
	}
	if strings.ContainsFunc(path, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`?#\%`, r) }) ||
		path != "" && path[0] != '/' || strings.Contains(path, "//") || slices.Contains(strings.Split(path, "/"), "..") {
		return "", false
	}
	if port != usual {
		host += ":" + strconv.Itoa(int(port))
	}
	u := url.URL{Scheme: scheme, Host: host, Path: strings.TrimSuffix(path, "/")}
	return u.String(), true
}

// label makes an instance's name fit to show.
func label(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ReplaceAll(name, `\`, ""))
	if r := []rune(name); len(r) > 63 {
		name = string(r[:63])
	}
	return cmp.Or(strings.TrimSpace(name), "A server without a name")
}
