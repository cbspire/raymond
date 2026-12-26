package install

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testLog(t *testing.T, content string, limit int64) (*rotatingLog, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "service.log")
	if e := os.WriteFile(path, []byte(content), 0644); e != nil {
		t.Fatal(e)
	}
	// Deliberately without O_APPEND: rotation must establish it itself.
	out, e := os.OpenFile(path, os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { out.Close() })
	r, e := openRotatingLog(out, path, os.Getegid(), limit)
	if e != nil || r == nil {
		t.Fatal(r, e)
	}
	t.Cleanup(r.close)
	return r, path
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func TestLogRotationBoundsSizeAndKeepsWholeLines(t *testing.T) {
	r, path := testLog(t, "", 1000)
	var group sync.WaitGroup
	for w := range 4 {
		group.Go(func() {
			for i := range 200 {
				fmt.Fprintf(r, "writer %d line %03d\n", w, i)
			}
		})
	}
	group.Wait()
	for _, p := range []string{path, path + ".1"} {
		s := read(t, p)
		if len(s) > 1000 || strings.ContainsRune(s, 0) {
			t.Fatalf("%s: %d bytes", p, len(s))
		}
		for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
			if line != "" && len(line) != len("writer 0 line 000") {
				t.Fatalf("%s: broken line %q", p, line)
			}
		}
		st, _ := os.Stat(p)
		if st.Mode().Perm() != 0640 {
			t.Fatalf("%s: mode %v", p, st.Mode())
		}
	}
}

func TestLogRotationBoundsAnInheritedLog(t *testing.T) {
	r, path := testLog(t, strings.Repeat("old line\n", 1000)+"newest line\n", 100)
	if s := read(t, path); s != "" {
		t.Fatalf("active log kept %d bytes", len(s))
	}
	if s := read(t, path+".1"); len(s) > 100 || !strings.HasPrefix(s, "old line\n") || !strings.HasSuffix(s, "newest line\n") {
		t.Fatalf("history %q", s)
	}
	fmt.Fprintln(r, "after")
	if s := read(t, path); s != "after\n" {
		t.Fatalf("active %q", s)
	}
}

func TestLogRotationRefusesUnownedBackups(t *testing.T) {
	for name, prepare := range map[string]func(victim, backup string) error{"symlink": os.Symlink, "hard link": os.Link} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path, victim := filepath.Join(dir, "service.log"), filepath.Join(dir, "victim")
			for _, p := range []string{path, victim} {
				if e := os.WriteFile(p, []byte("content\n"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if e := prepare(victim, path+".1"); e != nil {
				t.Fatal(e)
			}
			out, e := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
			if e != nil {
				t.Fatal(e)
			}
			defer out.Close()
			if _, e = openRotatingLog(out, path, os.Getegid(), 1); e == nil {
				t.Fatal("accepted a linked backup")
			}
			if read(t, victim) != "content\n" || read(t, path) != "content\n" {
				t.Fatal("changed a file it does not own")
			}
		})
	}
}

func TestLogRotationIgnoresOtherOutputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.log")
	if e := os.WriteFile(path, nil, 0600); e != nil {
		t.Fatal(e)
	}
	other, e := os.Create(filepath.Join(dir, "redirected"))
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if r, e := openRotatingLog(other, path, os.Getegid(), 1); r != nil || e != nil {
		t.Fatal(r, e)
	}
	if _, e := os.Lstat(path + ".1"); !os.IsNotExist(e) {
		t.Fatal("created a backup for an unrelated output")
	}
}

// `raymond logs` follows with the native tail, which must survive truncation.
func TestLogRotationKeepsNativeTailFollowing(t *testing.T) {
	r, path := testLog(t, "", 200)
	tail := exec.Command("/usr/bin/tail", "-n", "0", "-F", path)
	stdout, e := tail.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = tail.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = tail.Process.Kill(); _ = tail.Wait() }()
	lines := make(chan string, 1000)
	go func() {
		s := bufio.NewScanner(stdout)
		for s.Scan() {
			lines <- s.Text()
		}
	}()
	expect := func(marker string) {
		t.Helper()
		deadline := time.After(15 * time.Second)
		again := time.NewTicker(300 * time.Millisecond)
		defer again.Stop()
		for {
			select {
			case line := <-lines:
				if line == marker {
					return
				}
			case <-again.C:
				fmt.Fprintln(r, marker)
			case <-deadline:
				t.Fatalf("tail never showed %q", marker)
			}
		}
	}
	expect("before")
	fmt.Fprintln(r, strings.Repeat("x", 300))
	if st, _ := os.Stat(path); st.Size() != 0 {
		t.Fatal("log did not rotate")
	}
	expect("after")
}
