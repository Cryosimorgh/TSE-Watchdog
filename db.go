//go:build !portable

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

const defaultDB = "watchdog.sqlite"
const storageName = "SQLite"

type Store struct{ db *sql.DB }

func openStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, fmt.Errorf("sqlite open: %w", err)
	}
	// Keep a single connection so connection-local PRAGMAs apply to all operations.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, query := range []string{
		"PRAGMA busy_timeout=3000",
		"PRAGMA journal_mode=WAL",
		`CREATE TABLE IF NOT EXISTS scans (id INTEGER PRIMARY KEY, at TEXT NOT NULL, demo INTEGER NOT NULL, snapshot TEXT NOT NULL, report TEXT NOT NULL)`,
		"CREATE INDEX IF NOT EXISTS scans_at ON scans(at)",
	} {
		if _, err := db.Exec(query); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite initialization: %w", err)
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) save(x Snapshot, r Report) error {
	a, err := json.Marshal(x)
	if err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	d := 0
	if x.Demo {
		d = 1
	}
	_, err = s.db.Exec("INSERT INTO scans(at,demo,snapshot,report) VALUES(?,?,?,?)", r.At.UTC().Format(time.RFC3339Nano), d, string(a), string(b))
	if err != nil {
		return fmt.Errorf("sqlite insert: %w", err)
	}
	return nil
}

func (s *Store) previous(demo bool) []Quote {
	d := 0
	if demo {
		d = 1
	}
	var raw string
	if err := s.db.QueryRow("SELECT snapshot FROM scans WHERE demo=? AND json_array_length(snapshot, '$.Quotes') > 0 ORDER BY id DESC LIMIT 1", d).Scan(&raw); err != nil {
		return nil
	}
	var x Snapshot
	if err := json.Unmarshal([]byte(raw), &x); err != nil {
		return nil
	}
	return x.Quotes
}

func (s *Store) close() { _ = s.db.Close() }

// archive returns nonempty snapshots only. Day boundaries use Tehran time.
func (s *Store) archive(day string, demo bool, limit int) ([]SavedScan, error) {
	d := 0
	if demo {
		d = 1
	}
	query := "SELECT id,snapshot,report FROM scans WHERE demo=? AND json_array_length(snapshot, '$.Quotes') > 0"
	args := []any{d}
	if day != "" {
		start, err := time.ParseInLocation("2006-01-02", day, tehran)
		if err != nil {
			return nil, err
		}
		query += " AND julianday(at)>=julianday(?) AND julianday(at)<julianday(?)"
		args = append(args, start.UTC().Format(time.RFC3339), start.AddDate(0, 0, 1).UTC().Format(time.RFC3339))
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedScan
	for rows.Next() {
		var x SavedScan
		var a, b string
		if err = rows.Scan(&x.ID, &a, &b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(a), &x.Snapshot); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &x.Report); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}


// Read one opening snapshot without decoding the entire day's market boards.
func (s *Store) quantOpeningArchive(day string,demo bool)([]SavedScan,error) {
 start,e:=time.ParseInLocation("2006-01-02",day,tehran)
 if e!=nil{return nil,e}
 d:=0;if demo{d=1}
 var x SavedScan
 var a,b string
 e=s.db.QueryRow("SELECT id,snapshot,report FROM scans WHERE demo=? AND json_array_length(snapshot, '$.Quotes') > 0 AND julianday(at)>=julianday(?) AND julianday(at)<julianday(?) ORDER BY id ASC LIMIT 1",d,start.UTC().Format(time.RFC3339),start.AddDate(0,0,1).UTC().Format(time.RFC3339)).Scan(&x.ID,&a,&b)
 if e==sql.ErrNoRows{return nil,nil}
 if e!=nil{return nil,e}
 if e=json.Unmarshal([]byte(a),&x.Snapshot);e!=nil{return nil,e}
 if e=json.Unmarshal([]byte(b),&x.Report);e!=nil{return nil,e}
 return []SavedScan{x},nil
}
