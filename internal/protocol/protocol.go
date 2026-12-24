// Package protocol is what the app and a runner say to each other: JSON
// messages over a WebSocket. docs/protocol.md describes it.
package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Version changes when an older app or runner could misread a message.
const Version = 1

// Path is where the app accepts runners.
const Path = "/v1/runner"

// Limits. The text limits are in bytes. The longest message still fits
// MaxMessage when JSON escapes every byte.
const (
	MaxMessage = 1 << 20
	MaxText    = 32 << 10
	MaxFull    = 128 << 10
	MaxSpoken  = 2000
	MaxStep    = 500
	MaxError   = 2000
	MaxName    = 100
	MaxList    = 100
	MaxHost    = 253
)

// Type says what a message is.
type Type string

const (
	Hello     Type = "hello"
	Run       Type = "run"
	Accepted  Type = "accepted"
	Step      Type = "step"
	Finish    Type = "finish"
	FinishAck Type = "finish_ack"
	Interrupt Type = "interrupt"
	Approval  Type = "approval" // may the agent reach a host?
	Decision  Type = "decision"
	Ping      Type = "ping"
)

// ApprovalWait is how long a runner waits for a decision before it refuses.
const ApprovalWait = 2 * time.Minute

// How a runner took a run.
const (
	Started = "started"
	Queued  = "queued"  // waits for the run before it
	Steered = "steered" // joined the run before it, which has the answer
)

// How a run ended.
const (
	Completed   = "completed"
	Interrupted = "interrupted"
	Failed      = "failed"
)

// Reasons of a failed run. An older app shows both as any other failure.
const (
	Unknown    = "unknown"     // it may have done part of its work, or all of it
	NotStarted = "not_started" // the agent never got it, so it can be sent again
)

// Agent is what a runner tells the app about one of its agents.
type Agent struct {
	Name  string `json:"name"`
	CLI   string `json:"cli"`
	Model string `json:"model,omitempty"`
}

// Usage is what a run used.
type Usage struct {
	InputTokens  int64    `json:"input_tokens"`
	OutputTokens int64    `json:"output_tokens"`
	CostUSD      *float64 `json:"cost_usd,omitempty"`
}

// Message is any message. Which fields it has depends on its type.
type Message struct {
	Type Type `json:"type"`

	// hello
	Version  int      `json:"version,omitempty"`
	Runner   string   `json:"runner,omitempty"`
	Computer string   `json:"computer,omitempty"`
	Build    string   `json:"build,omitempty"` // the runner program's version
	OS       string   `json:"os,omitempty"`
	CLIs     []string `json:"clis,omitempty"`
	Agents   []Agent  `json:"agents,omitempty"`
	Runs     []string `json:"runs,omitempty"` // not finished, or not yet confirmed

	// every message about a run
	RunID string `json:"run_id,omitempty"`

	// run
	Agent        string `json:"agent,omitempty"`
	Conversation string `json:"conversation,omitempty"`

	// run, step
	Text string `json:"text,omitempty"`

	// accepted
	Delivery string `json:"delivery,omitempty"`

	// approval, decision
	ApprovalID string `json:"approval_id,omitempty"`
	Host       string `json:"host,omitempty"`
	Allow      bool   `json:"allow,omitempty"`

	// finish
	Status string `json:"status,omitempty"`
	Spoken string `json:"spoken,omitempty"`
	Full   string `json:"full,omitempty"`
	Error  string `json:"error,omitempty"`
	Reason string `json:"reason,omitempty"` // Unknown, NotStarted or empty
	Usage  *Usage `json:"usage,omitempty"`
}

// ErrVersion means the other side speaks another version.
var ErrVersion = errors.New("incompatible protocol version")

// Mismatch tells a person what to do about two versions that don't match.
func Mismatch(app, runner int) string {
	older := "runner"
	if app < runner {
		older = "app"
	}
	return fmt.Sprintf("the app and the runner do not work together: update the %s (protocol version: app %d, runner %d)", older, app, runner)
}

