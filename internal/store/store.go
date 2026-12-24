// Package store keeps conversations in a SQLite file. It never sees audio.
package store

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"
	"modernc.org/sqlite"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// Running is the status of a turn without a result. The others are the
// protocol's.
const Running = "running"

// ErrMissing means there is no conversation with that id.
var ErrMissing = errors.New("this conversation is no longer stored")

// ErrDuplicate means a turn with that id is stored already.
var ErrDuplicate = errors.New("this request was already sent")

// Conversation is one line in the list. Times are Unix milliseconds.
type Conversation struct {
	ID      string `json:"id"`
	Runner  string `json:"runner"`
	Agent   string `json:"agent"`
	Title   string `json:"title"` // the start of its first request
	Turns   int    `json:"turns"`
	Started int64  `json:"started"`
	Updated int64  `json:"updated"`
	Match   string `json:"match,omitempty"` // in a search, the first turn that matches
}

// Turn is a request and what became of it.
type Turn struct {
	ID      string          `json:"id"`
	Request string          `json:"request"`
	Status  string          `json:"status"`
	Spoken  string          `json:"spoken"`
	Full    string          `json:"full"`
	Error   string          `json:"error,omitempty"`
	Usage   *protocol.Usage `json:"usage,omitempty"`
	Started int64           `json:"started"`
	Ended   int64           `json:"ended"` // 0 if the end is not known
}

// migrations bring a file from version n to n+1. Never change one that has been
// released: add another.
var migrations = []string{`
CREATE TABLE conversations (
	id      TEXT PRIMARY KEY,
	runner  TEXT NOT NULL,
	agent   TEXT NOT NULL,
	started INTEGER NOT NULL,
	updated INTEGER NOT NULL
) STRICT;
CREATE INDEX conversations_updated ON conversations (updated);
-- The conversation that the next request to an agent continues.
CREATE TABLE current (
	runner       TEXT NOT NULL,
	agent        TEXT NOT NULL,
	conversation TEXT NOT NULL REFERENCES conversations ON DELETE CASCADE,
	PRIMARY KEY (runner, agent)
) STRICT;
CREATE INDEX current_conversation ON current (conversation);
CREATE TABLE turns (
	n             INTEGER PRIMARY KEY,
	id            TEXT NOT NULL UNIQUE,
	conversation  TEXT NOT NULL REFERENCES conversations ON DELETE CASCADE,
	request       TEXT NOT NULL,
	status        TEXT NOT NULL,
	spoken        TEXT NOT NULL DEFAULT '',
	full          TEXT NOT NULL DEFAULT '',
	error         TEXT NOT NULL DEFAULT '',
	input_tokens  INTEGER, -- all three are null if the usage is not known
	output_tokens INTEGER,
	cost_usd      REAL,
	started       INTEGER NOT NULL,
	ended         INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX turns_conversation ON turns (conversation, n);
CREATE INDEX turns_started ON turns (started);
`}

// Store is an open file.
type Store struct {
	db  *sql.DB
	now func() time.Time

	mu   sync.Mutex
	keep time.Duration // 0 for no limit
}

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, _ := args[0].(string)
		return fold(s), nil
	})
}

// fold makes text comparable: Hangul can be stored whole or as separate letters.
func fold(s string) string { return strings.ToLower(norm.NFC.String(s)) }

// Open opens or creates the file at path, which must be absolute. Turns that
// were running when the app last ended become interrupted.
func Open(path string) (*Store, error) { return open(path, migrations, time.Now) }

