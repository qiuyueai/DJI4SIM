package cloud

import (
	"net"
	"net/http"
	"sync"
	"time"
)

const sessionCookieName = "djhub_cloud_session"

type adminSession struct {
	ID       string
	Username string
	CSRF     string
	Expires  time.Time
}

type sessionManager struct {
	mu       sync.Mutex
	ttl      time.Duration
	sessions map[string]adminSession
}

func newSessionManager(ttl time.Duration) *sessionManager {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &sessionManager{ttl: ttl, sessions: make(map[string]adminSession)}
}

func (m *sessionManager) create(username string, now time.Time) (adminSession, error) {
	id, err := randomHex(32)
	if err != nil {
		return adminSession{}, err
	}
	csrf, err := randomHex(24)
	if err != nil {
		return adminSession{}, err
	}
	session := adminSession{
		ID:       id,
		Username: username,
		CSRF:     csrf,
		Expires:  now.Add(m.ttl),
	}
	m.mu.Lock()
	m.sessions[id] = session
	for key, item := range m.sessions {
		if !item.Expires.After(now) {
			delete(m.sessions, key)
		}
	}
	m.mu.Unlock()
	return session, nil
}

func (m *sessionManager) get(id string, now time.Time) (adminSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[id]
	if !ok {
		return adminSession{}, false
	}
	if !session.Expires.After(now) {
		delete(m.sessions, id)
		return adminSession{}, false
	}
	return session, true
}

func (m *sessionManager) delete(id string) {
	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]loginAttempt
}

type loginAttempt struct {
	Count       int
	WindowStart time.Time
}

const (
	loginWindow      = 5 * time.Minute
	loginMaxFailures = 8
)

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string]loginAttempt)}
}

func (l *loginLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	attempt, ok := l.attempts[key]
	if !ok {
		return true
	}
	if now.Sub(attempt.WindowStart) > loginWindow {
		delete(l.attempts, key)
		return true
	}
	return attempt.Count < loginMaxFailures
}

func (l *loginLimiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	attempt := l.attempts[key]
	if attempt.WindowStart.IsZero() || now.Sub(attempt.WindowStart) > loginWindow {
		attempt = loginAttempt{WindowStart: now}
	}
	attempt.Count++
	l.attempts[key] = attempt
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.attempts, key)
	l.mu.Unlock()
}

func requestIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
