package main

import (
	"path/filepath"
	"testing"
)

func TestDatabaseReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), defaultDB)
	s, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	n := testTime()
	d := demo(n)
	r := build(d, nil, nil, defaults(), n)
	if err := s.save(d, r); err != nil {
		s.close()
		t.Fatal(err)
	}
	s.close()
	s, err = openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if len(s.previous(true)) != len(d.Quotes) {
		t.Fatal("history not retained")
	}
	if len(s.previous(false)) != 0 {
		t.Fatal("demo isolation failed")
	}
}
