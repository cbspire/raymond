package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cbspire/raymond/internal/control"
	"github.com/cbspire/raymond/internal/install"
)

// currentExecutable resolves links such as those in Homebrew's bin directory.
// Privileged code still checks every component of the resolved path.
func currentExecutable() (string, error) {
	path, e := os.Executable()
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(path)
}

// homebrewManaged recognizes <prefix>/Cellar/raymond/<version>/bin/raymond.
// Homebrew owns that file: Raymond never rewrites it.
func homebrewManaged(path string) bool {
	parts := strings.Split(path, "/")
	n := len(parts)
	return n > 5 && parts[n-1] == "raymond" && parts[n-2] == "bin" && parts[n-4] == "raymond" && parts[n-5] == "Cellar"
}

func privateCLI(home string) string { return filepath.Join(home, ".raymond", "bin", "raymond") }

// administrativeCLI returns the executable that sudo may run and that upgrades
// may replace. Homebrew's Cellar is group-writable and versioned, so a Homebrew
// build is first copied into the owner's private directory. The privileged side
// then applies the same path checks as for any other installation.
func administrativeCLI(executable, home string) (string, error) {
	if !homebrewManaged(executable) {
		return executable, nil
	}
	target := privateCLI(home)
	for _, dir := range []string{filepath.Dir(filepath.Dir(target)), filepath.Dir(target)} {
		if e := os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
			return "", e
		}
	}
	if e := install.SafePath(target); e != nil {
		return "", e
	}
	if st, e := os.Lstat(target); e == nil && !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", target)
	} else if e != nil && !os.IsNotExist(e) {
		return "", e
	}
	source, e := os.Open(executable)
	if e != nil {
		return "", e
	}
	defer source.Close()
	const limit = 256 << 20
	data, e := io.ReadAll(io.LimitReader(source, limit+1))
	if e != nil {
		return "", e
	}
	if len(data) == 0 || len(data) > limit {
		return "", fmt.Errorf("invalid raymond executable size")
	}
	return target, control.AtomicWrite(target, data, 0755)
}

func ownerAdministrativeCLI() (string, error) {
	executable, e := currentExecutable()
	if e != nil {
		return "", e
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	return administrativeCLI(executable, home)
}

// elevate asks for administrator access on the terminal, even when the installer
// script itself is being read from standard input.
func elevate(executable string, args ...string) error {
	command := exec.Command("/usr/bin/sudo", append([]string{"--", executable}, args...)...)
	tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if e == nil {
		defer tty.Close()
		command.Stdin = tty
	} else {
		command.Stdin = os.Stdin
	}
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	return command.Run()
}
