//go:build osintegration && linux

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

// CoreDNS owns port 53 on every address and delegates one zone to Raymond's
// custom port. Needs a disposable guest where nothing else listens on port 53.
func TestCoreDNSCoexistence(t *testing.T) {
	coredns := os.Getenv("RAYMOND_COREDNS")
	if coredns == "" {
		t.Skip("set RAYMOND_COREDNS to a CoreDNS executable in a disposable guest")
	}
	binary := candidate(t)
	dir := t.TempDir()
	corefile := filepath.Join(dir, "Corefile")
	write(t, corefile, []byte(`internal:53 {
  forward . 127.0.0.43:1053
}
test:53 {
  template IN A {
    answer "{{ .Name }} 60 IN A 127.0.0.99"
  }
}
`), 0644)
	path := filepath.Join(dir, "raymond.yaml")
	config := "version: 1\nmain_domain: raymond.internal\ndns:\n  zones: [internal]\n  listen: 127.0.0.43:%d\nroutes:\n  - {domain: '*.apps.internal', target: '127.0.0.1:9001'}\n"
	write(t, path, []byte(fmt.Sprintf(config, 1053)), 0644)
	conflicting := filepath.Join(dir, "conflict.yaml")
	write(t, conflicting, []byte(fmt.Sprintf(config, 53)), 0644)
	a := &apps{connections: map[string]bool{}}
	a.serve(t, 9001)
	run := func(name string, args ...string) *exec.Cmd {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if e := cmd.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			_ = cmd.Wait()
		})
		return cmd
	}
	query := func(name, server string) (string, int, error) {
		q := new(mdns.Msg)
		q.SetQuestion(name, mdns.TypeA)
		r, _, e := (&mdns.Client{Timeout: 2 * time.Second}).Exchange(q, server)
		if e != nil {
			return "", 0, e
		}
		if len(r.Answer) == 0 {
			return "", r.Rcode, nil
		}
		return r.Answer[0].(*mdns.A).A.String(), r.Rcode, nil
	}
	run(coredns, "-conf", corefile)
	eventually(t, "CoreDNS", func() error {
		if ip, _, e := query("app.test.", "127.0.0.1:53"); e != nil || ip != "127.0.0.99" {
			return fmt.Errorf("%s %v", ip, e)
		}
		return nil
	})
	if out, e := command(binary, "doctor", "--config", conflicting); e == nil {
		t.Fatalf("doctor accepted an occupied DNS port: %s", out)
	}
	raymond := run(binary, "serve", "--config", path)
	for name, want := range map[string]string{"raymond.internal.": "127.0.0.42", "deep.one.apps.internal.": "127.0.0.42", "app.test.": "127.0.0.99", "missing.internal.": ""} {
		eventually(t, name, func() error {
			ip, code, e := query(name, "127.0.0.1:53")
			if e != nil || ip != want || (want == "" && code != mdns.RcodeNameError) {
				return fmt.Errorf("got %q rcode %d: %v", ip, code, e)
			}
			return nil
		})
	}
	for host, want := range map[string]int{"raymond.internal": 200, "one.apps.internal": 200, "raymond.test": 404} {
		req, _ := http.NewRequest("GET", "http://127.0.0.42/", nil)
		req.Host = host
		res, e := client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: HTTP %d, want %d", host, res.StatusCode, want)
		}
	}
	// Root is needed only to bind ports 80 and 53.
	status, e := os.ReadFile(fmt.Sprintf("/proc/%d/status", raymond.Process.Pid))
	if e != nil {
		t.Fatal(e)
	}
	if !regexp.MustCompile(`(?m)^Uid:(\s+65534){4}$`).Match(status) || !regexp.MustCompile(`(?m)^CapEff:\s+0+$`).Match(status) {
		t.Errorf("foreground server kept privileges while serving:\n%s", status)
	}
}
