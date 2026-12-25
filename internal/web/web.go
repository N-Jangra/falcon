// Package web serves the health pages, statistics, dashboard and admin actions.
package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
)

//go:embed dashboard.html
var page []byte

// User is the name to sign in with.
const User = "admin"

// AdminHeader must be on every admin request. A page on another site cannot
// send it, so a signed-in browser cannot be made to act by one.
const AdminHeader = "X-Falcon-Admin"

// Options says what to serve.
type Options struct {
	Stats     *stats.Collector
	Ready     func(context.Context) error
	Password  func() string // bcrypt hash; "" leaves statistics open, without admin actions
	Dashboard bool
	Reload    func() error
	Logger    *logrus.Logger
}

type site struct {
	Options

	mu       sync.Mutex
	verified [32]byte // the last password that passed, so bcrypt runs once
	hash     string   // the hash it passed against
	fails    int
	since    time.Time
}

// How many wrong passwords a minute are looked at.
const maxFails = 10

func (s *site) signedIn(r *http.Request) (ok, throttled bool) {
	user, password, given := r.BasicAuth()
	if !given || user != User {
		return false, false
	}
	hash := s.Password()
	sum := sha256.Sum256([]byte(password))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hash == hash && subtle.ConstantTimeCompare(sum[:], s.verified[:]) == 1 {
		return true, false
	}
	if time.Since(s.since) >= time.Minute {
		s.fails, s.since = 0, time.Now()
	}
	if s.fails >= maxFails {
		return false, true
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		s.fails++
		s.Logger.WithField("remote", r.RemoteAddr).Warn("wrong admin password")
		return false, false
	}
	s.verified, s.hash = sum, hash
	return true, false
}

// private asks for the password, if one is set.
func (s *site) private(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Password() != "" {
			ok, throttled := s.signedIn(r)
			if throttled {
				http.Error(w, "too many wrong passwords", http.StatusTooManyRequests)
				return
			}
			if !ok {
				w.Header().Set("WWW-Authenticate", `Basic realm="falcon", charset="UTF-8"`)
				http.Error(w, "sign in", http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}

// admin guards an action: there must be a password, and the header.
func (s *site) admin(next http.HandlerFunc) http.HandlerFunc {
	return s.private(func(w http.ResponseWriter, r *http.Request) {
		if s.Password() == "" {
			http.Error(w, "set status.password_hash to allow this", http.StatusForbidden)
			return
		}
		if r.Header.Get(AdminHeader) == "" {
			http.Error(w, "missing "+AdminHeader, http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// Status is what /status returns.
type Status struct {
	Ready         bool    `json:"ready"`
	UptimeSeconds float64 `json:"uptime_seconds"`
	Admin         bool    `json:"admin"` // whether admin actions are possible
}

func (s *site) ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.Ready(ctx)
}

// Handler returns the pages.
func Handler(o Options) http.Handler {
	if o.Password == nil {
		o.Password = func() string { return "" }
	}
	s := &site{Options: o}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.ready(r.Context()); err != nil {
			// The reason may name internal hosts; it goes to the log only.
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /status", s.private(func(w http.ResponseWriter, r *http.Request) {
		reply(w, Status{
			Ready:         s.ready(r.Context()) == nil,
			UptimeSeconds: s.Stats.Snapshot().UptimeSeconds,
			Admin:         s.Password() != "",
		})
	}))
	mux.HandleFunc("GET /stats", s.private(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, s.Stats.Snapshot())
	}))
	mux.HandleFunc("GET /connections", s.private(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, s.Stats.Snapshot().Connections)
	}))
	mux.HandleFunc("POST /admin/kill/{id}", s.admin(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
		if err != nil || !s.Stats.Kill(id) {
			http.Error(w, "no such connection", http.StatusNotFound)
			return
		}
		s.Logger.WithField("id", id).Warn("connection closed by the administrator")
		_, _ = w.Write([]byte("closed\n"))
	}))
	mux.HandleFunc("POST /admin/reload", s.admin(func(w http.ResponseWriter, _ *http.Request) {
		if s.Reload == nil {
			http.Error(w, "reload is not available", http.StatusNotImplemented)
			return
		}
		if err := s.Reload(); err != nil {
			s.Logger.WithError(err).Warn("reload failed; the old settings stay")
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte("reloaded\n"))
	}))
	if o.Dashboard {
		mux.HandleFunc("GET /{$}", s.private(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(page)
		}))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// Start serves handler on addr until stop is called.
func Start(addr string, handler http.Handler, logger *logrus.Logger) (stop func(), err error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() {
		logger.Warn("status pages have no password and are open to other machines")
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() { _ = server.Serve(ln) }()
	logger.Infof("status pages on http://%s", ln.Addr())
	return func() { _ = server.Close() }, nil
}
