package server

import (
	"sync"
	"time"
)

type sessionEntry struct {
	subject   string
	expiresAt time.Time
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]sessionEntry
	ttl      time.Duration
}

func newSessionStore(ttl time.Duration) *sessionStore {
	return &sessionStore{sessions: make(map[string]sessionEntry), ttl: ttl}
}

func (s *sessionStore) put(session, subject string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[session] = sessionEntry{subject: subject, expiresAt: time.Now().Add(s.ttl)}
}

func (s *sessionStore) delete(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, session)
}

func (s *sessionStore) valid(session string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.sessions[session]
	if !ok {
		return false
	}
	if time.Now().After(entry.expiresAt) {
		delete(s.sessions, session)
		return false
	}
	return true
}
