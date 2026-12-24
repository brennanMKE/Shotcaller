// Package discover finds Earshot and Mouthpiece servers that announce
// themselves on the local network with mDNS (RFC 6762 and 6763).
//
// Anyone on the network can announce anything, so what it finds is only for a
// person to choose from.
package discover

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/ipv4"
)

// Server is one that was found.
type Server struct {
	Name  string `json:"name"` // of its computer
	URL   string `json:"url"`
	Token bool   `json:"token"` // it needs one
	// Version is for people to read, with the commit if there is one.
	Version string `json:"version"`
	// Unable means that it says it can't do its work now. Earshot without its
	// speech model is one example.
	Unable bool `json:"unable"`
}

// Record is what a server announced, for a person who looks for a mistake. It
// is also there for a server that Find leaves out.
type Record struct {
	Service string   `json:"service"`
	Name    string   `json:"name"`
	Host    string   `json:"host"`
	Port    uint16   `json:"port"`
	Text    []string `json:"text"`
}

// needed has the feature that Shotcaller can't do without, by service. The
// numbers are in each server's CONTRACT.md.
var needed = map[string]uint64{"_earshot._tcp.local.": 1, "_mouthpiece._tcp.local.": 1}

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
	found, _, err := f.Look(ctx, kind)
	return found, err
}

// Look is Find, and also returns what every server announced.
func (f Finder) Look(ctx context.Context, kind string) ([]Server, []Record, error) {
	service := "_" + kind + "._tcp.local."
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
		return nil, nil, err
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
		message := k.questions()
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
		return nil, nil, ctx.Err()
	}
	found := k.servers(func(host string) bool { return f.resolve(context.WithoutCancel(ctx), host) })
	if len(found) == 0 && sent != nil {
		return nil, nil, errors.New("this computer can't search the local network: " + sent.Error())
	}
	return found, k.raw(), nil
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
	service   string
	instances map[string]string // as they were written
	places    map[string]place
	texts     map[string]map[string]string
	addresses map[string]netip.Addr
}

func newKnown(service string) *known {
	return &known{service, map[string]string{}, map[string]place{}, map[string]map[string]string{}, map[string]netip.Addr{}}
}

// questions asks for the service, and for what is missing about its instances.
func (k *known) questions() []byte {
	list := []question{{k.service, typePTR}}
	for id, name := range k.instances {
		if len(list) > 10 {
			break
		}
		if _, ok := k.places[id]; !ok {
			list = append(list, question{name, typeSRV})
		}
		if _, ok := k.texts[id]; !ok {
			list = append(list, question{name, typeTXT})
		}
	}
	return query(list)
}

// add takes what it understands from an answer, and ignores the rest.
func (k *known) add(packet []byte) {
	list, _ := records(packet)
	for _, r := range list {
		id := strings.ToLower(r.name)
		ours := strings.HasSuffix(id, "."+k.service)
		switch {
		case r.kind == typePTR && id == k.service:
			name, _, err := readName(packet, r.at)
			instance := strings.ToLower(name)
			if err != nil || !strings.HasSuffix(instance, "."+k.service) {
				continue
			}
			if r.ttl == 0 { // it says goodbye
				delete(k.instances, instance)
				continue
			}
			put(k.instances, instance, name)
		case r.ttl == 0:
		case r.kind == typeSRV && ours && len(r.data) > 6:
			if host, _, err := readName(packet, r.at+6); err == nil {
				put(k.places, id, place{host, binary.BigEndian.Uint16(r.data[4:])})
			}
		case r.kind == typeTXT && ours:
			put(k.texts, id, pairs(texts(r.data)))
		case r.kind == typeA && len(r.data) == 4:
			put(k.addresses, id, netip.AddrFrom4([4]byte(r.data)))
		}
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
		s := Server{Name: cmp.Or(label(labels(name)[0]), "A server without a name"), URL: address, Token: text["auth"] != "none", Version: label(text["version"])}
		if commit := label(text["commit"]); commit != "" {
			s.Version = strings.TrimSpace(s.Version + " (" + commit + ")")
		}
		if features, err := strconv.ParseUint(text["features"], 10, 64); err == nil { // otherwise nobody knows
			s.Unable = features&needed[k.service] != needed[k.service]
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Server) int { return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.URL, b.URL)) })
	return out
}

// raw returns everything that is known, by name.
func (k *known) raw() []Record {
	out := []Record{}
	for id, name := range k.instances {
		r := Record{Service: strings.TrimSuffix(k.service, ".local."), Name: label(labels(name)[0]), Host: label(strings.TrimSuffix(k.places[id].host, ".")), Port: k.places[id].port, Text: []string{}}
		for key, value := range k.texts[id] {
			if len(r.Text) < most {
				r.Text = append(r.Text, label(key)+"="+label(value))
			}
		}
		slices.Sort(r.Text)
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Record) int { return strings.Compare(a.Name, b.Name) })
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

// label makes a text from the network fit to show.
func label(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 63 {
		name = string(r[:63])
	}
	return strings.TrimSpace(name)
}
