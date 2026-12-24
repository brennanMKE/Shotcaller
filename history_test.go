package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
	"github.com/brennanMKE/Shotcaller/internal/store"
)

var keepAll = config.History{On: true}

// testService has a stand-in for a runner, which answers with the id of the
// conversation. It never answers "wait", and fails "fail".
func testService(t *testing.T, path string, h config.History) *Service {
	t.Helper()
	const key = "0123456789abcdef"
	server, err := hub.New(hub.Options{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(server)
	ws, _, err := websocket.Dial(t.Context(), web.URL, &websocket.DialOptions{
		HTTPHeader: map[string][]string{"Authorization": {"Bearer " + key}}})
	if err != nil {
		t.Fatal(err)
	}
	link := protocol.NewLink(ws, protocol.DefaultTiming)
	link.Send(protocol.Message{Type: protocol.Hello, Version: protocol.Version, Runner: "Mac"})
	go func() {
		for {
			m, err := link.Read(0)
			if err != nil {
				return
			}
			switch {
			case m.Type == protocol.Interrupt:
				link.Send(protocol.Message{Type: protocol.Finish, RunID: m.RunID, Status: protocol.Interrupted})
			case m.Type != protocol.Run || m.Text == "wait":
			case m.Text == "fail":
				link.Send(protocol.Message{Type: protocol.Finish, RunID: m.RunID, Status: protocol.Failed, Error: "no luck"})
			default:
				link.Send(protocol.Message{Type: protocol.Finish, RunID: m.RunID, Status: protocol.Completed,
					Spoken: m.Conversation, Full: "answer to " + m.Text})
			}
		}
	}()
	s := &Service{agents: &agents{hub: server}}
	s.history.path = path
	if err := s.history.use(h); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.history.close(); server.Close(); link.Close(); web.Close() })
	for range 1000 {
		if len(server.Runners()) == 1 {
			return s
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the runner did not connect")
	return nil
}

func ask(t *testing.T, s *Service, agent, id, text string) (conversation string) {
	t.Helper()
	answer, err := s.Ask(t.Context(), id, "Mac", agent, text)
	if err != nil {
		t.Fatal(err)
	}
	return answer.Spoken
}

func TestFollowUpAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	s := testService(t, path, keepAll)
	first := ask(t, s, "Elliot", "1", "one")
	other := ask(t, s, "Nora", "2", "two")
	if again := ask(t, s, "Elliot", "3", "three"); again != first || other == first {
		t.Errorf("conversations %q, %q and %q", first, again, other)
	}
	if _, err := s.Ask(t.Context(), "3", "Mac", "Elliot", "again"); !errors.Is(err, hub.ErrDuplicate) {
		t.Errorf("got %v", err)
	}
	// The app quits while an agent works.
	go s.Ask(context.Background(), "4", "Mac", "Elliot", "wait")
	for range 1000 {
		if c, _ := s.Conversation(first); len(c.Items) == 3 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	s.agents.hub.Close()
	time.Sleep(20 * time.Millisecond)
	s.history.close()

	s = testService(t, path, keepAll)
	last, err := s.LastConversation()
	if err != nil || last == nil || last.ID != first || len(last.Items) != 3 {
		t.Fatalf("got %+v, %v", last, err)
	}
	if a, b := last.Items[1], last.Items[2]; a.Full != "answer to three" || b.Status != protocol.Interrupted {
		t.Errorf("got %+v", last.Items)
	}
	if again := ask(t, s, "Elliot", "5", "five"); again != first {
		t.Error("a follow-up started another conversation")
	}
}

func TestResults(t *testing.T) {
	s := testService(t, filepath.Join(t.TempDir(), "history.db"), keepAll)
	if _, err := s.Ask(t.Context(), "1", "Mac", "Elliot", "fail"); err == nil {
		t.Error("want an error")
	}
	done := make(chan error)
	go func() {
		_, err := s.Ask(context.Background(), "2", "Mac", "Elliot", "wait")
		done <- err
	}()
	for waiting := true; waiting; {
		s.Interrupt("2") // does nothing until the request is on its way
		select {
		case err := <-done:
			if !errors.Is(err, hub.ErrInterrupted) {
				t.Errorf("got %v", err)
			}
			waiting = false
		case <-time.After(time.Millisecond):
		}
	}
	c, err := s.CurrentConversation("Mac", "Elliot")
	if err != nil || len(c.Items) != 2 || c.Items[0].Status != protocol.Failed || c.Items[0].Error == "" || c.Items[1].Status != protocol.Interrupted {
		t.Errorf("got %+v, %v", c, err)
	}
}

func TestChangeConversation(t *testing.T) {
	s := testService(t, filepath.Join(t.TempDir(), "history.db"), keepAll)
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	first := ask(t, s, "Elliot", "1", "one")
	do(s.NewConversation("Mac", "Elliot"))
	if c, err := s.CurrentConversation("Mac", "Elliot"); c != nil || err != nil {
		t.Errorf("got %+v, %v", c, err)
	}
	second := ask(t, s, "Elliot", "2", "the second")
	do(s.ContinueConversation(first))
	if third := ask(t, s, "Elliot", "3", "three"); second == first || third != first {
		t.Errorf("got %q, %q and %q", first, second, third)
	}
	if list, err := s.Conversations("the second", 0, 10); err != nil || len(list) != 1 || list[0].ID != second {
		t.Errorf("got %+v, %v", list, err)
	}
	do(s.DeleteConversation(first))
	if again := ask(t, s, "Elliot", "4", "four"); again == first {
		t.Error("continued a deleted conversation")
	}
	do(s.DeleteHistory())
	if list, err := s.Conversations("", 0, 10); err != nil || len(list) != 0 {
		t.Errorf("got %+v, %v", list, err)
	}
	if err := s.ContinueConversation(second); !errors.Is(err, store.ErrMissing) {
		t.Errorf("got %v", err)
	}
}

func TestHistoryOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	s := testService(t, path, config.History{})
	first := ask(t, s, "Elliot", "1", "one")
	if again := ask(t, s, "Elliot", "2", "two"); again != first {
		t.Error("a follow-up started another conversation")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("made a file")
	}
	if list, err := s.Conversations("", 0, 10); err != nil || list == nil || len(list) != 0 {
		t.Errorf("got %+v, %v", list, err)
	}
	if err := s.history.use(keepAll); err != nil {
		t.Fatal(err)
	}
	ask(t, s, "Elliot", "3", "three")
	if err := s.history.use(config.History{}); err != nil {
		t.Fatal(err)
	}
	ask(t, s, "Elliot", "4", "four")
	if c, err := s.Conversation(first); err != nil || len(c.Items) != 1 || c.Items[0].Request != "three" {
		t.Errorf("got %+v, %v", c, err)
	}
}

// An answer that comes after Ask has given up replaces the failure. A runner's
// id and its name mean the same conversation.
func TestLateAnswerIsStored(t *testing.T) {
	s := testService(t, filepath.Join(t.TempDir(), "history.db"), keepAll)
	first := ask(t, s, "Elliot", "1", "one")
	if _, err := s.Ask(t.Context(), "2", hub.Local, "Elliot", "fail"); err == nil {
		t.Fatal("want an error")
	}
	late := []hub.Waiting{{ID: "2", State: hub.Away}, {ID: "2", State: hub.Answered, Answer: &hub.Answer{Full: "late"}}, {ID: "2", State: hub.Failed, Error: "x"}}
	for i := range late { // only the first result counts
		s.history.late(late[i : i+1])
	}
	c, err := s.CurrentConversation(hub.Local, "Elliot")
	if err != nil || c == nil || c.ID != first || c.Runner != "Mac" || len(c.Items) != 2 {
		t.Fatalf("got %+v, %v", c, err)
	}
	// The runner repeats the answer after a restart, when history may be off.
	s.history.noted = nil
	if err := s.history.use(config.History{}); err != nil {
		t.Fatal(err)
	}
	s.history.late(late[1:2])
	after, err := s.CurrentConversation(hub.Local, "Elliot")
	if err != nil || after.Updated != c.Updated {
		t.Errorf("got %+v, %v", after, err)
	}
	if turn := after.Items[1]; turn.Status != protocol.Completed || turn.Full != "late" || turn.Error != "" {
		t.Errorf("got %+v", turn)
	}
}

// The answer to a request that was running when history was turned off.
func TestHistoryTurnedOffDuringWork(t *testing.T) {
	s := testService(t, filepath.Join(t.TempDir(), "history.db"), keepAll)
	c, err := s.history.begin("desk", "Elliot", "1", "one")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.history.use(config.History{}); err != nil {
		t.Fatal(err)
	}
	s.history.end("1", hub.Answer{Spoken: "private", Full: "private"}, nil)
	got, err := s.Conversation(c)
	if err != nil || len(got.Items) != 1 || got.Items[0].Full != "" || got.Items[0].Spoken != "" || got.Items[0].Status != protocol.Completed {
		t.Errorf("got %+v, %v", got, err)
	}
}

// A request whose connection was lost has no end, until it is known.
func TestLostRequestEnds(t *testing.T) {
	for _, why := range []error{hub.ErrInterrupted, hub.ErrRemoved} {
		s := testService(t, filepath.Join(t.TempDir(), "history.db"), keepAll)
		if _, err := s.history.begin("Mac", "Elliot", "1", "one"); err != nil {
			t.Fatal(err)
		}
		s.history.gone("1", why)
		c, err := s.CurrentConversation("Mac", "Elliot")
		if err != nil || c == nil || len(c.Items) != 1 {
			t.Fatalf("got %+v, %v", c, err)
		}
		want := protocol.Failed
		if why == hub.ErrInterrupted {
			want = protocol.Interrupted
		}
		if c.Items[0].Status != want {
			t.Errorf("%v: got %+v", why, c.Items[0])
		}
	}
}
