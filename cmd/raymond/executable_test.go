package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cbspire/raymond/internal/install"
)

func TestHomebrewManagedPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"/opt/homebrew/Cellar/raymond/0.1.2/bin/raymond":              true,
		"/usr/local/Cellar/raymond/0.1.2_1/bin/raymond":               true,
		"/home/linuxbrew/.linuxbrew/Cellar/raymond/0.1.2/bin/raymond": true,
		"/opt/homebrew/bin/raymond":                                   false,
		"/Users/dev/.local/bin/raymond":                               false,
		"/Users/dev/raymond/bin/raymond":                              false,
		"/opt/homebrew/Cellar/other/0.1.2/bin/raymond":                false,
	} {
		if homebrewManaged(path) != want {
			t.Errorf("%s: want %v", path, want)
		}
	}
}

func TestHomebrewSetupUsesPrivateCopy(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	home := filepath.Join(root, "home")
	cellar := filepath.Join(root, "Cellar", "raymond", "0.1.2", "bin")
	for _, dir := range []string{home, cellar} {
		if e = os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
	}
	// Homebrew's Cellar is writable by the admin group, which setup refuses.
	if e = os.Chmod(filepath.Join(root, "Cellar"), 0775); e != nil {
		t.Fatal(e)
	}
	brewed := filepath.Join(cellar, "raymond")
	if e = os.WriteFile(brewed, []byte("first"), 0555); e != nil {
		t.Fatal(e)
	}
	if install.SafePath(brewed) == nil {
		t.Fatal("fixture must reproduce the refused Cellar permissions")
	}
	got, e := administrativeCLI(brewed, home)
	if e != nil || got != privateCLI(home) {
		t.Fatal(got, e)
	}
	if e = install.SafePath(got); e != nil {
		t.Fatal(e)
	}
	for path, mode := range map[string]os.FileMode{filepath.Join(home, ".raymond"): 0700, filepath.Dir(got): 0700, got: 0755} {
		st, e := os.Stat(path)
		if e != nil || st.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v", path, st, e)
		}
	}
	if e = os.Chmod(brewed, 0755); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(brewed, []byte("second"), 0755); e != nil {
		t.Fatal(e)
	}
	if _, e = administrativeCLI(brewed, home); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(got); e != nil || string(b) != "second" {
		t.Fatalf("repeated setup kept a stale copy: %q %v", b, e)
	}
	victim := filepath.Join(root, "victim")
	if e = os.WriteFile(victim, []byte("keep"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(got); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(victim, got); e != nil {
		t.Fatal(e)
	}
	if _, e = administrativeCLI(brewed, home); e == nil {
		t.Fatal("followed a symbolic link")
	}
	other := filepath.Join(root, "bin", "raymond")
	if got, e = administrativeCLI(other, home); e != nil || got != other {
		t.Fatal("changed a directly installed CLI", got, e)
	}
}

func TestHomebrewUpgradeIsRefused(t *testing.T) {
	if e := upgradeAllowed("/opt/homebrew/Cellar/raymond/0.1.2/bin/raymond"); e == nil {
		t.Fatal("raymond upgrade must leave a Homebrew installation to brew")
	}
	if e := upgradeAllowed("/Users/dev/.local/bin/raymond"); e != nil {
		t.Fatal(e)
	}
}
