//go:build osintegration && (darwin || linux)

package acceptance

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/cbspire/raymond/internal/config"
	"go.yaml.in/yaml/v3"
)

// Hosted runners can own a search domain such as ec2.internal. Raymond correctly
// refuses to overlap it, so the second fixture zone must not be a bare "internal".
const secondZone = "raymond-acceptance.internal"

// The daemon has already dropped root, so this proves rotation needs no privilege.
func checkLogRotation(t *testing.T, c *http.Client) {
	t.Helper()
	const path = "/var/log/raymond.log"
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.WriteString(strings.Repeat("rotation filler line\n", (11<<20)/21))
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	eventually(t, "log rotation", func() error {
		if e := fetch(c, "first.install0.web.test", 0); e != nil {
			return e
		}
		active, e := os.Stat(path)
		if e != nil {
			return e
		}
		backup, e := os.Lstat(path + ".1")
		if e != nil {
			return e
		}
		if active.Size() > 1<<20 || backup.Size() == 0 || backup.Size() > 10<<20 || backup.Mode() != 0640 {
			return fmt.Errorf("active %d, backup %d %v", active.Size(), backup.Size(), backup.Mode())
		}
		return nil
	})
	eventually(t, "logging after rotation", func() error {
		if e := fetch(c, "first.install0.web.test", 0); e != nil {
			return e
		}
		b, e := os.ReadFile(path)
		if e != nil || !strings.Contains(string(b), "host=first.install0.web.test") {
			return fmt.Errorf("no request after rotation: %v", e)
		}
		return nil
	})
}

func command(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// Root-only legacy lifecycle fixtures intentionally do not enroll a user.
	cmd.Env = append(os.Environ(), "SUDO_UID=", "SUDO_GID=")
	return cmd.CombinedOutput()
}
func must(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	t.Logf("exec %s %v", name, args)
	out, e := command(name, args...)
	if e != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, e, out)
	}
	return out
}
func requireDisposable(t *testing.T) {
	t.Helper()
	if os.Getenv("RAYMOND_PRIVILEGED_SMOKE") != "1" || os.Geteuid() != 0 {
		t.Fatal("requires explicitly reviewed disposable runner and root")
	}
}
func nativePath(name string) string {
	for _, dir := range []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		p := filepath.Join(dir, name)
		if _, e := os.Stat(p); e == nil {
			return p
		}
	}
	return name
}
func write(t *testing.T, path string, b []byte, mode os.FileMode) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(path), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(path, b, mode); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(path, mode); e != nil {
		t.Fatal(e)
	}
}
func aliases(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	ifs, e := net.Interfaces()
	if e != nil {
		t.Fatal(e)
	}
	for _, i := range ifs {
		addrs, e := i.Addrs()
		if e != nil {
			t.Fatal(e)
		}
		for _, a := range addrs {
			ip, _, e := net.ParseCIDR(a.String())
			if e == nil {
				out[ip.String()] = true
			}
		}
	}
	return out
}
func eventually(t *testing.T, what string, check func() error) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	var err error
	for {
		err = check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %v", what, err)
		}
		time.Sleep(150 * time.Millisecond)
	}
}
func noRuntimeDependencies(t *testing.T, path string) {
	t.Helper()
	info, e := buildinfo.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	cgo := ""
	for _, s := range info.Settings {
		if s.Key == "CGO_ENABLED" {
			cgo = s.Value
		}
	}
	if cgo != "0" {
		t.Fatalf("distributed binary has CGO_ENABLED=%q", cgo)
	}
	if runtime.GOOS == "linux" {
		f, e := elf.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		for _, p := range f.Progs {
			if p.Type == elf.PT_INTERP {
				t.Fatal("Linux binary requires a dynamic loader")
			}
		}
	} else {
		f, e := macho.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		libs, e := f.ImportedLibraries()
		if e != nil {
			t.Fatal(e)
		}
		for _, lib := range libs {
			if !strings.HasPrefix(lib, "/usr/lib/") && !strings.HasPrefix(lib, "/System/Library/") {
				t.Fatalf("non-system runtime dependency %s", lib)
			}
		}
	}
	if _, e := exec.LookPath("go"); e == nil {
		t.Fatal("acceptance runtime PATH must exclude Go")
	}
}

