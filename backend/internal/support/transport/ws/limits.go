package supportws

import (
	"slices"
	"sync"
	"time"
)

// Per-user limits of one API replica.
const (
	maxConnections = 5
	maxMessages    = 10
	maxCommands    = 30
	limitWindow    = 10 * time.Second
)

type usage struct {
	connections int
	messages    []time.Time
	commands    []time.Time
}

type limits struct {
	mu    sync.Mutex
	users map[string]*usage
	now   func() time.Time
}

func newLimits() *limits {
	return &limits{users: map[string]*usage{}, now: time.Now}
}

func (l *limits) connect(userID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	u := l.user(userID)
	if u.connections >= maxConnections {
		return false
	}
	u.connections++
	return true
}

// disconnect keeps the counters while they are fresh, so reconnecting does not reset the rate limit.
func (l *limits) disconnect(userID string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.user(userID).connections--
	for id, u := range l.users {
		u.commands = l.fresh(u.commands)
		if u.connections == 0 && len(u.commands) == 0 {
			delete(l.users, id)
		}
	}
}

func (l *limits) allow(userID string, message bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	u := l.user(userID)
	u.commands, u.messages = l.fresh(u.commands), l.fresh(u.messages)
	if len(u.commands) >= maxCommands || (message && len(u.messages) >= maxMessages) {
		return false
	}

	u.commands = append(u.commands, l.now())
	if message {
		u.messages = append(u.messages, l.now())
	}
	return true
}

func (l *limits) user(userID string) *usage {
	u, ok := l.users[userID]
	if !ok {
		u = &usage{}
		l.users[userID] = u
	}
	return u
}

// fresh drops the moments older than the window.
func (l *limits) fresh(moments []time.Time) []time.Time {
	cutoff := l.now().Add(-limitWindow)
	return slices.DeleteFunc(moments, func(at time.Time) bool { return !at.After(cutoff) })
}
