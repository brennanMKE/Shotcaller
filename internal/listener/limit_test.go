package listener

import (
	"net"
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &limited{Listener: socket, open: map[string]int{}}
	defer l.Close()
	accepted := make(chan net.Conn, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	dial := func() net.Conn {
		c, err := net.Dial("tcp", socket.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	var first net.Conn
	for range maxFrom {
		dial()
		first = <-accepted
	}
	over := dial()
	_ = over.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, err = over.Read(make([]byte, 1))
	if e, ok := err.(net.Error); err == nil || ok && e.Timeout() {
		t.Errorf("one too many stays open: %v", err)
	}
	first.Close()
	first.Close() // counts once
	dial()
	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Error("no room after one closed")
	}
	if l.total != maxFrom || l.open["127.0.0.1"] != maxFrom {
		t.Errorf("counted %d, %v", l.total, l.open)
	}
}
