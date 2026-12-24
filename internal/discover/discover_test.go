package discover

import (
	"bytes"
	"context"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func name(s string) dnsmessage.Name { return dnsmessage.MustNewName(s) }

type announced struct {
	instance, host string
	port           uint16
	txt            []string
}

func (a announced) records(kind string) []dnsmessage.Resource {
	service := "_" + kind + "._tcp.local."
	full := name(a.instance + "." + service)
	h := func(n dnsmessage.Name) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: n, Class: dnsmessage.ClassINET | 1<<15, TTL: 10}
	}
	return []dnsmessage.Resource{
		{Header: h(name(service)), Body: &dnsmessage.PTRResource{PTR: full}},
		{Header: h(full), Body: &dnsmessage.SRVResource{Target: name(a.host), Port: a.port}},
		{Header: h(full), Body: &dnsmessage.TXTResource{TXT: a.txt}},
		{Header: h(name(a.host)), Body: &dnsmessage.AResource{A: [4]byte{192, 168, 1, 5}}},
	}
}

// network answers each question with what reply returns for it.
func network(t *testing.T, reply func(question dnsmessage.Message, count int) [][]byte) Finder {
	t.Helper()
	s, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	go func() {
		buf := make([]byte, 9000)
		for count := 1; ; count++ {
			n, from, err := s.ReadFrom(buf)
			if err != nil {
				return
			}
			var q dnsmessage.Message
			if err := q.Unpack(buf[:n]); err != nil {
				t.Error(err)
			}
			for _, p := range reply(q, count) {
				s.WriteTo(p, from)
			}
		}
	}()
	return Finder{to: s.LocalAddr().(*net.UDPAddr), wait: 400 * time.Millisecond, resolve: func(context.Context, string) bool { return true }}
}

func pack(t *testing.T, answers []dnsmessage.Resource) []byte {
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true, Authoritative: true}, Answers: answers}
	p, err := m.Pack()
	if err != nil {
		t.Error(err)
	}
	return p
}

var good = []string{"txtvers=1", "scheme=http", "path=/", "api=1", "version=1.2", "auth=bearer", "later=x"}

func with(changes ...string) []string { return append(changes, good...) } // the first of a key counts

