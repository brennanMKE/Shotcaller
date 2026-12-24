package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

type clock struct{ time.Time }

func (c *clock) now() time.Time { c.Time = c.Add(time.Second); return c.Time }

// The folder's name has characters that mean something in an address.
func testPath(t *testing.T) string {
	name := "a b#c%20"
	if runtime.GOOS != "windows" {
		name += "?d"
	}
	return filepath.Join(t.TempDir(), name, "history.db")
}

func testStore(t *testing.T, path string) (*Store, *clock) {
	t.Helper()
	c := &clock{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	s, err := open(path, migrations, c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, c
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func add(t *testing.T, s *Store, conversation, agent, turn, request, full string) {
	t.Helper()
	must(t, s.Begin(conversation, "Mac", agent, turn, request))
	must(t, s.End(Turn{ID: turn, Status: protocol.Completed, Spoken: "Done.", Full: full}))
}

func ids(t *testing.T, s *Store, query string) string {
	t.Helper()
	list, err := s.List(query, 0, 100)
	must(t, err)
	out := []string{}
	for _, c := range list {
		out = append(out, c.ID)
	}
	return strings.Join(out, " ")
}

func TestRestart(t *testing.T) {
	path := testPath(t)
	s, _ := testStore(t, path)
	cost := 0.25
	must(t, s.Begin("a", "Mac", "Elliot", "1", "Run the tests"))
	must(t, s.End(Turn{ID: "1", Status: protocol.Completed, Spoken: "They pass.", Full: "All **pass**.",
		Usage: &protocol.Usage{InputTokens: 10, OutputTokens: 2, CostUSD: &cost}}))
	must(t, s.Begin("a", "Mac", "Elliot", "2", "Now deploy"))
	if err := s.Begin("a", "Mac", "Elliot", "2", "again"); !errors.Is(err, ErrDuplicate) {
		t.Errorf("got %v", err)
	}
	must(t, s.Close())

	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file: %v, %v", info.Mode(), err)
	}
	s, _ = testStore(t, path)
	last, err := s.Last()
	if err != nil || last.ID != "a" || last.Title != "Run the tests" || last.Turns != 2 || last.Runner != "Mac" || last.Agent != "Elliot" {
		t.Fatalf("got %+v, %v", last, err)
	}
	turns, err := s.Turns("a")
	if err != nil || len(turns) != 2 {
		t.Fatalf("got %+v, %v", turns, err)
	}
	if a := turns[0]; a.Status != protocol.Completed || a.Full != "All **pass**." || a.Usage == nil || a.Usage.InputTokens != 10 || *a.Usage.CostUSD != cost || a.Ended <= a.Started {
		t.Errorf("got %+v", a)
	}
	if b := turns[1]; b.Status != protocol.Interrupted || b.Ended != 0 || b.Usage != nil {
		t.Errorf("got %+v", b)
	}
}

func TestCurrent(t *testing.T) {
	s, _ := testStore(t, testPath(t))
	if _, err := s.Last(); !errors.Is(err, ErrMissing) {
		t.Errorf("empty: got %v", err)
	}
	add(t, s, "a", "Elliot", "1", "one", "")
	add(t, s, "b", "Nora", "2", "two", "")
	add(t, s, "c", "Elliot", "3", "three", "")
	want := func(agent, id string) {
		t.Helper()
		if c, err := s.Current("Mac", agent); c.ID != id || (id == "") != errors.Is(err, ErrMissing) {
			t.Errorf("%s: got %+v, %v", agent, c, err)
		}
	}
	want("Elliot", "c")
	want("Nora", "b")
	must(t, s.Continue("a"))
	want("Elliot", "a")
	if c, _ := s.Last(); c.ID != "b" {
		t.Errorf("last: got %+v", c)
	}
	must(t, s.Leave("Mac", "Elliot"))
	want("Elliot", "")
	if err := s.Continue("gone"); !errors.Is(err, ErrMissing) {
		t.Errorf("got %v", err)
	}
}

func TestSearch(t *testing.T) {
	s, _ := testStore(t, testPath(t))
	add(t, s, "ko", "Elliot", "1", "안녕하세요", "")
	add(t, s, "ko", "Elliot", "2", "항구에 배가 몇 척 있나요?", "노트파일을 읽었습니다.")
	add(t, s, "en", "Elliot", "3", "Fix the CAFÉ page", "100% of a_b")
	add(t, s, "apart", "Elliot", "4", "\u1112\u1161\u11ab\u1100\u1173\u11af", "") // 한글 in separate letters
	for query, want := range map[string]string{
		"": "apart en ko", "배": "ko", "파일": "ko", "항구": "ko", "한글": "apart", "비행기": "",
		"\u1107\u1162": "ko", // 배 in separate letters
		"café":         "en", " fix ": "en", "100%": "en", "%": "en", "a_b": "en", "axb": "", "done": "apart en ko", "'": "",
	} {
		if got := ids(t, s, query); got != want {
			t.Errorf("%q: got %q, want %q", query, got, want)
		}
	}
	list, err := s.List("배", 0, 10)
	if err != nil || list[0].Match != "2" || list[0].Title != "안녕하세요" {
		t.Errorf("got %+v, %v", list, err)
	}
	if list, _ := s.List("", 1, 1); len(list) != 1 || list[0].ID != "en" {
		t.Errorf("page: got %+v", list)
	}
}

// holds reports whether any file beside path contains text.
func holds(t *testing.T, path, text string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*"))
	must(t, err)
	if len(files) == 0 {
		t.Fatal("no files")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		must(t, err)
		if bytes.Contains(data, []byte(text)) {
			return true
		}
	}
	return false
}

func TestDeletedTextIsGone(t *testing.T) {
	path := testPath(t)
	s, _ := testStore(t, path)
	long := strings.Repeat("harbor-secret ", 2000) // fills pages of its own
	for i := range 20 {
		n := string(rune('a' + i))
		add(t, s, "gone"+n, "Elliot", "g"+n, "harbor-secret "+n, long)
		add(t, s, "kept"+n, "Elliot", "k"+n, "kept-text "+n, "kept-text")
	}
	if !holds(t, path, "harbor-secret") {
		t.Fatal("the test looks in the wrong place")
	}
	for i := range 20 {
		must(t, s.Delete("gone"+string(rune('a'+i))))
	}
	if holds(t, path, "harbor-secret") || !holds(t, path, "kept-text") {
		t.Error("the file has the wrong text after deleting some")
	}
	must(t, s.End(Turn{ID: "ga", Status: protocol.Completed, Full: "harbor-secret"})) // a late answer
	if holds(t, path, "harbor-secret") {
		t.Error("a late answer brought back a deleted request")
	}
	must(t, s.DeleteAll())
	if holds(t, path, "kept-text") || ids(t, s, "") != "" {
		t.Error("text is left after deleting all")
	}
	add(t, s, "new", "Elliot", "n", "still works", "")
}

func TestKeep(t *testing.T) {
	path := testPath(t)
	s, c := testStore(t, path)
	add(t, s, "old", "Elliot", "1", "old-text", "")
	add(t, s, "both", "Nora", "2", "old-text", "")
	c.Time = c.Add(10 * 24 * time.Hour)
	add(t, s, "both", "Nora", "3", "new-text", "")
	must(t, s.Keep(0))
	if got := ids(t, s, ""); got != "both old" {
		t.Errorf("no limit: got %q", got)
	}
	must(t, s.Keep(7*24*time.Hour))
	if got := ids(t, s, ""); got != "both" || holds(t, path, "old-text") {
		t.Errorf("limit: got %q", got)
	}
	c.Time = c.Add(10 * 24 * time.Hour)
	if got := ids(t, s, ""); got != "" {
		t.Errorf("later: got %q", got)
	}
}

func TestMigrations(t *testing.T) {
	path := testPath(t)
	s, _ := testStore(t, path)
	add(t, s, "a", "Elliot", "1", "one", "")
	must(t, s.Close())
	broken := append(migrations[:len(migrations):len(migrations)], `ALTER TABLE turns ADD COLUMN extra TEXT; nonsense`)
	if _, err := open(path, broken, time.Now); err == nil {
		t.Fatal("want an error")
	}
	next := append(migrations[:len(migrations):len(migrations)], `ALTER TABLE turns ADD COLUMN extra TEXT NOT NULL DEFAULT 'x'`)
	for range 2 { // the second time there is nothing to do
		s, err := open(path, next, time.Now)
		must(t, err)
		var extra string
		must(t, s.db.QueryRow(`SELECT extra FROM turns WHERE id = '1'`).Scan(&extra))
		must(t, s.Close())
		if extra != "x" {
			t.Errorf("got %q", extra)
		}
	}
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer version") {
		t.Errorf("got %v", err)
	}
	// The refusal left it as it was.
	s, err := open(path, next, time.Now)
	must(t, err)
	must(t, s.Close())
}

func TestNotADatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	must(t, os.WriteFile(path, []byte(strings.Repeat("not a database ", 100)), 0o644))
	if _, err := Open(path); err == nil {
		t.Error("want an error")
	}
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), "not a database") {
		t.Error("the file was changed")
	}
}
