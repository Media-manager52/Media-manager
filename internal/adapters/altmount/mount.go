package altmount

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// ErrMountUnavailable means the read-only AltMount root itself cannot be read:
// the FUSE connection is gone ("socket not connected"), the read hangs, or the
// mount is missing and only the bare mount-point directory is visible. It is an
// infrastructure outage, never evidence about one release, so callers must
// wait for the mount instead of failing or excluding a workflow's release.
var ErrMountUnavailable = errors.New("AltMount read-only mount is unavailable")

const (
	mountProbeTimeout = 5 * time.Second
	mountProbeTTL     = 5 * time.Second
)

type mountProbe struct {
	checkedAt time.Time
	err       error
	inflight  chan struct{}
}

var (
	mountProbesMu sync.Mutex
	mountProbes   = map[string]*mountProbe{}
)

// CheckMount reports whether the AltMount read-only root can be listed. A
// healthy root always has entries once AltMount has completed any job, so an
// empty root means the FUSE mount is not attached at that path, unless the
// empty root is itself a FUSE filesystem: that is a new AltMount that has not
// finished a job yet, and its drive is attached and working. Results are
// cached briefly and at most one probe per root runs at a time, because a
// read of a hung FUSE mount can block in the kernel indefinitely.
func CheckMount(root string) error {
	if !filepath.IsAbs(root) {
		return fmt.Errorf("%w: %q is not an absolute path", ErrMountUnavailable, root)
	}
	root = filepath.Clean(root)
	mountProbesMu.Lock()
	probe := mountProbes[root]
	if probe == nil {
		probe = &mountProbe{}
		mountProbes[root] = probe
	}
	if probe.inflight == nil && !probe.checkedAt.IsZero() && time.Since(probe.checkedAt) < mountProbeTTL {
		err := probe.err
		mountProbesMu.Unlock()
		return err
	}
	if probe.inflight == nil {
		done := make(chan struct{})
		probe.inflight = done
		go func() {
			err := listMountRoot(root)
			mountProbesMu.Lock()
			probe.err, probe.checkedAt, probe.inflight = err, time.Now(), nil
			mountProbesMu.Unlock()
			close(done)
		}()
	}
	inflight := probe.inflight
	mountProbesMu.Unlock()

	select {
	case <-inflight:
		mountProbesMu.Lock()
		defer mountProbesMu.Unlock()
		return probe.err
	case <-time.After(mountProbeTimeout):
		return fmt.Errorf("%w: listing %s did not finish within %s", ErrMountUnavailable, root, mountProbeTimeout)
	}
}

func listMountRoot(root string) error {
	directory, err := os.Open(root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrMountUnavailable, err)
	}
	defer directory.Close()
	entries, err := directory.ReadDir(1)
	if err != nil && len(entries) == 0 {
		if errors.Is(err, io.EOF) && isFUSE(root) {
			return nil
		}
		return fmt.Errorf("%w: %s is empty or unreadable (%v); the mount is not attached", ErrMountUnavailable, root, err)
	}
	return nil
}

// fuseSuperMagic is the statfs type of every FUSE filesystem (FUSE_SUPER_MAGIC).
const fuseSuperMagic = 0x65735546

// isFUSE reports whether path is the root or inside a FUSE filesystem. The bare
// mount-point directory of a detached drive lives on the parent's ordinary
// filesystem, so it never matches. Tests replace it.
var isFUSE = func(path string) bool {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return false
	}
	return int64(stat.Type) == fuseSuperMagic
}
