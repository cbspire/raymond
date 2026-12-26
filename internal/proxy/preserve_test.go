package proxy

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cbspire/raymond/internal/config"
	"github.com/cbspire/raymond/internal/router"
)

func rawRequest(t *testing.T, address, request string) string {
	t.Helper()
	c, e := net.DialTimeout("tcp", address, 3*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, e = io.WriteString(c, request); e != nil {
		t.Fatal(e)
	}
	res, e := http.ReadResponse(bufio.NewReader(c), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	b, e := io.ReadAll(res.Body)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// Applications own the interpretation of their query strings. httputil removes
// parameters Go cannot parse unless the original raw query is restored.
func TestRawTargetIsPreserved(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.RequestURI)
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	front := httptest.NewServer(newWithControl(router.New([]config.Route{{Domain: "app.test", Target: u.Host}}), nil))
	defer front.Close()
	for _, target := range []string{"/a?x=1;y=2", "/a?bad=%zz&ok=1", "/a?", "/a%2Fb//c?q=a+b%20c&&x", "/?=&=;"} {
		got := rawRequest(t, front.Listener.Addr().String(), "GET "+target+" HTTP/1.1\r\nHost: app.test\r\nConnection: close\r\n\r\n")
		if got != target {
			t.Errorf("target %q reached the application as %q", target, got)
		}
	}
}

func TestEveryForgedForwardingHeaderIsRemoved(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, values := range r.Header {
			for _, value := range values {
				_, _ = io.WriteString(w, name+"="+value+"\n")
			}
		}
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	front := httptest.NewServer(newWithControl(router.New([]config.Route{{Domain: "app.test", Target: u.Host}}), nil))
	defer front.Close()
	forged := ""
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port", "X-Forwarded-Prefix", "X-Forwarded-Server", "X-Forwarded-Ssl", "X-Real-Ip", "X_Forwarded_For", "X_Forwarded_Host", "X-Forwarded_Proto", "X_Real_IP", "X_Raymond_Session"} {
		forged += name + ": forged\r\n"
	}
	got := rawRequest(t, front.Listener.Addr().String(), "GET / HTTP/1.1\r\nHost: app.test\r\nX-Application: kept\r\n"+forged+"Connection: close\r\n\r\n")
	if strings.Contains(got, "forged") {
		t.Errorf("forged forwarding metadata reached the application:\n%s", got)
	}
	for _, want := range []string{"X-Forwarded-For=127.0.0.1\n", "X-Forwarded-Host=app.test\n", "X-Forwarded-Proto=http\n", "X-Application=kept\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
