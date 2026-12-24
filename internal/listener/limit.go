package listener

import (
	"net"
	"sync"
)

// A stranger can open connections before anyone checks a key. These limits keep
// them from using up the app's files and memory.
const (
	maxOpen = 256
	maxFrom = 32 // from one address; many runners can share one, through a tunnel
)

// limited closes connections over the limits at once.
type limited struct {
	net.Listener
	mu    sync.Mutex
	total int
	open  map[string]int // by address
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		from, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		l.mu.Lock()
		full := l.total >= maxOpen || l.open[from] >= maxFrom
		if !full {
			l.total++
			l.open[from]++
		}
		l.mu.Unlock()
		if !full {
			return &counted{Conn: c, done: func() { l.closed(from) }}, nil
		}
		c.Close()
	}
}

func (l *limited) closed(from string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.open[from]--; l.open[from] == 0 {
		delete(l.open, from)
	}
}

type counted struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *counted) Close() error {
	c.once.Do(c.done)
	return c.Conn.Close()
}
