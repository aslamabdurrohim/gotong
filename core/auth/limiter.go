package auth

import (
	"sync"
	"time"
)

// Limiter slows down guessing. Each key (a username, an IP address) gets a
// few free wrong tries; after that it must wait before the next try, twice
// as long each time, up to LockFor. A key with no wrong try for ForgetAfter
// starts fresh. A right try clears its key.
type Limiter struct {
	Free        int           // wrong tries before waits start
	LockFor     time.Duration // the longest wait
	ForgetAfter time.Duration
	Now         func() time.Time // nil = time.Now

	mu   sync.Mutex
	keys map[string]*tries
}

type tries struct {
	n     int
	last  time.Time
	until time.Time // no try before this
}

// NewLimiter returns the sign-in limiter: 5 free tries, waits up to 15
// minutes, forgotten after 15 minutes.
func NewLimiter() *Limiter {
	return &Limiter{Free: 5, LockFor: 15 * time.Minute, ForgetAfter: 15 * time.Minute}
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Wait returns how long the keys must wait before the next try (0 = try now).
func (l *Limiter) Wait(keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var longest time.Duration
	for _, k := range keys {
		t := l.get(k, now)
		if t != nil && t.until.After(now) {
			if w := t.until.Sub(now); w > longest {
				longest = w
			}
		}
	}
	return longest
}

// get returns the key's tries, dropping them when they are old. Caller
// holds l.mu.
func (l *Limiter) get(k string, now time.Time) *tries {
	t := l.keys[k]
	if t != nil && now.Sub(t.last) > l.ForgetAfter && !t.until.After(now) {
		delete(l.keys, k)
		return nil
	}
	return t
}

// Fail counts a wrong try for each key and returns the wait it earned.
func (l *Limiter) Fail(keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.keys == nil {
		l.keys = map[string]*tries{}
	}
	now := l.now()
	var longest time.Duration
	for _, k := range keys {
		t := l.get(k, now)
		if t == nil {
			t = &tries{}
			l.keys[k] = t
		}
		t.n++
		t.last = now
		if over := t.n - l.Free; over > 0 {
			wait := time.Second << min(over-1, 20)
			if wait > l.LockFor {
				wait = l.LockFor
			}
			t.until = now.Add(wait)
			if wait > longest {
				longest = wait
			}
		}
		l.trim(now)
	}
	return longest
}

// Locked reports whether the key is at the longest wait (the person is told).
func (l *Limiter) Locked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.keys[key]
	return t != nil && t.until.Sub(t.last) >= l.LockFor && t.until.After(l.now())
}

// OK clears the keys after a right try.
func (l *Limiter) OK(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.keys, k)
	}
}

// trim keeps the map small when many addresses try: old keys go. Caller
// holds l.mu.
func (l *Limiter) trim(now time.Time) {
	if len(l.keys) < 10_000 {
		return
	}
	for k := range l.keys {
		l.get(k, now)
	}
}
