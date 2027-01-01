package service

import "testing"

// A turn lock leaves the map when its last user is done, and stays while
// someone still holds or waits for it.
func TestTurnLock_LeavesMapWhenUnused(t *testing.T) {
	s := &Service{locks: map[string]*turnLock{}}
	s.mu.Lock()
	a := s.takeTurnLock("c/1")
	b := s.takeTurnLock("c/1")
	s.mu.Unlock()
	if a != b {
		t.Fatal("two locks for one thread")
	}
	s.dropTurnLock("c/1", a)
	if s.locks["c/1"] == nil {
		t.Fatal("removed while still in use")
	}
	s.dropTurnLock("c/1", b)
	if len(s.locks) != 0 {
		t.Fatalf("locks left: %v", s.locks)
	}
}
