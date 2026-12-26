//go:build osintegration && (darwin || linux)

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestInstallExperience runs what a new user runs: the installer as an ordinary
// account, one edited route, and the first wildcard request. It measures each step.
// Archives are local, so the download itself is not part of these timings.
func TestInstallExperience(t *testing.T) {
	requireDisposable(t)
	assets, script, owner := os.Getenv("RAYMOND_ARCHIVE_DIR"), os.Getenv("RAYMOND_INSTALL_SCRIPT"), os.Getenv("RAYMOND_TEST_USER")
	account, e := user.Lookup(owner)
	if e != nil || account.Uid == "0" {
		t.Fatal("ordinary acceptance user required", e)
	}
	b, e := os.ReadFile(filepath.Join(assets, "metadata.json"))
	if e != nil {
		t.Fatal(e)
	}
	var metadata struct {
		Version string `json:"version"`
	}
	if e = json.Unmarshal(b, &metadata); e != nil {
		t.Fatal(e)
	}
	bin := filepath.Join(account.HomeDir, ".local", "bin")
	binary := filepath.Join(bin, "raymond")
	private := filepath.Join(account.HomeDir, ".raymond")
	for _, path := range []string{binary, private, "/var/lib/raymond/state.json"} {
		if _, e = os.Lstat(path); !os.IsNotExist(e) {
			t.Fatalf("refusing existing %s", path)
		}
	}
	// Only the installing account has access to sudo; nothing here runs it as root.
	asOwner := func(args ...string) []byte {
		t.Helper()
		return must(t, nativePath("sudo"), append([]string{"-H", "-u", owner, "--", nativePath("env"), "PATH=" + bin + ":" + os.Getenv("PATH")}, args...)...)
	}
	if runtime.GOOS == "linux" {
		// Proves the refusal of a foreign resolver first, which needs a binary.
		dir := t.TempDir()
		must(t, nativePath("tar"), "-xzf", filepath.Join(assets, "raymond_"+metadata.Version+"_linux_"+runtime.GOARCH+".tar.gz"), "-C", dir, "--no-same-owner", "raymond")
		probe := filepath.Join(dir, "config.yaml")
		write(t, probe, []byte("version: 1\ndns:\n  zones: [raymond.test]\n"), 0600)
		prepareResolver(t, filepath.Join(dir, "raymond"), probe)
	}
	t.Cleanup(func() {
		if _, e := os.Lstat("/var/lib/raymond/state.json"); e == nil {
			if out, e := command(binary, "uninstall"); e != nil {
				t.Errorf("cleanup: %v\n%s", e, out)
			}
		}
		_ = os.Remove(binary)
		_ = os.RemoveAll(private)
	})
	started := time.Now()
	measure := func(name string, limit time.Duration, f func()) {
		t.Helper()
		begin := time.Now()
		f()
		took := time.Since(begin)
		t.Logf("TIMING %s: %.1fs", name, took.Seconds())
		if took > limit {
			t.Errorf("%s took %s, more than %s", name, took, limit)
		}
	}
	installer := []string{"RAYMOND_ARCHIVE_DIR=" + assets, "RAYMOND_VERSION=" + metadata.Version, nativePath("bash"), script}
	measure("fresh install", time.Minute, func() { t.Logf("%s", asOwner(installer...)) })
	if out := string(asOwner(binary, "status")); !strings.Contains(out, "running=true") {
		t.Fatal(out)
	}

	backend := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Host) }))
	if backend.Listener, e = net.Listen("tcp4", "127.0.0.1:0"); e != nil {
		t.Fatal(e)
	}
	backend.Start()
	defer backend.Close()
	config := filepath.Join(private, "raymond.yaml")
	c := client()
	defer c.CloseIdleConnections()
	measure("add a wildcard route and open it", time.Minute, func() {
		b, e := os.ReadFile(config)
		if e != nil {
			t.Fatal(e)
		}
		route := "routes:\n  - domain: \"*.app.raymond.test\"\n    target: " + backend.Listener.Addr().String() + "\n"
		edited := strings.Replace(string(b), "routes: []\n", route, 1)
		if edited == string(b) {
			t.Fatal("default configuration has no empty route list")
		}
		// Truncating keeps the owner's file identity and permissions.
		if e = os.WriteFile(config, []byte(edited), 0600); e != nil {
			t.Fatal(e)
		}
		asOwner(binary, "setup")
		eventually(t, "first wildcard route", func() error {
			response, e := c.Get("http://any.nested.app.raymond.test/")
			if e != nil {
				return e
			}
			defer response.Body.Close()
			body, e := io.ReadAll(response.Body)
			if e != nil || string(body) != "any.nested.app.raymond.test" {
				return fmt.Errorf("unexpected response %q %v", body, e)
			}
			return nil
		})
	})
	total := time.Since(started)
	t.Logf("TIMING nothing installed to first wildcard route: %.1fs", total.Seconds())
	if total > 2*time.Minute {
		t.Errorf("first route took %s", total)
	}
	edited, e := os.ReadFile(config)
	if e != nil {
		t.Fatal(e)
	}
	measure("repeated install", time.Minute, func() { asOwner(installer...) })
	if after, e := os.ReadFile(config); e != nil || string(after) != string(edited) {
		t.Fatal("repeated install changed the configuration", e)
	}
	measure("uninstall", time.Minute, func() { asOwner(binary, "uninstall") })
	if _, e = os.Lstat("/var/lib/raymond/state.json"); !os.IsNotExist(e) {
		t.Fatal("service state remains", e)
	}
	if after, e := os.ReadFile(config); e != nil || string(after) != string(edited) {
		t.Fatal("uninstall changed the configuration", e)
	}
	if _, e = os.Lstat(filepath.Join(private, "control.json")); !os.IsNotExist(e) {
		t.Fatal("owner credential remains", e)
	}
}
