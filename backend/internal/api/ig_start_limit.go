package api

import (
	"slices"
	"sync"
	"time"
)

const (
	igMaxStartsPerWindow = 10
	igStartWindow        = time.Minute
)

type igStartLimiter struct {
	mu     sync.Mutex
	starts []time.Time
}

func (l *igStartLimiter) take(now time.Time) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.starts = slices.DeleteFunc(l.starts, func(at time.Time) bool { return now.Sub(at) >= igStartWindow })
	if len(l.starts) >= igMaxStartsPerWindow {
		return igStartWindow - now.Sub(l.starts[0]), false
	}
	l.starts = append(l.starts, now)
	return 0, true
}

func (l *igStartLimiter) undo(at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := slices.Index(l.starts, at); i >= 0 {
		l.starts = slices.Delete(l.starts, i, i+1)
	}
}
