package discover

import (
	"encoding/binary"
	"errors"
	"strings"
)

// A small reader and writer for the DNS messages of mDNS. The one in
// golang.org/x/net refuses labels with a dot, and people do name a computer
// "Mac 2.0".
//
// Names are strings like `Mac 2\.0._earshot._tcp.local.`: inside a label, a dot
// and a backslash have a backslash before them.

const (
	typeA   = 1
	typePTR = 12
	typeTXT = 16
	typeSRV = 33
)

var errPacket = errors.New("not a whole DNS message")

type question struct {
	name string
	kind uint16
}

// query asks questions, and asks for answers to this computer alone.
func query(questions []question) []byte {
	out := make([]byte, 12)
	binary.BigEndian.PutUint16(out[4:], uint16(len(questions)))
	for _, q := range questions {
		for _, l := range labels(q.name) {
			out = append(append(out, byte(len(l))), l...)
		}
		out = append(out, 0)
		out = binary.BigEndian.AppendUint16(out, q.kind)
		out = binary.BigEndian.AppendUint16(out, 1|1<<15)
	}
	return out
}

// labels splits a name and takes the backslashes out.
func labels(name string) []string {
	var out []string
	var l strings.Builder
	for i := 0; i < len(name); i++ {
		switch {
		case name[i] == '\\' && i+1 < len(name):
			i++
			l.WriteByte(name[i])
		case name[i] == '.':
			out = append(out, l.String())
			l.Reset()
		default:
			l.WriteByte(name[i])
		}
	}
	return out
}

var escape = strings.NewReplacer(`\`, `\\`, `.`, `\.`)

type record struct {
	name string
	kind uint16
	ttl  uint32
	at   int // where its data is in the packet
	data []byte
}

// readName returns the name at a place, and where it ends.
func readName(p []byte, at int) (name string, end int, err error) {
	var out strings.Builder
	for jumps := 0; ; {
		if at >= len(p) {
			return "", 0, errPacket
		}
		n := int(p[at])
		switch {
		case n == 0:
			if jumps == 0 {
				end = at + 1
			}
			return out.String(), end, nil
		case n >= 0xc0: // the rest is somewhere else
			if at+1 >= len(p) || jumps == 20 {
				return "", 0, errPacket
			}
			if jumps == 0 {
				end = at + 2
			}
			jumps++
			at = (n&0x3f)<<8 | int(p[at+1])
		case n > 63 || at+1+n > len(p) || out.Len() > 1000:
			return "", 0, errPacket
		default:
			out.WriteString(escape.Replace(string(p[at+1 : at+1+n])))
			out.WriteByte('.')
			at += 1 + n
		}
	}
}

// records reads an answer. With an error, it returns those before the mistake.
func records(p []byte) ([]record, error) {
	if len(p) < 12 || p[2]&0x80 == 0 { // or it is a question
		return nil, errPacket
	}
	count := func(i int) int { return int(binary.BigEndian.Uint16(p[i:])) }
	at := 12
	for range count(4) {
		_, end, err := readName(p, at)
		if err != nil {
			return nil, err
		}
		at = end + 4
	}
	var out []record
	for range count(6) + count(8) + count(10) {
		name, end, err := readName(p, at)
		if err != nil || end+10 > len(p) {
			return out, errPacket
		}
		size := int(binary.BigEndian.Uint16(p[end+8:]))
		at = end + 10 + size
		if at > len(p) {
			return out, errPacket
		}
		out = append(out, record{name, binary.BigEndian.Uint16(p[end:]), binary.BigEndian.Uint32(p[end+4:]), end + 10, p[end+10 : at]})
	}
	return out, nil
}

// texts reads the strings of a TXT record.
func texts(data []byte) []string {
	var out []string
	for len(data) > 0 {
		n := int(data[0])
		if 1+n > len(data) {
			break
		}
		out = append(out, string(data[1:1+n]))
		data = data[1+n:]
	}
	return out
}
