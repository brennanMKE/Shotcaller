package pairing

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/brennanMKE/Shotcaller/internal/private"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

const (
	codeLife = 5 * time.Minute
	attempts = 5 // wrong codes before the right one stops working
)

// About is what a runner says about itself. The app shows it and trusts none
// of it.
type About struct {
	Name     string `json:"name"`
	Computer string `json:"computer"`
	OS       string `json:"os"`
	Build    string `json:"build"`
}

// Runner is a paired runner.
type Runner struct {
	ID string `json:"id"`
	About
	Paired        time.Time `json:"paired"`
	LastConnected time.Time `json:"lastConnected,omitzero"`
}

type entry struct {
	Runner
	KeyHash string `json:"key_hash"`
}

// Store is the app's list of paired runners, and the one code that is open.
type Store struct {
	path string
	now  func() time.Time

	// Reserved names are not given to a paired runner.
	Reserved func() []string

	mu      sync.Mutex
	runners []entry
	code    [32]byte // hash
	expires time.Time
	open    bool           // there is a code
	wrong   map[string]int // codes, by address
}

// ErrCode is all that a runner is told about a code that does not work.
var ErrCode = errors.New("this code is wrong, too old or already used: get a new one from the app")

// Open reads the list. A missing file means no runners.
func Open(path string) (*Store, error) {
	s := &Store{path: path, now: func() time.Time { return time.Now().Round(0) }} // the clock on the wall goes on during sleep
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s.runners)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// save writes the list. The caller holds s.mu.
func (s *Store) save(runners []entry) error {
	data, err := json.MarshalIndent(runners, "", "  ")
	if err != nil {
		return err
	}
	if err := private.WriteFile(s.path, data); err != nil {
		return err
	}
	s.runners = runners
	return nil
}

// NewCode opens a code and closes the one before it.
func (s *Store) NewCode() (code string, expires time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code = rand.Text()
	s.code, s.expires, s.open = sha256.Sum256([]byte(code)), s.now().Add(codeLife), true
	s.wrong = map[string]int{}
	return code, s.expires
}

// CancelCode closes the open code.
func (s *Store) CancelCode() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = false
}

// Redeem exchanges a code for a key, which only the runner will have. blocked
// means that this wrong code was one too many from that address. The open code
// goes on working for others, or a stranger could stop all pairing. It has 130
// random bits, so the limit is not what protects it.
func (s *Store) Redeem(from, code string, about About) (key string, r Runner, blocked bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open || s.wrong[from] >= attempts || !s.now().Before(s.expires) {
		return "", r, false, ErrCode
	}
	hash := sha256.Sum256([]byte(code))
	if subtle.ConstantTimeCompare(hash[:], s.code[:]) != 1 {
		if len(s.wrong) < 1000 || s.wrong[from] > 0 {
			s.wrong[from]++
		}
		return "", r, s.wrong[from] == attempts, ErrCode
	}
	s.open = false
	about.Name = s.freeName(clean(about.Name))
	key = rand.Text() + rand.Text()
	r = Runner{ID: rand.Text(), About: about.clean(), Paired: s.now()}
	if err := s.save(append(slices.Clone(s.runners), entry{r, hashKey(key)})); err != nil {
		return "", r, false, err
	}
	return key, r, false, nil
}

// freeName makes a name unlike any other, so the owner can tell runners apart.
func (s *Store) freeName(name string) string {
	if name == "" {
		name = "Runner"
	}
	var taken []string
	if s.Reserved != nil {
		taken = s.Reserved()
	}
	for _, r := range s.runners {
		taken = append(taken, r.Name)
	}
	free := name
	for n := 2; slices.ContainsFunc(taken, func(t string) bool { return strings.EqualFold(t, free) }); n++ {
		free = fmt.Sprintf("%s %d", protocol.Clip(name, protocol.MaxName-10), n)
	}
	return free
}

func (a About) clean() About {
	return About{Name: clean(a.Name), Computer: clean(a.Computer), OS: clean(a.OS), Build: clean(a.Build)}
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	return protocol.Clip(strings.TrimSpace(s), protocol.MaxName)
}

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// Identify returns the runner that has a key.
func (s *Store) Identify(key string) (id, name string, ok bool) {
	hash := hashKey(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runners {
		if subtle.ConstantTimeCompare([]byte(hash), []byte(r.KeyHash)) == 1 {
			return r.ID, r.Name, true
		}
	}
	return "", "", false
}

// Connected notes a connection and what the runner now says about itself. The
// name stays the one it was given.
func (s *Store) Connected(id string, about About) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	runners := slices.Clone(s.runners)
	for i := range runners {
		if r := &runners[i]; r.ID == id {
			about.Name = r.Name
			r.About, r.LastConnected = about.clean(), s.now()
			return s.save(runners)
		}
	}
	return nil
}

// Remove forgets a runner. Its key stops working at once.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(slices.DeleteFunc(slices.Clone(s.runners), func(r entry) bool { return r.ID == id }))
}

// List returns the runners, oldest first.
func (s *Store) List() []Runner {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Runner, 0, len(s.runners))
	for _, r := range s.runners {
		out = append(out, r.Runner)
	}
	return out
}
