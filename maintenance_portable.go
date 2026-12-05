//go:build portable

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Explicit offline compaction. Never edit the existing archive if decoding or
// backup fails. Retain the original byte-for-byte; operator must stop all app instances.
func maintainArchive(path string, days int, now time.Time) (string, error) {
	if days < 1 || days > 36500 {
		return "", fmt.Errorf("retention days must be 1–36500")
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	cut := now.AddDate(0, 0, -days)
	tmp, e := os.CreateTemp(filepath.Dir(path), ".watchdog-compact-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if e = tmp.Chmod(0600); e != nil {
		return "", e
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 65536), 128<<20)
	n, kept := 0, 0
	for sc.Scan() {
		var s SavedScan
		if e = json.Unmarshal(sc.Bytes(), &s); e != nil {
			return "", fmt.Errorf("invalid row %d; archive unchanged", n+1)
		}
		n++
		if s.Report.At.IsZero() || !s.Report.At.Before(cut) {
			if _, e = tmp.Write(append(append([]byte(nil), sc.Bytes()...), '\n')); e != nil {
				return "", e
			}
			kept++
		}
	}
	if e = sc.Err(); e != nil {
		return "", e
	}
	if e = tmp.Sync(); e != nil {
		return "", e
	}
	if e = tmp.Close(); e != nil {
		return "", e
	}
	if n == kept {
		return fmt.Sprintf("No old rows; %d kept", kept), nil
	}
	backup := path + "." + now.UTC().Format("20060102T150405.000000000Z") + ".bak"
	out, e := os.OpenFile(backup, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	_, e = f.Seek(0, io.SeekStart)
	if e == nil {
		_, e = io.Copy(out, f)
	}
	if e == nil {
		e = out.Sync()
	}
	ce := out.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		_ = os.Remove(backup)
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	if e = os.Rename(tmp.Name(), path); e != nil {
		return "", e
	}
	return fmt.Sprintf("Kept %d/%d snapshots; full backup %s", kept, n, backup), nil
}