func open(path string, migrations []string, now func() time.Time) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// SQLite gives its journal the permissions of the file.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(os.Chmod(path, 0o600), f.Close()); err != nil {
		return nil, err
	}

	name := filepath.ToSlash(path)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name // C:/…
	}
	// Deleted text must be gone from the disk: secure_delete writes zeros over
	// it, and there is no write-ahead log that would keep a copy. Sorting must
	// not put text in temporary files either.
	options := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"busy_timeout(5000)", "secure_delete(ON)", "journal_mode(DELETE)", "temp_store(MEMORY)", "foreign_keys(ON)"}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: name, RawQuery: options.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: now}
	if err = migrate(db, migrations); err == nil {
		_, err = db.Exec(`UPDATE turns SET status = ? WHERE status = ?`, protocol.Interrupted, Running)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func migrate(db *sql.DB, migrations []string) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return errors.New("a newer version of Shotcaller made this file")
	}
	for ; version < len(migrations); version++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		_, err = tx.Exec(migrations[version])
		if err == nil {
			_, err = tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, version+1))
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("could not update to version %d: %w", version+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the file. Later calls return an error.
func (s *Store) Close() error { return s.db.Close() }

// Keep limits how long turns are kept, from now on; 0 is no limit. Old turns
// are removed at once, and later whenever a request is stored or the list is
// read.
func (s *Store) Keep(limit time.Duration) error {
	s.mu.Lock()
	s.keep = limit
	s.mu.Unlock()
	return s.prune()
}

func (s *Store) prune() error {
	s.mu.Lock()
	keep := s.keep
	s.mu.Unlock()
	if keep <= 0 {
		return nil
	}
	return s.change(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM turns WHERE started < ? AND status != ?`,
			s.now().Add(-keep).UnixMilli(), Running); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM conversations WHERE id NOT IN (SELECT conversation FROM turns)`)
		return err
	})
}

func (s *Store) change(f func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Begin stores a request before it is sent, and makes its conversation the
// agent's current one.
func (s *Store) Begin(conversation, runner, agent, turn, request string) error {
	if err := s.prune(); err != nil {
		return err
	}
	now := s.now().UnixMilli()
	return s.change(func(tx *sql.Tx) error {
		var known int
		if err := tx.QueryRow(`SELECT count(*) FROM turns WHERE id = ?`, turn).Scan(&known); err != nil {
			return err
		}
		if known > 0 {
			return ErrDuplicate
		}
		if _, err := tx.Exec(`INSERT INTO conversations (id, runner, agent, started, updated) VALUES (?1, ?2, ?3, ?4, ?4)
			ON CONFLICT (id) DO UPDATE SET updated = excluded.updated`, conversation, runner, agent, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO turns (id, conversation, request, status, started) VALUES (?, ?, ?, ?, ?)`,
			turn, conversation, request, Running, now); err != nil {
			return err
		}
		return setCurrent(tx, runner, agent, conversation)
	})
}

func setCurrent(tx *sql.Tx, runner, agent, conversation string) error {
	_, err := tx.Exec(`INSERT INTO current (runner, agent, conversation) VALUES (?, ?, ?)
		ON CONFLICT (runner, agent) DO UPDATE SET conversation = excluded.conversation`, runner, agent, conversation)
	return err
}

// End stores the result of a turn: its ID, Status, Spoken, Full, Error and
// Usage. Nothing happens if the turn has been deleted.
func (s *Store) End(t Turn) error { return s.end(t, "") }

// EndLate is End for a result that can come again after a restart. The first
// one stays.
func (s *Store) EndLate(t Turn) error {
	return s.end(t, ` AND status <> '`+protocol.Completed+`' AND NOT (status = '`+protocol.Failed+`' AND ?1 = status AND ?4 IN (error, ''))`)
}

func (s *Store) end(t Turn, only string) error {
	var input, output *int64
	var cost *float64
	if t.Usage != nil {
		input, output, cost = &t.Usage.InputTokens, &t.Usage.OutputTokens, t.Usage.CostUSD
	}
	now := s.now().UnixMilli()
	return s.change(func(tx *sql.Tx) error {
		done, err := tx.Exec(`UPDATE turns SET status = ?1, spoken = ?2, full = ?3, error = ?4,
			input_tokens = ?5, output_tokens = ?6, cost_usd = ?7, ended = ?8 WHERE id = ?9`+only,
			t.Status, t.Spoken, t.Full, t.Error, input, output, cost, now, t.ID)
		if err != nil {
			return err
		}
		if n, err := done.RowsAffected(); n == 0 || err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE conversations SET updated = ? WHERE id = (SELECT conversation FROM turns WHERE id = ?)`, now, t.ID)
		return err
	})
}

const columns = `SELECT c.id, c.runner, c.agent, c.started, c.updated,
	(SELECT count(*) FROM turns WHERE conversation = c.id),
	coalesce((SELECT substr(request, 1, 100) FROM turns WHERE conversation = c.id ORDER BY n LIMIT 1), '')`

// List returns conversations, latest first. A query that is not empty selects
// those with a request or answer that contains it, ignoring case.
func (s *Store) List(query string, offset, limit int) ([]Conversation, error) {
	if err := s.prune(); err != nil {
		return nil, err
	}
	const order = ` ORDER BY c.updated DESC, c.rowid DESC LIMIT ?2 OFFSET ?3`
	query = fold(strings.TrimSpace(query))
	if query == "" {
		return s.conversations(columns+`, '' FROM conversations c WHERE ?1 = ''`+order, query, limit, offset)
	}
	// SQLite's full-text search does not suit Korean. Its usual tokenizer finds
	// whole words, but Korean joins particles to them, and its trigram one needs
	// three characters where many Korean words have two.
	return s.conversations(columns+`, (SELECT id FROM turns WHERE n = m.n) FROM conversations c
		JOIN (SELECT conversation, min(n) AS n FROM turns
			WHERE instr(fold(request), ?1) OR instr(fold(spoken), ?1) OR instr(fold(full), ?1)
			GROUP BY conversation) m ON m.conversation = c.id`+order, query, limit, offset)
}

func (s *Store) conversations(query string, args ...any) ([]Conversation, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.Runner, &c.Agent, &c.Started, &c.Updated, &c.Turns, &c.Title, &c.Match); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) one(where string, args ...any) (Conversation, error) {
	found, err := s.conversations(columns+`, '' FROM conversations c `+where, args...)
	if err != nil {
		return Conversation{}, err
	}
	if len(found) == 0 {
		return Conversation{}, ErrMissing
	}
	return found[0], nil
}

