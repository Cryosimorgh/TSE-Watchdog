package main

import "time"

// SavedScan is a recorded market observation, never a live recommendation.
type SavedScan struct {
	ID       int64
	Snapshot Snapshot
	Report   Report
}

const archiveLimit = 200

func scanDay(t time.Time) string { return t.In(tehran).Format("2006-01-02") }
