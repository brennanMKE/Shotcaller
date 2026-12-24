package protocol

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/coder/websocket"
)

// CloseIncompatible is the WebSocket close code for a runner that must be
// updated: connecting again won't help.
const CloseIncompatible websocket.StatusCode = 4001

// Timing says how a link notices that the other side is gone.
type Timing struct {
	Ping time.Duration // between pings
	Dead time.Duration // without any message
}

// DefaultTiming allows for two lost pings.
var DefaultTiming = Timing{Ping: 15 * time.Second, Dead: 45 * time.Second}

// Link is one open connection. Messages leave in the order of Send.
type Link struct {
	ws     *websocket.Conn
	out    chan []byte
	timing Timing
	ctx    context.Context
	cancel context.CancelCauseFunc
}

// NewLink wraps a connection. Close it, or its goroutine stays.
func NewLink(ws *websocket.Conn, timing Timing) *Link {
	ws.SetReadLimit(MaxMessage)
	l := &Link{ws: ws, out: make(chan []byte, 256), timing: timing}
	l.ctx, l.cancel = context.WithCancelCause(context.Background())
	go l.write()
	return l
}

// Send queues a message. It never blocks: a link that can't keep up is closed.
// An error means that this message is invalid, not that the link is closed.
func (l *Link) Send(m Message) error {
	data, err := Encode(m)
	if err != nil {
		return err
	}
	select {
	case l.out <- data:
	default:
		l.cancel(errors.New("the connection is too slow"))
	}
	return nil
}

func (l *Link) write() {
	defer l.ws.CloseNow()
	ping, _ := Encode(Message{Type: Ping})
	ticker := time.NewTicker(l.timing.Ping)
	defer ticker.Stop()
	for {
		var data []byte
		select {
		case <-l.ctx.Done():
			return
		case data = <-l.out:
		case <-ticker.C:
			data = ping
		}
		ctx, cancel := context.WithTimeout(l.ctx, l.timing.Dead)
		err := l.ws.Write(ctx, websocket.MessageText, data)
		cancel()
		if err != nil {
			l.cancel(err)
			return
		}
	}
}

// Read returns the next message that is not a ping, waiting at most limit for
// it; 0 means as long as pings arrive.
func (l *Link) Read(limit time.Duration) (Message, error) {
	parent := l.ctx
	if limit > 0 {
		var cancel context.CancelFunc
		parent, cancel = context.WithTimeout(parent, limit)
		defer cancel()
	}
	for {
		ctx, cancel := context.WithTimeout(parent, l.timing.Dead)
		kind, data, err := l.ws.Read(ctx)
		cancel()
		if err != nil {
			if cause := context.Cause(l.ctx); cause != nil {
				err = cause
			}
			return Message{}, err
		}
		if kind != websocket.MessageText {
			return Message{}, errors.New("message is not text")
		}
		m, err := Decode(data)
		if err != nil {
			return m, fmt.Errorf("bad message: %w", err)
		}
		if m.Type != Ping {
			return m, nil
		}
	}
}

// Refuse closes the link and tells the other side why.
func (l *Link) Refuse(code websocket.StatusCode, reason string) {
	_ = l.ws.Close(code, Clip(reason, 120)) // a close frame holds 123 bytes
	l.Close()
}

// Close ends the link at once.
func (l *Link) Close() { l.cancel(errors.New("the connection was closed")) }
