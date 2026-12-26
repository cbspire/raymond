// Package privilege permanently gives up root after privileged sockets are open.
package privilege

import (
	"fmt"
	"math"
	"os/user"
	"strconv"
	"syscall"
)

const account = "nobody"

func identity(s string) (int, error) {
	id, e := strconv.Atoi(s)
	if e != nil || id < math.MinInt32 {
		return 0, fmt.Errorf("invalid %s identity %q", account, s)
	}
	// Darwin's nobody is -2, which may be rendered signed or unsigned.
	if id < 0 {
		id += math.MaxUint32 + 1
	}
	// Zero is root; all ones means "leave unchanged" to the native calls.
	if id <= 0 || id >= math.MaxUint32 {
		return 0, fmt.Errorf("unsafe %s identity %q", account, s)
	}
	return id, nil
}

// current normalizes a native identity, which may arrive sign-extended.
func current(id int) int { return int(uint32(id)) }

// Drop switches the whole process to nobody and proves root cannot be regained.
func Drop() error {
	u, e := user.Lookup(account)
	if e != nil {
		return fmt.Errorf("cannot drop privileges: %w", e)
	}
	uid, e := identity(u.Uid)
	if e != nil {
		return e
	}
	gid, e := identity(u.Gid)
	if e != nil {
		return e
	}
	if e = syscall.Setgroups([]int{gid}); e != nil {
		return fmt.Errorf("drop supplementary groups: %w", e)
	}
	if e = syscall.Setgid(gid); e != nil {
		return fmt.Errorf("drop group: %w", e)
	}
	if e = syscall.Setuid(uid); e != nil {
		return fmt.Errorf("drop user: %w", e)
	}
	if current(syscall.Getuid()) != uid || current(syscall.Geteuid()) != uid || current(syscall.Getgid()) != gid || current(syscall.Getegid()) != gid || syscall.Setuid(0) == nil {
		return fmt.Errorf("privileges were not dropped permanently")
	}
	return nil
}