type apps struct {
	mu          sync.Mutex
	connections map[string]bool
}

func (a *apps) serve(t *testing.T, port int) *http.Server {
	t.Helper()
	l, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if e != nil {
		t.Fatal(e)
	}
	s := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if port == 80 {
			fmt.Fprint(w, "localhost unchanged")
			return
		}
		a.mu.Lock()
		a.connections[r.RemoteAddr] = true
		a.mu.Unlock()
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "session_id", Value: "acceptance", Path: "/", HttpOnly: true})
			w.Header().Set("Location", "http://"+r.Host+"/admin/")
			w.WriteHeader(302)
			return
		}
		fmt.Fprintf(w, "%d %s %s", port, r.Host, r.URL.RequestURI())
	})}
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	return s
}
func (a *apps) reset() { a.mu.Lock(); defer a.mu.Unlock(); a.connections = map[string]bool{} }
func client() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, MaxIdleConns: 100, MaxIdleConnsPerHost: 10}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func fetch(c *http.Client, host string, index int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, e := net.DefaultResolver.LookupHost(ctx, host)
	if e != nil {
		return e
	}
	if len(ips) == 0 {
		return fmt.Errorf("no OS DNS results")
	}
	for _, ip := range ips {
		if ip != "127.0.0.42" {
			return fmt.Errorf("OS DNS escaped: %s -> %v", host, ips)
		}
	}
	res, e := c.Get("http://" + host + "/admin/?original=1")
	if e != nil {
		return e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(res.Body)
	want := fmt.Sprintf("%d %s /admin/?original=1", 9001+index%2, host)
	if e != nil || res.StatusCode != 200 || string(b) != want {
		return fmt.Errorf("%s got %s %q; want %q (%v)", host, res.Status, b, want, e)
	}
	return nil
}
func pid() (int, error) {
	var b []byte
	var e error
	if runtime.GOOS == "linux" {
		b, e = command(nativePath("systemctl"), "show", "--property=MainPID", "--value", "raymond.service")
	} else {
		b, e = command(nativePath("launchctl"), "print", "system/dev.raymond")
		if e == nil {
			m := regexp.MustCompile(`(?m)^\s*pid = ([0-9]+)`).FindSubmatch(b)
			if len(m) != 2 {
				return 0, fmt.Errorf("no launchd PID")
			}
			b = m[1]
		}
	}
	if e != nil {
		return 0, e
	}
	n, e := strconv.Atoi(strings.TrimSpace(string(b)))
	if e != nil || n <= 1 || n == os.Getpid() {
		return 0, fmt.Errorf("invalid service PID %q", b)
	}
	return n, nil
}

func snapshot(t *testing.T) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	for _, root := range []string{"/etc/resolver", "/etc/systemd/network", "/etc/systemd/resolved.conf.d", "/etc/systemd/system/raymond.service.d"} {
		e := filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			if d.IsDir() {
				return nil
			}
			st, e := os.Stat(p)
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() {
				return nil
			}
			b, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			out[p] = sha256.Sum256(b)
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	return out
}

func TestInstalledLifecycle(t *testing.T) {
	requireDisposable(t)
	if _, e := os.Lstat("/var/lib/raymond/state.json"); !os.IsNotExist(e) {
		t.Fatal("runner already has an installation; refusing to alter it")
	}
	src := candidate(t)
	if e := os.MkdirAll("/var/lib", 0755); e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp("/var/lib", "raymond-acceptance-")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(dir, 0755); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	binary := filepath.Join(dir, "raymond")
	write(t, binary, b, 0755)
	t.Cleanup(func() {
		if t.Failed() && runtime.GOOS == "linux" {
			for _, v := range []struct {
				name string
				args []string
			}{{"systemctl", []string{"status", "--no-pager", "--full", "raymond.service"}}, {"journalctl", []string{"-u", "raymond.service", "-n", "50", "--no-pager"}}, {"resolvectl", []string{"status", "raymond0"}}, {"ip", []string{"addr", "show", "dev", "raymond0"}}, {"ip", []string{"route", "show", "table", "local"}}} {
				out, _ := command(nativePath(v.name), v.args...)
				t.Logf("%s diagnostics:\n%s", v.name, out)
			}
		}
		out, e := command(binary, "uninstall")
		if e != nil {
			t.Errorf("cleanup uninstall: %v\n%s", e, out)
		}
	})
	configPath := filepath.Join(dir, "source.yaml")
	c := config.Config{Version: 1, DNS: config.DNS{Zones: []string{"test", secondZone}}}
	for i := 0; i < 10; i++ {
		zone := "test"
		if i >= 5 {
			zone = secondZone
		}
		c.Routes = append(c.Routes, config.Route{Domain: fmt.Sprintf("install%d.web.%s", i, zone), Target: fmt.Sprintf("127.0.0.1:%d", 9001+i%2)})
	}
	if e = c.Validate(); e != nil {
		t.Fatal(e)
	}
	b, e = yaml.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	write(t, configPath, b, 0644)
	prepareResolver(t, binary, configPath)
	initialAliases := aliases(t)
	sentinel := "/etc/resolver/unrelated.raymond.invalid"
	if runtime.GOOS == "linux" {
		sentinel = "/etc/systemd/system/raymond.service.d/90-acceptance-sentinel.conf"
	}
	if _, e = os.Lstat(sentinel); !os.IsNotExist(e) {
		t.Fatal("sentinel path exists")
	}
	sentinelData := []byte("# acceptance-owned unrelated resource\n")
	if runtime.GOOS == "linux" {
		sentinelData = []byte("[Service]\nEnvironment=RAYMOND_ACCEPTANCE_SENTINEL=preserve\n")
	}
	write(t, sentinel, sentinelData, 0644)
	t.Cleanup(func() { _ = os.Remove(sentinel) })
	before := snapshot(t)
	conflict := "/etc/resolver/test"
	if runtime.GOOS == "linux" {
		conflict = "/etc/systemd/network/80-raymond.network"
	}
	if _, e = os.Lstat(conflict); !os.IsNotExist(e) {
		t.Fatal("reserved resource path exists")
	}
	write(t, conflict, []byte("unrelated existing file\n"), 0644)
	if out, e := command(binary, "install", "--config", configPath); e == nil {
		t.Fatalf("installer overwrote conflict: %s", out)
	}
	got, e := os.ReadFile(conflict)
	if e != nil || string(got) != "unrelated existing file\n" {
		t.Fatal("conflicting file changed")
	}
	if e = os.Remove(conflict); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat("/var/lib/raymond/state.json"); !os.IsNotExist(e) {
		t.Fatal("conflict left an installation journal")
	}

	if runtime.GOOS == "linux" {
		const fixture = "raymond-ip-test"
		if _, err := net.InterfaceByName(fixture); err == nil {
			t.Fatal("address-collision fixture already exists")
		}
		must(t, nativePath("ip"), "link", "add", "name", fixture, "type", "dummy")
		func() {
			defer func() {
				out, err := command(nativePath("ip"), "link", "delete", fixture)
				if err != nil {
					t.Errorf("collision fixture cleanup: %v %s", err, out)
				}
			}()
			must(t, nativePath("ip"), "address", "add", "192.0.2.42/32", "dev", fixture)
			out, err := command(binary, "install", "--config", configPath)
			if err == nil || !strings.Contains(string(out), "already assigned") {
				t.Fatalf("reserved interface address was not refused: %v %s", err, out)
			}
			if _, err = net.InterfaceByName("raymond0"); err == nil {
				t.Fatal("address conflict created a Raymond interface")
			}
		}()
	}

	if runtime.GOOS == "linux" {
		const fixture = "ray-dns-test"
		if _, err := net.InterfaceByName(fixture); err == nil {
			t.Fatal("DNS collision fixture already exists")
		}
		must(t, nativePath("ip"), "link", "add", "name", fixture, "type", "dummy")
		func() {
			defer func() {
				out, err := command(nativePath("ip"), "link", "delete", fixture)
				if err != nil {
					t.Errorf("DNS fixture cleanup: %v %s", err, out)
				}
			}()
			must(t, nativePath("ip"), "address", "add", "192.0.2.44/32", "dev", fixture)
			must(t, nativePath("ip"), "link", "set", fixture, "up")
			must(t, nativePath("resolvectl"), "dns", fixture, "127.0.0.1")
			must(t, nativePath("resolvectl"), "domain", fixture, "~test")
			out, err := command(binary, "install", "--config", configPath)
			if err == nil || !strings.Contains(string(out), "overlaps existing scope") {
				t.Fatalf("another DNS scope was not refused: %v %s", err, out)
			}
			out = must(t, nativePath("resolvectl"), "domain", fixture)
			if !strings.Contains(string(out), "~test") {
				t.Fatal("another DNS scope was changed")
			}
		}()
	}
	a := &apps{connections: map[string]bool{}}
	localhost := a.serve(t, 80)
	a.serve(t, 9001)
	a.serve(t, 9002)
	// Exercise the real user-owned download as the invoking sudo account.
	must(t, nativePath("sudo"), "-H", "-u", os.Getenv("RAYMOND_TEST_USER"), "--", nativePath("sudo"), "-n", "--", nativePath("env"), "PATH="+os.Getenv("PATH"), src, "install", "--config", configPath)
	must(t, binary, "install", "--config", configPath)
	must(t, binary, "doctor", "--config", configPath)
	// Prove a wildcard conflict is reported without terminating the listener.
	_ = localhost.Close()
	wild, e := net.Listen("tcp4", "0.0.0.0:80")
	if e != nil {
		t.Fatal(e)
	}
	if out, e := command(binary, "doctor", "--config", configPath); e == nil {
		_ = wild.Close()
		t.Fatalf("doctor accepted wildcard listener: %s", out)
	}
	_ = wild.Close()
	a.serve(t, 80)
	must(t, binary, "start")
	httpClient := client()
	defer httpClient.CloseIdleConnections()
	eventually(t, "native DNS and HTTP", func() error { return fetch(httpClient, "first.install0.web.test", 0) })
	eventually(t, "dashboard through native DNS", func() error {
		response, e := httpClient.Get("http://raymond.test/")
		if e != nil {
			return e
		}
		defer response.Body.Close()
		body, e := io.ReadAll(response.Body)
		if e != nil {
			return e
		}
		if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `id="root"`) {
			return fmt.Errorf("dashboard response: HTTP %d", response.StatusCode)
		}
		return nil
	})
	eventually(t, "HTTP access records in native service logs", func() error {
		output, e := command(binary, "logs", "--no-follow", "--lines", "50")
		if e != nil {
			return fmt.Errorf("read service logs: %w: %s", e, output)
		}
		if !strings.Contains(string(output), "host=first.install0.web.test") || !strings.Contains(string(output), "status=200") {
			return fmt.Errorf("request event not available yet: %s", output)
		}
		return nil
	})
	must(t, binary, "status")
	must(t, binary, "install", "--config", configPath)
	a.reset()
	for i := 0; i < 16; i++ {
		if e = fetch(httpClient, "first.install0.web.test", 0); e != nil {
			t.Fatal(e)
		}
	}
	a.mu.Lock()
	reused := len(a.connections)
	a.mu.Unlock()
	if reused > 2 {
		t.Fatalf("sequential backend connections not reused: %d", reused)
	}
	start := time.Now()
	var wg sync.WaitGroup
	for i, r := range c.Routes {
		for j := 0; j < 5; j++ {
			wg.Add(1)
			go func(i, j int, domain string) {
				defer wg.Done()
				if e := fetch(httpClient, fmt.Sprintf("deep.site%d.%s", j, domain), i); e != nil {
					t.Error(e)
				}
			}(i, j, r.Domain)
		}
	}
	wg.Wait()
	t.Logf("50 native-OS-resolved concurrent requests: %s", time.Since(start))
	response, e := httpClient.Get("http://first.install0.web.test/login")
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != 302 || response.Header.Get("Location") != "http://first.install0.web.test/admin/" || len(response.Cookies()) != 1 || response.Cookies()[0].Name != "session_id" {
		t.Fatal("redirect or session cookie changed")
	}
	res, e := httpClient.Get("http://127.0.0.1/")
	if e != nil {
		t.Fatal(e)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(data) != "localhost unchanged" {
		t.Fatal("localhost:80 affected")
	}
	old, e := pid()
	if e != nil {
		t.Fatal(e)
	}
	assertLoopbackListeners(t, old)
	rss := must(t, nativePath("ps"), "-o", "rss=", "-p", strconv.Itoa(old))
	t.Logf("daemon RSS KiB: %s", strings.TrimSpace(string(rss)))
	if user := strings.TrimSpace(string(must(t, nativePath("ps"), "-o", "user=", "-p", strconv.Itoa(old)))); user == "root" || user == "" {
		t.Fatalf("proxy service must not keep root after binding: %q", user)
	}
	if runtime.GOOS == "darwin" {
		if st, e := os.Stat("/var/log/raymond.log"); e != nil || st.Mode().Perm() != 0640 {
			t.Fatalf("service log must be private to administrators: %v %v", st, e)
		}
		checkLogRotation(t, httpClient)
	}
	if runtime.GOOS == "linux" {
		caps := strings.TrimSpace(string(must(t, nativePath("systemctl"), "show", "--property=CapabilityBoundingSet", "--value", "raymond.service")))
		if caps != "cap_net_bind_service" {
			t.Fatalf("excess Linux service capabilities: %s", caps)
		}
	}
	// Simulate an unexpected crash; the actual service manager must recover it.
	if e = syscall.Kill(old, syscall.SIGKILL); e != nil {
		t.Fatal(e)
	}
	eventually(t, "service-manager crash recovery", func() error {
		n, e := pid()
		if e != nil {
			return e
		}
		if n == old {
			return fmt.Errorf("old PID still present")
		}
		return fetch(httpClient, "after-crash.install0.web.test", 0)
	})
	must(t, binary, "restart")
	eventually(t, "controlled restart", func() error { return fetch(httpClient, "after-restart.install0.web.test", 0) })
	// Modified owned files must stop uninstall before touching the running service.
	original, e := os.ReadFile("/etc/raymond/config.yaml")
	if e != nil {
		t.Fatal(e)
	}
	func() {
		defer write(t, "/etc/raymond/config.yaml", original, 0644)
		write(t, "/etc/raymond/config.yaml", append(append([]byte(nil), original...), []byte("# operator edit\n")...), 0644)
		if out, e := command(binary, "uninstall"); e == nil {
			t.Fatalf("uninstall accepted modified config: %s", out)
		}
		if e = fetch(httpClient, "after-refusal.install0.web.test", 0); e != nil {
			t.Fatal(e)
		}
	}()

	// Reconfigure a running service, then prove that an unsupported listener
	// configuration is refused without interrupting it.
	must(t, binary, "setup", "--config", configPath)
	eventually(t, "setup update", func() error { return fetch(httpClient, "setup.install0.web.test", 0) })
	changed := c
	changed.Proxy.Listen = "127.0.0.42:8080"
	invalidSetup := filepath.Join(dir, "unsupported-setup.yaml")
	encoded, err := yaml.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	write(t, invalidSetup, encoded, 0644)
	beforeRefusal, e := pid()
	if e != nil {
		t.Fatal(e)
	}
	if out, err := command(binary, "setup", "--config", invalidSetup); err == nil || strings.Contains(string(out), "previous service restored") {
		t.Fatalf("setup refusal: %v %s", err, out)
	}
	if n, e := pid(); e != nil || n != beforeRefusal {
		t.Fatalf("refused setup interrupted the service: %d to %d %v", beforeRefusal, n, e)
	}
	// An unowned resolver file is found only while applying, after the old service
	// is gone, so this exercises the complete rollback.
	if runtime.GOOS == "darwin" {
		const foreign = "/etc/resolver/raymond-rollback.test"
		if _, e = os.Lstat(foreign); !os.IsNotExist(e) {
			t.Fatal("refusing existing", foreign)
		}
		write(t, foreign, []byte("# unrelated\n"), 0644)
		conflicting := c
		conflicting.DNS.Zones = append(append([]string(nil), c.DNS.Zones...), "raymond-rollback.test")
		if encoded, err = yaml.Marshal(conflicting); err != nil {
			t.Fatal(err)
		}
		write(t, invalidSetup, encoded, 0644)
		out, err := command(binary, "setup", "--config", invalidSetup)
		kept, readError := os.ReadFile(foreign)
		if e = os.Remove(foreign); e != nil {
			t.Fatal(e)
		}
		if err == nil || !strings.Contains(string(out), "previous service restored") || readError != nil || string(kept) != "# unrelated\n" {
			t.Fatalf("setup rollback: %v %s %q %v", err, out, kept, readError)
		}
		eventually(t, "setup rollback", func() error { return fetch(httpClient, "rollback.install0.web.test", 0) })
	}
	must(t, binary, "stop")
	if runtime.GOOS == "darwin" {
		for _, ip := range []string{"127.0.0.42", "127.0.0.43"} {
			if !initialAliases[ip] {
				must(t, nativePath("ifconfig"), "lo0", "-alias", ip)
			}
		}
	} else {
		must(t, nativePath("networkctl"), "delete", "raymond0")
	}
	// Reconstruct the volatile interface state lost at boot, then start again.
	must(t, binary, "start")
	eventually(t, "volatile-state recovery", func() error { return fetch(httpClient, "after-cold-start.install0.web.test", 0) })
	must(t, binary, "uninstall")
	must(t, binary, "uninstall")
	for p, digest := range before {
		b, e := os.ReadFile(p)
		if e != nil || sha256.Sum256(b) != digest {
			t.Errorf("unrelated resource changed: %s (%v)", p, e)
		}
	}
	for _, path := range []string{"/etc/raymond/config.yaml", "/var/lib/raymond/state.json"} {
		if _, e = os.Lstat(path); !os.IsNotExist(e) {
			t.Errorf("owned resource remains: %s", path)
		}
	}
	if runtime.GOOS == "darwin" {
		for _, path := range []string{"/etc/resolver/test", "/etc/resolver/" + secondZone, "/Library/LaunchDaemons/dev.raymond.plist", "/Library/PrivilegedHelperTools/dev.raymond"} {
			if _, e = os.Lstat(path); !os.IsNotExist(e) {
				t.Error("owned resource remains:", path)
			}
		}
		after := aliases(t)
		for _, ip := range []string{"127.0.0.42", "127.0.0.43"} {
			if after[ip] != initialAliases[ip] {
				t.Error("loopback alias not restored:", ip)
			}
		}
	} else {
		for _, path := range []string{"/etc/systemd/network/80-raymond.netdev", "/etc/systemd/network/80-raymond.link", "/etc/systemd/network/80-raymond.network", "/etc/systemd/system/raymond.service", "/usr/libexec/raymond/raymond"} {
			if _, e = os.Lstat(path); !os.IsNotExist(e) {
				t.Error("owned resource remains:", path)
			}
		}
		if _, e = net.InterfaceByName("raymond0"); e == nil {
			t.Error("owned network link remains")
		}
	}
	// On macOS the removed aliases make binds unavailable; check ports on Linux.
	if runtime.GOOS == "linux" {
		for _, addr := range []string{"127.0.0.42:80", "127.0.0.43:53"} {
			l, e := net.Listen("tcp4", addr)
			if e != nil {
				t.Error(e)
			} else {
				_ = l.Close()
			}
		}
	}
	must(t, binary, "setup", "--config", configPath)
	eventually(t, "fresh setup", func() error { return fetch(httpClient, "fresh.install0.web.test", 0) })
	must(t, binary, "uninstall")

}
