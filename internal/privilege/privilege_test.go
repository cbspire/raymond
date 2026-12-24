package privilege

import (
	"net"
	"os"
	"os/exec"
	"testing"
)

func TestIdentity(t *testing.T) {
	for s, want := range map[string]int{"65534": 65534, "-2": 4294967294, "4294967294": 4294967294} {
		if got, e := identity(s); e != nil || got != want {
			t.Errorf("%s: %d %v", s, got, e)
		}
	}
	for _, s := range []string{"0", "-1", "4294967295", "4294967296", "-4294967296", "-4294967295", "-2147483649", "9223372036854775808", "", "root"} {
		if _, e := identity(s); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

// Requires a disposable root environment; the drop happens in a child process.
func TestDrop(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root in a disposable environment")
	}
	if os.Getenv("RAYMOND_DROP_CHILD") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDrop$", "-test.v")
		cmd.Env = append(os.Environ(), "RAYMOND_DROP_CHILD=1")
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%v\n%s", e, out)
		}
		return
	}
	secret, e := os.CreateTemp("", "root-only")
	if e != nil {
		t.Fatal(e)
	}
	l, e := net.Listen("tcp4", "127.0.0.1:81")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if e = Drop(); e != nil {
		t.Fatal(e)
	}
	if _, e = os.ReadFile(secret.Name()); !os.IsPermission(e) {
		t.Fatal("root-only file remained readable", e)
	}
	go func() {
		if c, e := net.Dial("tcp4", l.Addr().String()); e == nil {
			c.Close()
		}
	}()
	if c, e := l.Accept(); e != nil {
		t.Fatal("inherited privileged listener stopped working", e)
	} else {
		c.Close()
	}
}