func TestFind(t *testing.T) {
	f := network(t, func(q dnsmessage.Message, count int) [][]byte {
		if count == 1 { // lost
			return nil
		}
		if q.Questions[0].Name.String() != "_earshot._tcp.local." || q.Questions[0].Type != dnsmessage.TypePTR {
			t.Errorf("asked %+v", q.Questions)
		}
		out := [][]byte{{1, 2, 3}, pack(t, announced{"Other", "other.local.", 1, good}.records("mouthpiece"))}
		for _, a := range []announced{
			{"Studio Mac", "studio.local.", 8090, good},
			{"Attic", "attic.local.", 443, with("scheme=https", "host=attic.example.ts.net", "path=/earshot", "auth=none")},
		} {
			out = append(out, pack(t, a.records("earshot")))
		}
		return out
	})
	got, err := f.Find(t.Context(), "earshot")
	want := []Server{{"Attic", "https://attic.example.ts.net/earshot", false, "1.2", false}, {"Studio Mac", "http://studio.local:8090", true, "1.2", false}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	_, raw, err := f.Look(t.Context(), "earshot")
	if err != nil || len(raw) != 2 || raw[1].Service != "_earshot._tcp" || raw[1].Host != "studio.local" || raw[1].Port != 8090 || strings.Join(raw[1].Text, " ") != "api=1 auth=bearer later=x path=/ scheme=http txtvers=1 version=1.2" {
		t.Errorf("raw: got %+v, %v", raw, err)
	}
	f.resolve = func(context.Context, string) bool { return false }
	got, err = f.Find(t.Context(), "earshot")
	if err != nil || len(got) != 2 || got[1].URL != "http://192.168.1.5:8090" || got[0].URL != want[0].URL {
		t.Errorf("without names in .local: got %+v, %v", got, err)
	}
}

// Some servers give only their name at first.
func TestAsksForTheRest(t *testing.T) {
	all := announced{"Mac", "mac.local.", 8091, good}.records("mouthpiece")
	f := network(t, func(q dnsmessage.Message, _ int) [][]byte {
		if len(q.Questions) == 1 {
			return [][]byte{pack(t, all[:1])}
		}
		return [][]byte{pack(t, all[1:])}
	})
	if got, err := f.Find(t.Context(), "mouthpiece"); err != nil || len(got) != 1 || got[0].URL != "http://mac.local:8091" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestNothingFound(t *testing.T) {
	f := network(t, func(dnsmessage.Message, int) [][]byte { return nil })
	if got, err := f.Find(t.Context(), "earshot"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.Find(ctx, "earshot"); err == nil {
		t.Error("want an error")
	}
}

// Anyone can announce anything.
func TestRefuses(t *testing.T) {
	for what, a := range map[string]announced{
		"another format":  {"x", "x.local.", 1, with("txtvers=2")},
		"another api":     {"x", "x.local.", 1, with("api=2")},
		"another scheme":  {"x", "x.local.", 1, with("scheme=file")},
		"no port":         {"x", "x.local.", 0, good},
		"a password":      {"x", "x.local.", 1, with("host=me:pw@x.test")},
		"a port in host":  {"x", "x.local.", 1, with("host=x.test:99")},
		"a query":         {"x", "x.local.", 1, with("path=/a?b")},
		"a relative path": {"x", "x.local.", 1, with("path=a")},
		"a path up":       {"x", "x.local.", 1, with("path=/a/../b")},
		"another host":    {"x", "x.local.", 1, with("path=//evil.test")},
	} {
		k := newKnown("_earshot._tcp.local.")
		k.add(pack(t, a.records("earshot")))
		if got := k.servers(func(string) bool { return true }); len(k.instances) != 1 || len(got) != 0 {
			t.Errorf("%s: got %+v", what, got)
		}
	}
	if got := label("a\x00b\u202ec" + strings.Repeat("d", 100)); got != "abc"+strings.Repeat("d", 60) {
		t.Errorf("got %q", got)
	}
}

// dotted packs an answer whose name has a dot, which dnsmessage can't do itself.
func dotted(t *testing.T, ttl uint32) []byte {
	list := announced{"Mac 2#0", "mac.local.", 8090, good}.records("earshot")
	for i := range list {
		list[i].Header.TTL = ttl
	}
	return bytes.ReplaceAll(pack(t, list), []byte("Mac 2#0"), []byte("Mac 2.0"))
}

func TestNameWithDot(t *testing.T) {
	k := newKnown("_earshot._tcp.local.")
	yes := func(string) bool { return true }
	k.add(dotted(t, 10))
	k.add(dotted(t, 10)) // from another interface
	if got := k.servers(yes); len(got) != 1 || got[0].Name != "Mac 2.0" || got[0].URL != "http://mac.local:8090" {
		t.Errorf("got %+v", got)
	}
	k.places = map[string]place{} // it asks again with the right name
	if q := k.questions(); !bytes.Contains(q, []byte("\x07Mac 2.0\x08_earshot\x04_tcp\x05local\x00\x00\x21")) {
		t.Errorf("asked %q", q)
	}
	k = newKnown("_earshot._tcp.local.")
	k.add(dotted(t, 10))
	k.add(dotted(t, 0))
	if got := k.servers(yes); len(got) != 0 {
		t.Errorf("after a goodbye: got %+v", got)
	}
}

func TestSameName(t *testing.T) {
	k := newKnown("_earshot._tcp.local.")
	k.add(pack(t, announced{"Mac", "mac.local.", 8090, good}.records("earshot")))
	k.add(pack(t, announced{"Mac (2)", "mac-2.local.", 8090, good}.records("earshot")))
	if got := k.servers(func(string) bool { return true }); len(got) != 2 || got[1].Name != "Mac (2)" {
		t.Errorf("got %+v", got)
	}
}

func TestFeatures(t *testing.T) {
	for features, unable := range map[string]bool{"features=3": false, "features=1": false, "features=2": true, "features=0": true, "features=x": false, "other=1": false, "features=-1": false} {
		k := newKnown("_earshot._tcp.local.")
		k.add(pack(t, announced{"Mac", "mac.local.", 8090, with(features, "commit=0123456789ab-dirty")}.records("earshot")))
		got := k.servers(func(string) bool { return true })
		if len(got) != 1 || got[0].Unable != unable || got[0].Version != "1.2 (0123456789ab-dirty)" {
			t.Errorf("%s: got %+v", features, got)
		}
	}
}

func TestTestMouthpiece(t *testing.T) { // without its speech engine
	k := newKnown("_mouthpiece._tcp.local.")
	k.add(pack(t, announced{"Mac", "mac.local.", 8091, with("features=6")}.records("mouthpiece")))
	if got := k.servers(func(string) bool { return true }); len(got) != 1 || !got[0].Unable {
		t.Errorf("got %+v", got)
	}
}

func FuzzAdd(f *testing.F) {
	t := &testing.T{}
	f.Add(dotted(t, 10))
	f.Add([]byte{0, 0, 0x80, 0, 0, 1, 0, 1, 0, 0, 0, 0, 0xc0, 12, 0, 0})
	f.Fuzz(func(t *testing.T, p []byte) {
		k := newKnown("_earshot._tcp.local.")
		k.add(p)
		k.servers(func(string) bool { return false })
		k.questions()
	})
}
