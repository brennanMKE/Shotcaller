package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/private"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// Limits of what a runner keeps.
const (
	keepAnswer  = 7 * 24 * time.Hour  // that the app has not confirmed
	keepAnswers = 10 << 20            // bytes of them, together
	keepID      = 30 * 24 * time.Hour // of a run that is over, so a repeat does nothing
	keepIDs     = 1000
)

// journal remembers every run on disk, one file each, so that a run never
// starts twice and an answer survives a restart. It never holds a request's
// text.
type journal struct {
	dir     string
	records map[string]*record
}

type record struct {
	ID    string    `json:"id"`
	Taken time.Time `json:"taken"`
	// Started is written just before the agent gets the request.
	Started bool              `json:"started,omitempty"`
	Result  *protocol.Message `json:"result,omitempty"`
	Ended   time.Time         `json:"ended,omitzero"`
	// Over means that the app confirmed the result, or that it was dropped.
	Over bool `json:"over,omitempty"`
}

func openJournal(dir string) (*journal, error) {
	j := &journal{dir: dir, records: map[string]*record{}}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		path := filepath.Join(dir, f.Name())
		if !strings.HasSuffix(f.Name(), ".json") {
			os.Remove(path) // left by a crash during a write
			continue
		}
		r := &record{}
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, r)
		}
		if err != nil || r.ID == "" {
			log.Print("a file about a past request is damaged: ", f.Name())
			continue
		}
		j.records[r.ID] = r
	}
	return j, nil
}

// path makes a safe file name of an id, which the app chose.
func (j *journal) path(id string) string {
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(j.dir, hex.EncodeToString(sum[:16])+".json")
}

func (j *journal) put(r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := private.WriteFile(j.path(r.ID), data); err != nil {
		return err
	}
	j.records[r.ID] = &r
	return nil
}

// remove forgets a run that never started, so that it can be sent again.
func (j *journal) remove(id string) {
	if err := os.Remove(j.path(id)); err != nil {
		log.Print("could not forget a request: ", err)
	}
	delete(j.records, id)
}

// over drops a run's result and keeps its id.
func (j *journal) over(id string) {
	r := record{ID: id, Taken: time.Now().Round(0), Ended: time.Now().Round(0), Over: true}
	if old := j.records[id]; old != nil {
		r.Taken, r.Ended = old.Taken, old.Ended
	}
	if err := j.put(r); err != nil {
		log.Print("could not note that a request is over: ", err)
	}
}

// open lists the runs that are not over, oldest first.
func (j *journal) open() []*record {
	var out []*record
	for _, r := range j.records {
		if !r.Over {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *record) int { return a.Taken.Compare(b.Taken) })
	return out
}

// old lists the runs whose results are over the limits.
func (j *journal) old(now time.Time) []string {
	var out []string
	total := 0
	list := j.open()
	for _, r := range slices.Backward(list) { // newest first
		if r.Result == nil {
			continue
		}
		total += len(r.Result.Full) + len(r.Result.Spoken) + len(r.Result.Error)
		if now.Sub(r.Ended) > keepAnswer || total > keepAnswers {
			out = append(out, r.ID)
		}
	}
	return out
}

// trim forgets the ids of runs that ended long ago.
func (j *journal) trim(now time.Time) {
	var over []*record
	for _, r := range j.records {
		if r.Over {
			over = append(over, r)
		}
	}
	slices.SortFunc(over, func(a, b *record) int { return b.Ended.Compare(a.Ended) })
	for i, r := range over {
		if i >= keepIDs || now.Sub(r.Ended) > keepID {
			os.Remove(j.path(r.ID))
			delete(j.records, r.ID)
		}
	}
}