// Encode checks a message and returns its JSON.
func Encode(m Message) ([]byte, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// Decode reads and checks a message. Unknown fields are ignored.
func Decode(data []byte) (Message, error) {
	if len(data) > MaxMessage {
		return Message{}, errors.New("message is too large")
	}
	var m Message
	if err := json.Unmarshal(data, &m); err != nil {
		return Message{}, errors.New("message is not valid JSON")
	}
	return m, m.check()
}

func (m Message) check() error {
	for _, f := range []struct {
		name, value string
		max         int
	}{
		{"runner", m.Runner, MaxName}, {"computer", m.Computer, MaxName},
		{"build", m.Build, MaxName}, {"os", m.OS, MaxName}, {"run_id", m.RunID, MaxName},
		{"agent", m.Agent, MaxName}, {"conversation", m.Conversation, MaxName},
		{"delivery", m.Delivery, MaxName}, {"status", m.Status, MaxName}, {"reason", m.Reason, MaxName},
		{"approval_id", m.ApprovalID, MaxName}, {"host", m.Host, MaxHost},
		{"text", m.Text, MaxText}, {"spoken", m.Spoken, MaxSpoken}, {"full", m.Full, MaxFull}, {"error", m.Error, MaxError},
	} {
		if len(f.value) > f.max {
			return fmt.Errorf("%s: %s is longer than %d bytes", m.Type, f.name, f.max)
		}
	}
	if len(m.CLIs) > MaxList || len(m.Agents) > MaxList || len(m.Runs) > MaxList {
		return fmt.Errorf("%s: a list has more than %d entries", m.Type, MaxList)
	}
	need := func(name, value string) error {
		if value == "" {
			return fmt.Errorf("%s: %s is missing", m.Type, name)
		}
		return nil
	}
	switch m.Type {
	case Ping:
		return nil
	case Hello:
		if m.Version != Version {
			return fmt.Errorf("%w: this side has %d, the other has %d", ErrVersion, Version, m.Version)
		}
		for _, a := range m.Agents {
			if a.Name == "" || len(a.Name) > MaxName || len(a.CLI) > MaxName || len(a.Model) > MaxName {
				return errors.New("hello: an agent has no name, or a value that is too long")
			}
		}
		for _, s := range append(append([]string{}, m.CLIs...), m.Runs...) {
			if len(s) > MaxName {
				return errors.New("hello: a value is too long")
			}
		}
		return need("runner", m.Runner)
	case Run:
		return errors.Join(need("run_id", m.RunID), need("agent", m.Agent), need("conversation", m.Conversation), need("text", m.Text))
	case Accepted:
		if m.Delivery != Started && m.Delivery != Queued && m.Delivery != Steered {
			return errors.New("accepted: unknown delivery")
		}
	case Step:
		if len(m.Text) > MaxStep {
			return fmt.Errorf("step: text is longer than %d bytes", MaxStep)
		}
	case Finish:
		if m.Status != Completed && m.Status != Interrupted && m.Status != Failed {
			return errors.New("finish: unknown status")
		}
	case Approval:
		// The app shows it to a person, so it must be a plain name.
		if strings.ContainsFunc(m.Host, func(r rune) bool { return r <= ' ' || r > '~' }) {
			return errors.New("approval: the host is not a plain name")
		}
		return errors.Join(need("run_id", m.RunID), need("approval_id", m.ApprovalID), need("host", m.Host))
	case Decision:
		return errors.Join(need("run_id", m.RunID), need("approval_id", m.ApprovalID))
	case FinishAck, Interrupt:
	default:
		return errors.New("unknown message type")
	}
	return need("run_id", m.RunID)
}

// Clip shortens s to at most max bytes without splitting a character.
func Clip(s string, max int) string {
	// JSON makes a broken character longer, and then the other side would
	// find the text too long.
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= max {
		return s
	}
	const more = "…"
	s = s[:max-len(more)]
	for len(s) > 0 {
		if r, size := utf8.DecodeLastRuneInString(s); r != utf8.RuneError || size > 1 {
			break
		}
		s = s[:len(s)-1]
	}
	return s + more
}
