//go:build portable

package main

// Dependency-free append-only JSONL store for standalone builds. It is NOT SQLite.
// Use a separate path to avoid overwriting existing SQLite databases.
import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

const defaultDB = "watchdog-history.jsonl"
const storageName = "JSONL (portable build)"

type recordOffset struct {
	At     int64
	Length int
}
type Store struct {
	index  map[string][]recordOffset
	all    [2][]recordOffset
	end    int64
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
	s := &Store{path: path, index: map[string][]recordOffset{}}
	err = s.walk(func(x SavedScan, off recordOffset) {
		s.end = off.At + int64(off.Length)
		if x.ID > s.seq {
			s.seq = x.ID
		}
		if len(x.Snapshot.Quotes) > 0 {
			i := 0
			if x.Snapshot.Demo {
				i = 1
			}
			s.latest[i] = x.Snapshot.Quotes
			s.addIndex(x.Snapshot.Demo, x.Report.At, off)
		}
	})
	return s, err
}
func (s *Store) addIndex(demo bool, at time.Time, off recordOffset) {
	i := 0
	if demo {
		i = 1
	}
	k := fmt.Sprintf("%d:%s", i, scanDay(at))
	s.index[k] = append(s.index[k], off)
	s.all[i] = append(s.all[i], off)
}
func (s *Store) walk(fn func(SavedScan, recordOffset)) error {
	f, err := os.Open(s.path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 128*1024*1024)
	sc.Split(func(b []byte, eof bool) (int, []byte, error) {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			return i + 1, b[:i+1], nil
		}
		if eof && len(b) > 0 {
			return len(b), b, nil
		}
		return 0, nil, nil
	})
	var pos int64
	for sc.Scan() {
		var x SavedScan
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			return fmt.Errorf("invalid JSONL history: %w", err)
		}
		fn(x, recordOffset{pos, len(sc.Bytes())})
		pos += int64(len(sc.Bytes()))
	}
	return sc.Err()
}
func (s *Store) save(x Snapshot, r Report) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.seq + 1
	b, err := json.Marshal(SavedScan{ID: next, Snapshot: x, Report: r})
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != s.end {
		return fmt.Errorf("archive changed externally; restart before writing")
	}
	if s.end > 0 {
		var last [1]byte
		if _, err = f.ReadAt(last[:], s.end-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			return fmt.Errorf("archive final row lacks newline; offline repair required")
		}
	}
	off := recordOffset{s.end, len(b)}
	n, err := f.Write(b)
	if err != nil || n != len(b) {
		if err == nil {
			err = io.ErrShortWrite
		}
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	s.seq = next
	s.end += int64(len(b))
	if len(x.Quotes) > 0 {
		i := 0
		if x.Demo {
			i = 1
		}
		s.latest[i] = x.Quotes
		s.addIndex(x.Demo, r.At, off)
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
	if limit < 1 || limit > 10000 {
		return nil, fmt.Errorf("invalid archive limit")
	}
	i := 0
	if demo {
		i = 1
	}
	offsets := s.all[i]
	if day != "" {
		offsets = s.index[fmt.Sprintf("%d:%s", i, day)]
	}
	if len(offsets) > limit {
		offsets = offsets[len(offsets)-limit:]
	}
	out := make([]SavedScan, 0, len(offsets))
	f, e := os.Open(s.path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || info.Size() != s.end {
		return nil, fmt.Errorf("archive changed externally; restart to rebuild index")
	}
	for j := len(offsets) - 1; j >= 0; j-- {
		off := offsets[j]
		b := make([]byte, off.Length)
		if _, e = f.ReadAt(b, off.At); e != nil {
			return nil, e
		}
		var x SavedScan
		if e = json.Unmarshal(b, &x); e != nil {
			return nil, e
		}
		if x.Snapshot.Demo != demo || day != "" && scanDay(x.Report.At) != day {
			return nil, fmt.Errorf("archive index mismatch")
		}
		out = append(out, x)
	}
	return out, nil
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


// Read the first indexed session snapshot without decoding later boards.
func (s *Store) quantOpeningArchive(day string,demo bool)([]SavedScan,error) {
 s.mu.Lock();defer s.mu.Unlock()
 if _,e:=time.ParseInLocation("2006-01-02",day,tehran);e!=nil{return nil,e}
 i:=0;if demo{i=1}
 offsets:=s.index[fmt.Sprintf("%d:%s",i,day)]
 if len(offsets)==0{return nil,nil}
 f,e:=os.Open(s.path);if e!=nil{return nil,e};defer f.Close()
 info,e:=f.Stat();if e!=nil||info.Size()!=s.end{return nil,fmt.Errorf("archive changed externally; restart to rebuild index")}
 off:=offsets[0]
 b:=make([]byte,off.Length)
 if _,e=f.ReadAt(b,off.At);e!=nil{return nil,e}
 var x SavedScan
 if e=json.Unmarshal(b,&x);e!=nil{return nil,e}
 if x.Snapshot.Demo!=demo||scanDay(x.Report.At)!=day{return nil,fmt.Errorf("archive index mismatch")}
 return []SavedScan{x},nil
}
