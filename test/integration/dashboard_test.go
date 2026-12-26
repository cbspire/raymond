package integration

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cbspire/raymond/internal/config"
	"github.com/cbspire/raymond/internal/server"
	mdns "github.com/miekg/dns"
)

func TestGeneratedConfigServesDashboard(t *testing.T) {
	testDashboard(t, "raymond.test", "raymond.test")
}

func TestConfiguredInternalDashboard(t *testing.T) {
	testDashboard(t, "raymond.internal", "internal")
}

func testDashboard(t *testing.T, host, zone string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SUDO_UID", "")
	p, _, e := config.InitUser()
	if e != nil {
		t.Fatal(e)
	}
	if host != "raymond.test" {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		document := strings.Replace(string(data), "zones: [raymond.test]", "zones: ["+zone+"]", 1)
		document += "\nmain_domain: " + host + "\n"
		if err := os.WriteFile(p, []byte(document), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, e := config.Load(p)
	if e != nil {
		t.Fatal(e)
	}
	fixtureListeners(t, &c)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, c, nil) }()
	defer func() {
		cancel()
		select {
		case e := <-done:
			if e != nil {
				t.Error(e)
			}
		case <-time.After(12 * time.Second):
			t.Error("shutdown timed out")
		}
	}()
	q := new(mdns.Msg)
	q.SetQuestion(host+".", mdns.TypeA)
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, _, e := (&mdns.Client{Timeout: 100 * time.Millisecond}).Exchange(q, c.DNS.Listen)
		if e == nil && len(r.Answer) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("dashboard DNS did not become ready: %v", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	r, e := http.NewRequest("GET", "http://"+c.Proxy.Listen+"/", nil)
	if e != nil {
		t.Fatal(e)
	}
	r.Host = host
	response, e := client.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer response.Body.Close()
	body, e := io.ReadAll(response.Body)
	if e != nil || response.StatusCode != 200 || !strings.Contains(string(body), `id="root"`) || !strings.Contains(string(body), "/dashboard.js") {
		t.Fatalf("dashboard response: HTTP %d, %v, %s", response.StatusCode, e, body)
	}

	for _, asset := range []struct{ path, mime string }{{"/dashboard.js", "text/javascript"}, {"/dashboard.css", "text/css"}, {"/theme.js", "text/javascript"}} {
		request, e := http.NewRequest("GET", "http://"+c.Proxy.Listen+asset.path, nil)
		if e != nil {
			t.Fatal(e)
		}
		request.Host = host
		response, e := client.Do(request)
		if e != nil {
			t.Fatal(e)
		}
		payload, e := io.ReadAll(response.Body)
		response.Body.Close()
		if e != nil || response.StatusCode != http.StatusOK || len(payload) == 0 || !strings.HasPrefix(response.Header.Get("Content-Type"), asset.mime) {
			t.Fatalf("dashboard asset %s failed", asset.path)
		}
	}
}
