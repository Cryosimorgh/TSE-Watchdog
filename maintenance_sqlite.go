//go:build !portable

package main

import (
	"fmt"
	"time"
)

func maintainArchive(path string, days int, now time.Time) (string, error) {
	return "", fmt.Errorf("offline compaction is implemented for portable JSONL only; use a separately backed-up SQLite maintenance procedure")
}