// Get returns a conversation.
func (s *Store) Get(id string) (Conversation, error) { return s.one(`WHERE c.id = ?`, id) }

// Current returns the conversation that an agent's next request continues.
func (s *Store) Current(runner, agent string) (Conversation, error) {
	return s.one(`JOIN current r ON r.conversation = c.id WHERE r.runner = ? AND r.agent = ?`, runner, agent)
}

// Last returns the current conversation that was used most recently.
func (s *Store) Last() (Conversation, error) {
	return s.one(`JOIN current r ON r.conversation = c.id ORDER BY c.updated DESC, c.rowid DESC LIMIT 1`)
}

// Continue makes a conversation its agent's current one.
func (s *Store) Continue(id string) error {
	return s.change(func(tx *sql.Tx) error {
		var runner, agent string
		err := tx.QueryRow(`SELECT runner, agent FROM conversations WHERE id = ?`, id).Scan(&runner, &agent)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMissing
		}
		if err != nil {
			return err
		}
		return setCurrent(tx, runner, agent, id)
	})
}

// Leave means an agent's next request starts a conversation.
func (s *Store) Leave(runner, agent string) error {
	_, err := s.db.Exec(`DELETE FROM current WHERE runner = ? AND agent = ?`, runner, agent)
	return err
}

// Turns returns a conversation's turns, oldest first.
func (s *Store) Turns(conversation string) ([]Turn, error) {
	rows, err := s.db.Query(`SELECT id, request, status, spoken, full, error, input_tokens, output_tokens, cost_usd, started, ended
		FROM turns WHERE conversation = ? ORDER BY n`, conversation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Turn{}
	for rows.Next() {
		var t Turn
		var input, output *int64
		var cost *float64
		if err := rows.Scan(&t.ID, &t.Request, &t.Status, &t.Spoken, &t.Full, &t.Error, &input, &output, &cost, &t.Started, &t.Ended); err != nil {
			return nil, err
		}
		if input != nil && output != nil {
			t.Usage = &protocol.Usage{InputTokens: *input, OutputTokens: *output, CostUSD: cost}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Delete removes a conversation and its text from the file.
func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM conversations WHERE id = ?`, id)
	return err
}

// DeleteAll removes every conversation.
func (s *Store) DeleteAll() error {
	if _, err := s.db.Exec(`DELETE FROM conversations`); err != nil {
		return err
	}
	_, err := s.db.Exec(`VACUUM`) // the file has no more use for its size
	return err
}
