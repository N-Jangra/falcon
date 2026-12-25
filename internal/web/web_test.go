package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/sirupsen/logrus"
)

type call struct {
	method, path, password string
	header                 bool
}

func do(t *testing.T, base string, c call) (int, string) {
	t.Helper()
	req, err := http.NewRequest(c.method, base+c.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.password != "" {
		req.SetBasicAuth(User, c.password)
	}
	if c.header {
		req.Header.Set(AdminHeader, "1")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func quiet() *logrus.Logger {
	l := logrus.New()
	l.SetOutput(io.Discard)
	return l
}

func TestPasswordAndActions(t *testing.T) {
	hash, err := auth.HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	counts := stats.New()
	conn := counts.Open(stats.Session, "<b>x</b>:1")
	killed := false
	conn.OnKill(func() { killed = true })
	var reloadErr error
	srv := httptest.NewServer(Handler(Options{
		Stats: counts, Dashboard: true, Logger: quiet(),
		Ready:    func(context.Context) error { return nil },
		Password: func() string { return hash },
		Reload:   func() error { return reloadErr },
	}))
	defer srv.Close()
	kill := "/admin/kill/" + strconv.FormatUint(conn.ID, 10)

	for _, path := range []string{"/", "/stats", "/status", "/connections"} {
		if code, _ := do(t, srv.URL, call{"GET", path, "", false}); code != 401 {
			t.Errorf("%s without password: %d", path, code)
		}
		if code, _ := do(t, srv.URL, call{"GET", path, "pw", false}); code != 200 {
			t.Errorf("%s with password: %d", path, code)
		}
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		if code, _ := do(t, srv.URL, call{"GET", path, "", false}); code != 200 {
			t.Errorf("%s: %d", path, code)
		}
	}
	for _, c := range []struct {
		call
		want int
	}{
		{call{"POST", kill, "", true}, 401},
		{call{"POST", kill, "pw", false}, 403}, // as another site's page would
		{call{"GET", kill, "pw", true}, 405},
		{call{"POST", "/admin/kill/999", "pw", true}, 404},
		{call{"POST", "/admin/kill/x", "pw", true}, 404},
		{call{"POST", kill, "pw", true}, 200},
		{call{"POST", "/admin/reload", "pw", true}, 200},
	} {
		if code, body := do(t, srv.URL, c.call); code != c.want {
			t.Errorf("%+v: %d %s", c.call, code, body)
		}
	}
	if !killed {
		t.Error("not killed")
	}
	reloadErr = errors.New("bad file")
	if code, body := do(t, srv.URL, call{"POST", "/admin/reload", "pw", true}); code != 400 || !strings.Contains(body, "bad file") {
		t.Errorf("%d %s", code, body)
	}

	// Guessing is cut off, but someone already signed in carries on.
	for range maxFails {
		do(t, srv.URL, call{"GET", "/stats", "wrong", false})
	}
	if code, _ := do(t, srv.URL, call{"GET", "/stats", "other", false}); code != 429 {
		t.Errorf("guessing: %d", code)
	}
	if code, _ := do(t, srv.URL, call{"GET", "/stats", "pw", false}); code != 200 {
		t.Errorf("signed in: %d", code)
	}
}

func TestWithoutPassword(t *testing.T) {
	srv := httptest.NewServer(Handler(Options{
		Stats: stats.New(), Logger: quiet(),
		Ready: func(context.Context) error { return errors.New("down") },
	}))
	defer srv.Close()
	for path, want := range map[string]int{"/stats": 200, "/readyz": 503, "/": 404} {
		if code, _ := do(t, srv.URL, call{"GET", path, "", false}); code != want {
			t.Errorf("%s: %d", path, code)
		}
	}
	if code, _ := do(t, srv.URL, call{"POST", "/admin/reload", "", true}); code != 403 {
		t.Errorf("admin without a password: %d", code)
	}
	res, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Error("no content security policy")
	}
}

func TestNoReload(t *testing.T) {
	hash, _ := auth.HashPassword("pw")
	srv := httptest.NewServer(Handler(Options{Stats: stats.New(), Logger: quiet(), Password: func() string { return hash }}))
	defer srv.Close()
	if code, _ := do(t, srv.URL, call{"POST", "/admin/reload", "pw", true}); code != 501 {
		t.Errorf("%d", code)
	}
}

func TestStartAndStop(t *testing.T) {
	stop, err := Start("127.0.0.1:0", http.NotFoundHandler(), quiet())
	if err != nil {
		t.Fatal(err)
	}
	stop()
	stop, err = Start("0.0.0.0:0", http.NotFoundHandler(), quiet())
	if err != nil {
		t.Fatal(err)
	}
	stop()
	if _, err := Start("nonsense", nil, quiet()); err == nil {
		t.Fatal("bad address accepted")
	}
}
