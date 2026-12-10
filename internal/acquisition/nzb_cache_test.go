package acquisition

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
)

const cacheTestNZB = `<nzb><file subject="Movie"><segments><segment bytes="123" number="1">article@example</segment></segments></file></nzb>`

func TestNZBCacheSharesValidatedGrabAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	c, err := NewNZBCache(dir, 1<<20, 1<<20, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	fetch := func(context.Context) (newznab.NZBPackage, error) {
		calls.Add(1)
		time.Sleep(15 * time.Millisecond)
		return newznab.NZBPackage{Body: []byte(cacheTestNZB)}, nil
	}
	var group sync.WaitGroup
	for range 12 {
		group.Add(1)
		go func() {
			defer group.Done()
			value, err := c.Get(context.Background(), "provider-fingerprint|release|private-key", fetch)
			if err != nil || string(value.Body) != cacheTestNZB {
				t.Errorf("grab=%q err=%v", value.Body, err)
				return
			}
			value.Body[0] = 'x' // a caller cannot corrupt another viewer's bytes
		}()
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("concurrent grabs=%d", calls.Load())
	}
	if !c.Has("provider-fingerprint|release|private-key") || c.Has("provider-fingerprint|other-release") {
		t.Fatal("Has does not say which NZB is cached")
	}
	c, err = NewNZBCache(dir, 0, 1<<20, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// After a restart the cached NZB is known from disk.
	if !c.Has("provider-fingerprint|release|private-key") {
		t.Fatal("Has missed the NZB kept on disk")
	}
	value, err := c.Get(context.Background(), "provider-fingerprint|release|private-key", fetch)
	if err != nil || string(value.Body) != cacheTestNZB || calls.Load() != 1 {
		t.Fatalf("restart lost grab: calls=%d err=%v", calls.Load(), err)
	}
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		if strings.Contains(file.Name(), "private") {
			t.Fatal("source credential in filename")
		}
		info, _ := file.Info()
		if info.Mode().Perm() != 0600 {
			t.Fatalf("cache permissions=%v", info.Mode())
		}
	}
	_, err = c.Get(context.Background(), "changed-provider-fingerprint|release", fetch)
	if err != nil || calls.Load() != 2 {
		t.Fatal("provider configuration did not isolate cache")
	}
}

func TestNZBCacheDoesNotRememberFailureOrInvalidDocument(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		c, _ := NewNZBCache(t.TempDir(), 1<<20, 1<<20, time.Hour)
		calls := 0
		fetch := func(context.Context) (newznab.NZBPackage, error) {
			calls++
			if calls == 1 {
				if invalid {
					return newznab.NZBPackage{Body: []byte("<html>upstream error</html>")}, nil
				}
				return newznab.NZBPackage{}, errors.New("temporary failure")
			}
			return newznab.NZBPackage{Body: []byte(cacheTestNZB)}, nil
		}
		if _, err := c.Get(context.Background(), "release", fetch); err == nil {
			t.Fatal("invalid grab succeeded")
		}
		if _, err := c.Get(context.Background(), "release", fetch); err != nil {
			t.Fatal(err)
		}
		if calls != 2 {
			t.Fatal("failed grab was cached")
		}
	}
}

func TestNZBCacheCorruptionExpiryAndEviction(t *testing.T) {
	dir := t.TempDir()
	c, _ := NewNZBCache(dir, 0, 1<<20, time.Hour)
	calls := 0
	fetch := func(context.Context) (newznab.NZBPackage, error) {
		calls++
		return newznab.NZBPackage{Body: []byte(cacheTestNZB)}, nil
	}
	_, _ = c.Get(context.Background(), "release", fetch)
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatal("grab not persisted")
	}
	if err := os.WriteFile(files[0], []byte(`{"version":1,"body":"broken"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(context.Background(), "release", fetch); err != nil || calls != 2 {
		t.Fatal("corrupt cache was served", err, calls)
	}
	c.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := c.Get(context.Background(), "release", fetch); err != nil || calls != 3 {
		t.Fatal("expired cache was served", err, calls)
	}
	// Disk eviction may touch only this cache's own records, not other files.
	other := filepath.Join(dir, "keep-me.json")
	_ = os.WriteFile(other, []byte("private operator file"), 0600)
	c.maxDisk = 1
	c.pruneDisk()
	if _, err := os.Stat(other); err != nil {
		t.Fatal("cache removed an unrelated file")
	}
	files, _ = filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatal("disk budget was not enforced")
	}
}
