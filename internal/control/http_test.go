package control

import (
	"context"
	"encoding/json"
	"github.com/cbspire/raymond/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stubBackend struct{ calls, states int }

func (s *stubBackend) ActiveConfig() (config.Config, error) { return config.Config{}, nil }
func (s *stubBackend) State(context.Context) (State, error) {
	s.states++
	return State{Version: "test"}, nil
}
func (s *stubBackend) Submit(context.Context, Request) (Operation, error) {
	s.calls++
	return Operation{ID: "test", Status: "queued"}, nil
}
func (s *stubBackend) GetOperation(string) (Operation, error)                   { return Operation{}, nil }
func (s *stubBackend) Logs(context.Context, http.ResponseWriter, *http.Request) {}
func TestBrowserBoundary(t *testing.T) {
	a, e := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	if e != nil {
		t.Fatal(e)
	}
	launch, _ := a.Launch()
	session, csrf, e := a.Exchange(launch)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.Exchange(launch); e == nil {
		t.Fatal("launch token reused")
	}
	b := &stubBackend{}
	h := Handler(b, a, "owner", "proxy")
	for _, tc := range []struct {
		name, host, origin, csrf, session, auth string
		status                                  int
	}{
		{"allowed", "raymond.test", Origin, csrf, session, "proxy", 202},
		{"no session", "raymond.test", Origin, csrf, "", "proxy", 401},
		{"csrf", "raymond.test", Origin, "bad", session, "proxy", 403},
		{"site", "raymond.test", "http://app.raymond.test", csrf, session, "proxy", 403},
		{"host", "app.raymond.test", Origin, csrf, session, "proxy", 403},
		{"no origin", "raymond.test", "", csrf, session, "proxy", 403},
		{"no broker credential", "raymond.test", Origin, csrf, session, "bad", 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://"+tc.host+Prefix+"operations", strings.NewReader(`{"action":"restart"}`))
			r.Header.Set("Authorization", "Bearer "+tc.auth)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-Raymond-CSRF", tc.csrf)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set(SessionHeader, tc.session)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
	if b.calls != 1 {
		t.Fatal("unauthorized operation executed")
	}
	saved, e := NewAuth(a.path)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := saved.Session(session); !ok {
		t.Fatal("session lost on restart")
	}
}
func TestBrowserCannotMintLaunch(t *testing.T) {
	a, _ := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	h := Handler(&stubBackend{}, a, "owner", "proxy")
	r := httptest.NewRequest("POST", Origin+Prefix+"launch", nil)
	r.Header.Set("Authorization", "Bearer proxy")
	r.Header.Set("Origin", Origin)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestOperationRequestBoundary(t *testing.T) {
	a, e := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	if e != nil {
		t.Fatal(e)
	}
	b := &stubBackend{}
	h := Handler(b, a, "owner", "proxy")
	for _, body := range []string{
		`{"action":"exec"}`, `{"action":"restart","path":"/etc/passwd"}`,
		`{"action":"update","version":"https://attacker.invalid/payload"}`,
		`{"action":"restart","revision":"unexpected"}`, `{"action":"save"}`,
		`{"action":"restart"} {"action":"stop"}`,
	} {
		r := httptest.NewRequest("POST", "http://control"+Prefix+"operations", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer owner")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("accepted %s: %d", body, w.Code)
		}
	}
	if b.calls != 0 {
		t.Fatal("invalid request reached backend")
	}
}

func TestBrowserSessionUsesExplicitHeader(t *testing.T) {
	auth, err := NewAuth(filepath.Join(t.TempDir(), "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	launch, err := auth.Launch()
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(&stubBackend{}, auth, "owner", "proxy")
	request := httptest.NewRequest("POST", Origin+Prefix+"session", strings.NewReader(`{"token":"`+launch+`"}`))
	request.Header.Set("Authorization", "Bearer proxy")
	request.Header.Set("Origin", Origin)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var session map[string]string
	if err = json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	if response.Code != 200 || response.Header().Get("Set-Cookie") != "" || session["session"] == "" || session["csrf"] == "" {
		t.Fatal("browser exchange must return a header session without cookies")
	}
	for _, test := range []struct {
		name    string
		headers http.Header
		status  int
	}{
		{"header", http.Header{"X-Raymond-Session": {session["session"]}}, 200},
		{"duplicate", http.Header{"X-Raymond-Session": {session["session"], session["session"]}}, 401},
		{"cookie only", http.Header{"Cookie": {"raymond_session=" + session["session"]}}, 401},
		{"cookie ambiguity", http.Header{"Cookie": {"raymond_session=" + session["session"] + "; raymond_session=other"}}, 401},
		{"missing", http.Header{}, 401},
		{"invalid", http.Header{"X-Raymond-Session": {"invalid"}}, 401},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", Origin+Prefix+"state", nil)
			request.Header = test.headers
			request.Header.Set("Authorization", "Bearer proxy")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status %d, expected %d", response.Code, test.status)
			}
		})
	}
}

func TestHeaderSessionMigrationRevokesLegacyCookies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	legacy := map[string]any{"sessions": map[string]any{hash("legacy-cookie"): session{CSRF: "old-csrf", Expires: time.Now().Add(time.Hour)}}, "launches": map[string]time.Time{hash("legacy-launch"): time.Now().Add(time.Minute)}}
	if err := AtomicJSON(path, legacy); err != nil {
		t.Fatal(err)
	}
	auth, err := NewAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := auth.Session("legacy-cookie"); ok {
		t.Fatal("legacy cookie remained a valid header capability")
	}
	if _, _, err := auth.Exchange("legacy-launch"); err == nil {
		t.Fatal("legacy launch survived authentication migration")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "old-csrf") || strings.Contains(string(data), hash("legacy-cookie")) {
		t.Fatal("legacy session survived on disk")
	}
	reopened, err := NewAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	token, err := reopened.Launch()
	if err != nil {
		t.Fatal(err)
	}
	capability, _, err := reopened.Exchange(token)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := NewAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := persisted.Session(capability); !ok {
		t.Fatal("header capability was lost on restart")
	}
}

type configuredBackend struct {
	stubBackend
	config config.Config
}

func (b *configuredBackend) ActiveConfig() (config.Config, error) { return b.config, nil }

// State starts a dropped-UID helper; unauthenticated callers must not trigger it.
func TestUnauthenticatedRequestsDoNotReadState(t *testing.T) {
	a, err := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := &stubBackend{}
	h := Handler(b, a, "owner", "proxy")
	for _, host := range []string{"raymond.test", "attacker.test"} {
		r := httptest.NewRequest("GET", "http://"+host+Prefix+"state", nil)
		r.Header.Set("Authorization", "Bearer proxy")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 && w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	if b.states != 0 {
		t.Fatal("unauthenticated request read manager state")
	}
}
func TestConfiguredDashboardBrowserBoundary(t *testing.T) {
	c, err := config.Decode(strings.NewReader("version: 1\nmain_domain: raymond.internal\ndns:\n  zones: [internal]\nproxy:\n  listen: 127.0.0.42:8080\n"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	launch, _ := a.Launch()
	session, csrf, err := a.Exchange(launch)
	if err != nil {
		t.Fatal(err)
	}
	b := &configuredBackend{config: c}
	h := Handler(b, a, "owner", "proxy")
	for _, tc := range []struct {
		host, origin string
		want         int
	}{
		{"raymond.internal:8080", "http://raymond.internal:8080", 202},
		{"raymond.test", Origin, 403},
		{"raymond.internal", "http://raymond.internal", 403},
		{"raymond.internal:8080", Origin, 403},
		{"child.raymond.internal:8080", "http://child.raymond.internal:8080", 403},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+Prefix+"operations", strings.NewReader(`{"action":"restart"}`))
		req.Header.Set("Authorization", "Bearer proxy")
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(SessionHeader, session)
		req.Header.Set("X-Raymond-CSRF", csrf)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("host=%s origin=%s: %d %s", tc.host, tc.origin, w.Code, w.Body.String())
		}
	}
	if b.calls != 1 {
		t.Fatalf("unexpected operations: %d", b.calls)
	}
}

type blockingBackend struct {
	stubBackend
	entered, release chan struct{}
}

func (b *blockingBackend) ActiveConfig() (config.Config, error) {
	b.entered <- struct{}{}
	<-b.release
	return config.Config{}, nil
}

func TestBrowserRequestsAreBounded(t *testing.T) {
	a, e := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	if e != nil {
		t.Fatal(e)
	}
	b := &blockingBackend{entered: make(chan struct{}, maxBrowserRequests+1), release: make(chan struct{})}
	h := Handler(b, a, "owner", "proxy")
	call := func(credential string) int {
		r := httptest.NewRequest("GET", "http://raymond.test"+Prefix+"state", nil)
		r.Header.Set("Authorization", "Bearer "+credential)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	done := make(chan int, maxBrowserRequests)
	for range maxBrowserRequests {
		go func() { done <- call("proxy") }()
	}
	for range maxBrowserRequests {
		<-b.entered
	}
	if got := call("proxy"); got != 503 {
		t.Fatalf("unbounded browser request: %d", got)
	}
	if got := call("owner"); got != 200 {
		t.Fatalf("browser load blocked the owner: %d", got)
	}
	close(b.release)
	for range maxBrowserRequests {
		if got := <-done; got != 401 {
			t.Fatal(got)
		}
	}
}

func TestStopEndsDashboardSessions(t *testing.T) {
	a, e := NewAuth(filepath.Join(t.TempDir(), "auth.json"))
	if e != nil {
		t.Fatal(e)
	}
	h := Handler(&stubBackend{}, a, "owner", "proxy")
	for _, tc := range []struct {
		action string
		alive  bool
	}{{"restart", true}, {"stop", false}} {
		launch, e := a.Launch()
		if e != nil {
			t.Fatal(e)
		}
		session, _, e := a.Exchange(launch)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "http://control"+Prefix+"operations", strings.NewReader(`{"action":"`+tc.action+`"}`))
		r.Header.Set("Authorization", "Bearer owner")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if _, alive := a.Session(session); w.Code != 202 || alive != tc.alive {
			t.Fatalf("%s: status %d, session alive %v", tc.action, w.Code, alive)
		}
	}
}
