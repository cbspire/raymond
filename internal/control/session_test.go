package control

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Every `raymond dashboard` creates a tab session. Reaching the bound must retire
// the oldest session instead of locking the owner out until sessions expire.
func TestSessionBoundRetiresOldest(t *testing.T) {
	a, e := NewAuth(filepath.Join(t.TempDir(), "sessions.json"))
	if e != nil {
		t.Fatal(e)
	}
	first, last := "", ""
	for i := 0; i < 70; i++ {
		launch, e := a.Launch()
		if e != nil {
			t.Fatal(e)
		}
		session, _, e := a.Exchange(launch)
		if e != nil {
			t.Fatalf("exchange %d: %v", i, e)
		}
		if first == "" {
			first = session
		}
		last = session
	}
	if _, ok := a.Session(first); ok {
		t.Fatal("oldest session survived the bound")
	}
	if _, ok := a.Session(last); !ok {
		t.Fatal("newest session was retired")
	}
	if len(a.data.Sessions) > 64 {
		t.Fatal("unbounded sessions")
	}
}

type idleLogs struct{ Backend }

func (idleLogs) Logs(ctx context.Context, w http.ResponseWriter, _ *http.Request) {
	_ = http.NewResponseController(w).Flush()
	select {
	case <-ctx.Done():
		_, _ = io.WriteString(w, "canceled")
	case <-time.After(1500 * time.Millisecond):
		_, _ = io.WriteString(w, "alive")
	}
}

// An idle live-log stream must outlive the request read deadline.
func TestIdleStreamOutlivesReadTimeout(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "ray-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s")
	l, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	s := UnixServer(Handler(idleLogs{}, nil, "owner", "proxy"), "owner", os.Getuid())
	s.ReadTimeout = 300 * time.Millisecond
	defer s.Close()
	go func() { _ = s.Serve(l) }()
	c := NewClient(socket, "owner")
	req, _ := http.NewRequest("GET", "http://control"+Prefix+"logs", nil)
	req.Header.Set("Authorization", "Bearer owner")
	res, e := c.HTTP.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if string(b) != "alive" {
		t.Fatalf("idle stream ended early: %q", b)
	}
}

func TestSessionRevocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	a, e := NewAuth(path)
	if e != nil {
		t.Fatal(e)
	}
	open := func() (string, string) {
		t.Helper()
		launch, e := a.Launch()
		if e != nil {
			t.Fatal(e)
		}
		session, csrf, e := a.Exchange(launch)
		if e != nil {
			t.Fatal(e)
		}
		return session, csrf
	}
	h := Handler(&stubBackend{}, a, "owner", "proxy")
	call := func(token, session, csrf string) int {
		r := httptest.NewRequest("DELETE", Origin+Prefix+"session", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		if token == "proxy" {
			r.Header.Set("Origin", Origin)
			r.Header.Set(SessionHeader, session)
			r.Header.Set("X-Raymond-CSRF", csrf)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	one, oneCSRF := open()
	two, twoCSRF := open()
	if code := call("proxy", one, twoCSRF); code != 403 {
		t.Fatal("revocation without this session's CSRF token", code)
	}
	if code := call("proxy", one, oneCSRF); code != 200 {
		t.Fatal(code)
	}
	if _, ok := a.Session(one); ok {
		t.Fatal("revoked session remains valid")
	}
	if _, ok := a.Session(two); !ok {
		t.Fatal("a browser revoked another session")
	}
	launch, e := a.Launch()
	if e != nil {
		t.Fatal(e)
	}
	if code := call("owner", "", ""); code != 200 {
		t.Fatal(code)
	}
	saved, e := NewAuth(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := saved.Session(two); ok {
		t.Fatal("owner revocation is not durable")
	}
	if _, _, e = saved.Exchange(launch); e == nil {
		t.Fatal("pending launch survived owner revocation")
	}
}
