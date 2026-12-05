package main

import (
	"context"
	"fmt"
	"os"
	"time"
)

type ExpiryReminder struct {
	ID, Symbol, Book string
	Expiry, Created  time.Time
	Days             int
	Delivered        bool
}

func (l *Ledger) reminders(now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.data.Demo {
		return nil
	}
	d := copyLedger(l.data)
	seen := map[string]bool{}
	for _, x := range d.Reminders {
		seen[x.ID] = true
	}
	changed := false
	for _, p := range d.Positions {
		if !p.ExitAt.IsZero() || p.Kind == "share" || p.Expiry.IsZero() {
			continue
		}
		day, _ := time.ParseInLocation("2006-01-02", scanDay(now), tehran)
		exp, _ := time.ParseInLocation("2006-01-02", scanDay(p.Expiry), tehran)
		days := int(exp.Sub(day).Hours() / 24)
		if days < 0 || days > 7 {
			continue
		}
		bucket := 7
		if days <= 3 {
			bucket = 3
		}
		if days <= 1 {
			bucket = 1
		}
		if days == 0 {
			bucket = 0
		}
		id := fmt.Sprintf("%s:%d", p.ID, bucket)
		if seen[id] || len(d.Reminders) >= 5000 {
			continue
		}
		d.Reminders = append(d.Reminders, ExpiryReminder{id, p.Symbol, p.Book, p.Expiry, now, days, false})
		seen[id] = true
		changed = true
	}
	if changed {
		return l.commit(d)
	}
	return nil
}
func (l *Ledger) deliverReminders(ctx context.Context) error {
	if os.Getenv("TELEGRAM_BOT_TOKEN") == "" || os.Getenv("TELEGRAM_CHAT_ID") == "" {
		return nil
	}
	d := l.snapshot()
	if d.Demo {
		return nil
	}
	for _, x := range d.Reminders {
		if x.Delivered {
			continue
		}
		if e := telegram(ctx, fmt.Sprintf("Expiry reminder (%s): %s, recorded expiry %s Tehran. Verify exchange exercise/settlement deadlines. No order placed.", x.Book, x.Symbol, quoteTime(x.Expiry))); e != nil {
			return e
		}
		l.mu.Lock()
		dd := copyLedger(l.data)
		for i := range dd.Reminders {
			if dd.Reminders[i].ID == x.ID {
				dd.Reminders[i].Delivered = true
			}
		}
		e := l.commit(dd)
		l.mu.Unlock()
		if e != nil {
			return e
		}
	}
	return nil
}
