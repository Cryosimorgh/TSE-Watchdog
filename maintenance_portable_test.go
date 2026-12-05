//go:build portable

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPortableCompactionPreservesBackup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.jsonl")
	s, e := openStore(p)
	if e != nil {
		t.Fatal(e)
	}
	n := testTime()
	for _, at := range []time.Time{n.AddDate(0, 0, -30), n} {
		if e = s.save(demo(at), Report{At: at, Demo: true}); e != nil {
			t.Fatal(e)
		}
	}
	s.close()
	old, _ := os.ReadFile(p)
	if _, e = maintainArchive(p, 7, n); e != nil {
		t.Fatal(e)
	}
	back, _ := filepath.Glob(p + ".*.bak")
	if len(back) != 1 {
		t.Fatal(back)
	}
	b, _ := os.ReadFile(back[0])
	if string(b) != string(old) {
		t.Fatal("backup differs")
	}
	s, e = openStore(p)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	a, e := s.archive("", true, 10)
	if e != nil || len(a) != 1 || !a[0].Report.At.Equal(n) {
		t.Fatal(a, e)
	}
}
