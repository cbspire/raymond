package install

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/cbspire/raymond/internal/platform/darwin"
	"golang.org/x/sys/unix"
)

// launchd appends service output to these files. systemd's journal has its own
// permissions and retention.
const (
	ServiceLogPath = darwin.LogPath
	ManagerLogPath = "/var/log/raymond-manager.log"
	maxLogSize     = 10 << 20
)

// ManageLog makes the launchd log at path private to administrators and bounds
// its size. Call it as root before dropping privileges: later rotation uses only
// the descriptors opened here, never a path.
func ManageLog(path string) error {
	if runtime.GOOS != "darwin" || os.Geteuid() != 0 {
		return nil
	}
	const admin = 80
	r, e := openRotatingLog(os.Stderr, path, admin, maxLogSize)
	if e != nil || r == nil {
		return e
	}
	log.SetOutput(r)
	go func() {
		// Native tools and workers write to the inherited descriptor directly.
		for range time.Tick(time.Minute) {
			r.check()
		}
	}()
	return nil
}

// rotatingLog keeps at most limit bytes of history in path.1 and truncates the
// active file in place, so launchd's and other writers' descriptors stay valid.
type rotatingLog struct {
	mu                   sync.Mutex
	out, history, backup *os.File
	limit                int64
}

// openRotatingLog returns nil when out is not the regular file at path, for
// example when a service command is run by hand with a terminal attached.
func openRotatingLog(out *os.File, path string, gid int, limit int64) (*rotatingLog, error) {
	st, e := out.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() {
		return nil, nil
	}
	history, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, fmt.Errorf("open service log: %w", e)
	}
	same, e := history.Stat()
	if e != nil || !os.SameFile(st, same) {
		history.Close()
		return nil, e
	}
	backup, e := os.OpenFile(path+".1", os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		history.Close()
		return nil, fmt.Errorf("open rotated service log: %w", e)
	}
	r := &rotatingLog{out: out, history: history, backup: backup, limit: limit}
	for _, f := range []*os.File{out, backup} {
		if e = protectLog(f, gid); e != nil {
			r.close()
			return nil, e
		}
	}
	// Truncation is only safe when every write goes to the current end of file.
	flags, e := unix.FcntlInt(out.Fd(), unix.F_GETFL, 0)
	if e == nil && flags&unix.O_APPEND == 0 {
		_, e = unix.FcntlInt(out.Fd(), unix.F_SETFL, flags|unix.O_APPEND)
	}
	if e != nil {
		r.close()
		return nil, fmt.Errorf("append to service log: %w", e)
	}
	r.check()
	return r, nil
}

// protectLog changes only an open, singly linked regular file owned by this account.
func protectLog(f *os.File, gid int) error {
	st, e := f.Stat()
	if e != nil {
		return e
	}
	identity, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.Mode().IsRegular() || int(identity.Uid) != os.Geteuid() || identity.Nlink != 1 {
		return fmt.Errorf("service log %s is not an owned regular file", f.Name())
	}
	if e = f.Chown(-1, gid); e != nil {
		return e
	}
	return f.Chmod(0640)
}

func (r *rotatingLog) close() {
	r.history.Close()
	r.backup.Close()
}

func (r *rotatingLog) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, e := r.out.Write(p)
	r.rotate()
	return n, e
}

func (r *rotatingLog) check() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rotate()
}

func (r *rotatingLog) rotate() {
	st, e := r.out.Stat()
	if e != nil || st.Size() <= r.limit {
		return
	}
	saved := r.save(st.Size())
	// Bounding disk use comes first: a full disk must not stop the truncation.
	if e = r.out.Truncate(0); e != nil {
		return
	}
	if saved != nil {
		fmt.Fprintf(r.out, "service log history could not be kept: %v\n", saved)
	}
}

// save replaces the backup with the last limit bytes, starting at a whole line.
func (r *rotatingLog) save(size int64) error {
	if e := r.backup.Truncate(0); e != nil {
		return e
	}
	start := max(size-r.limit, 0)
	if start > 0 {
		head := make([]byte, 64<<10)
		n, e := r.history.ReadAt(head, start)
		if e != nil && e != io.EOF {
			return e
		}
		if i := bytes.IndexByte(head[:n], '\n'); i >= 0 {
			start += int64(i) + 1
		}
	}
	_, e := io.Copy(io.NewOffsetWriter(r.backup, 0), io.NewSectionReader(r.history, start, size-start))
	return e
}
