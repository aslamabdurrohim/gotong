package service

import "sync"

// turnLock makes agent turns in one channel or thread wait for each other
// (and a coding task's git work wait for them). It counts its users, so a
// lock nobody holds or waits for leaves Service.locks: the map doesn't grow
// with every thread that ever got a reply.
type turnLock struct {
	sync.Mutex
	users int // turns and task changes holding or waiting for it (guarded by Service.mu)
}

// takeTurnLock returns key's lock and counts one more user. s.mu must be
// held. Every take needs a dropTurnLock.
func (s *Service) takeTurnLock(key string) *turnLock {
	l := s.locks[key]
	if l == nil {
		l = &turnLock{}
		s.locks[key] = l
	}
	l.users++
	return l
}

// dropTurnLock gives up one use of key's lock (after unlocking it); the
// last user removes it from the map.
func (s *Service) dropTurnLock(key string, l *turnLock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l.users--
	if l.users <= 0 && s.locks[key] == l {
		delete(s.locks, key)
	}
}
