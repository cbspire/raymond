//go:build osintegration && darwin

package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A service that takes time to exit must be gone when bootout returns, so an
// immediate start launches the replacement instead of trusting the old one.
func TestNativeBootoutWaitsForExit(t *testing.T) {
	if os.Getenv("RAYMOND_PRIVILEGED_SMOKE") != "1" || os.Geteuid() != 0 {
		t.Skip("requires explicit disposable native-runner authorization")
	}
	const label = "dev.raymond.test-slow-exit"
	const service = "system/" + label
	if probeNative("launchctl", "print", service) == nil {
		t.Fatal("test service already exists")
	}
	dir, e := os.MkdirTemp("/var/root", "raymond-launchd-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	ready, plist := filepath.Join(dir, "ready"), filepath.Join(dir, label+".plist")
	content := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>` + label + `</string><key>ProgramArguments</key><array><string>/bin/sh</string><string>-c</string><string>trap 'sleep 4; exit 0' TERM; echo &gt; ` + ready + `; while :; do sleep 0.1; done</string></array><key>RunAtLoad</key><true/></dict></plist>
`
	if e = os.WriteFile(plist, []byte(content), 0644); e != nil {
		t.Fatal(e)
	}
	start := func() {
		t.Helper()
		_ = os.Remove(ready)
		if e := native("launchctl", "bootstrap", "system", plist); e != nil {
			t.Fatal(e)
		}
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if _, e := os.Stat(ready); e == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("test service did not start")
			}
		}
	}
	t.Cleanup(func() {
		if probeNative("launchctl", "print", service) == nil {
			if e := bootout(service); e != nil {
				t.Error(e)
			}
		}
	})
	start()
	began := time.Now()
	out, e := exec.Command("/bin/launchctl", "bootout", service).CombinedOutput()
	t.Logf("plain launchctl bootout: %v after %v, still loaded: %t %s", e, time.Since(began).Round(time.Millisecond), probeNative("launchctl", "print", service) == nil, out)
	for deadline := time.Now().Add(30 * time.Second); probeNative("launchctl", "print", service) == nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("test service never stopped")
		}
	}
	for range 2 {
		start()
		if e = bootout(service); e != nil {
			t.Fatal(e)
		}
		if probeNative("launchctl", "print", service) == nil {
			t.Fatal("service remained loaded after bootout")
		}
	}
}
