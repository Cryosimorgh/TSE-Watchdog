//go:build portable

package main

// Dependency-free append-only JSONL store for standalone builds. It is NOT SQLite.
// Use a separate path to avoid overwriting existing SQLite databases.
import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

const defaultDB = "watchdog-history.jsonl"
const storageName = "JSONL (portable build)"

type Store struct {
	mu     sync.Mutex
	path   string
	seq    int64
	latest [2][]Quote
}

func openStore(path string) (*Store, error) {
	if strings.HasSuffix(strings.ToLower(path), ".sqlite") || strings.HasSuffix(strings.ToLower(path), ".db") {
		return nil, fmt.Errorf("portable build needs a .jsonl history path, not a SQLite database")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := &Store{path: path}
	err = s.walk(func(x SavedScan) {
		if x.ID > s.seq {
			s.seq = x.ID
		}
		if len(x.Snapshot.Quotes) > 0 {
			i := 0
			if x.Snapshot.Demo {
				i = 1
			}
			s.latest[i] = x.Snapshot.Quotes
		}
	})
	return s, err
}
func (s *Store) walk(fn func(SavedScan)) error {
	f, err := os.Open(s.path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 128*1024*1024)
	for sc.Scan() {
		var x SavedScan
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			return fmt.Errorf("invalid JSONL history: %w", err)
		}
		fn(x)
	}
	return sc.Err()
}
func (s *Store) save(x Snapshot, r Report) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	b, err := json.Marshal(SavedScan{ID: s.seq, Snapshot: x, Report: r})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(append(b, '\n')); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if len(x.Quotes) > 0 {
		i := 0
		if x.Demo {
			i = 1
		}
		s.latest[i] = x.Quotes
	}
	return nil
}
func (s *Store) archive(day string, demo bool, limit int) ([]SavedScan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if day != "" {
		if _, e := time.ParseInLocation("2006-01-02", day, tehran); e != nil {
			return nil, e
		}
	}
	out := make([]SavedScan, 0, limit)
	err := s.walk(func(x SavedScan) {
		if x.Snapshot.Demo != demo || len(x.Snapshot.Quotes) == 0 || day != "" && scanDay(x.Report.At) != day {
			return
		}
		if len(out) == limit {
			copy(out, out[1:])
			out = out[:limit-1]
		}
		out = append(out, x)
	})
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}
func (s *Store) previous(demo bool) []Quote {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := 0
	if demo {
		i = 1
	}
	return append([]Quote(nil), s.latest[i]...)
}
func (s *Store) close() {}
