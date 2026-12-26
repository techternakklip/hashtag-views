package api

import (
	"slices"
	"sync"
	"time"
)

// At most igMaxStartsPerWindow Instagram runs may be started in any
// igStartWindow, counted for every client together: there is one dummy
// account behind them.
const (
	igMaxStartsPerWindow = 10
	igStartWindow        = time.Minute
)

type igStartLimiter struct {
	mu     sync.Mutex
	starts []time.Time
}

// take counts a start at now. When the window is full it counts nothing and
// says how long until the oldest start leaves the window.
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

// undo takes back a start that did not create a run.
func (l *igStartLimiter) undo(at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := slices.Index(l.starts, at); i >= 0 {
		l.starts = slices.Delete(l.starts, i, i+1)
	}
}
