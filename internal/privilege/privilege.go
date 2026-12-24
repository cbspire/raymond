// Package privilege permanently gives up root after privileged sockets are open.
package privilege

import (
	"fmt"
	"os/user"
	"strconv"
	"syscall"
)

const account = "nobody"

func identity(s string) (uint32, error) {
	// Darwin's nobody is -2, which may be rendered signed or unsigned.
	var id uint32
	if n, e := strconv.ParseUint(s, 10, 32); e == nil {
		id = uint32(n)
	} else if n, e := strconv.ParseInt(s, 10, 32); e == nil {
		id = uint32(int32(n))
	} else {
		return 0, fmt.Errorf("invalid %s identity %q", account, s)
	}
	// Zero is root; all ones means "leave unchanged" to the native calls.
	if id == 0 || id == ^uint32(0) {
		return 0, fmt.Errorf("unsafe %s identity %q", account, s)
	}
	return id, nil
}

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
	if e = syscall.Setgroups([]int{int(gid)}); e != nil {
		return fmt.Errorf("drop supplementary groups: %w", e)
	}
	if e = syscall.Setgid(int(gid)); e != nil {
		return fmt.Errorf("drop group: %w", e)
	}
	if e = syscall.Setuid(int(uid)); e != nil {
		return fmt.Errorf("drop user: %w", e)
	}
	if uint32(syscall.Getuid()) != uid || uint32(syscall.Geteuid()) != uid || uint32(syscall.Getgid()) != gid || uint32(syscall.Getegid()) != gid || syscall.Setuid(0) == nil {
		return fmt.Errorf("privileges were not dropped permanently")
	}
	return nil
}
