package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"golang.org/x/sync/singleflight"
)

const maxCachedNZB = 16 << 20

type cachedNZB struct {
	Version  int               `json:"version"`
	At       time.Time         `json:"at"`
	Identity [sha256.Size]byte `json:"identity"`
	Body     []byte            `json:"body"`
	used     time.Time
	bodyHash [sha256.Size]byte
}

// NZBCache keeps validated, immutable NZB bytes across viewer choices and
// process restarts. Keys contain no credentials; access/identity guards remain
// the caller's responsibility before and after every cache lookup.
type NZBCache struct {
	dir                string
	maxMemory, maxDisk int64
	ttl                time.Duration
	mu                 sync.Mutex
	memory             map[string]cachedNZB
	memoryBytes        int64
	flights            singleflight.Group
	now                func() time.Time
}

func NewNZBCache(dir string, maxMemory, maxDisk int64, ttl time.Duration) (*NZBCache, error) {
	if !filepath.IsAbs(dir) || maxMemory < 0 || maxDisk < 0 || ttl <= 0 {
		return nil, errors.New("invalid streaming NZB cache settings")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("streaming NZB cache must be a real directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	c := &NZBCache{dir: dir, maxMemory: maxMemory, maxDisk: maxDisk, ttl: ttl, memory: map[string]cachedNZB{}, now: time.Now}
	c.pruneDisk()
	return c, nil
}

func (c *NZBCache) Get(ctx context.Context, source string, fetch func(context.Context) (newznab.NZBPackage, error)) (newznab.NZBPackage, error) {
	if c == nil {
		return fetch(ctx)
	}
	if err := ctx.Err(); err != nil {
		return newznab.NZBPackage{}, err
	}
	digest := sha256.Sum256([]byte(source))
	key := hex.EncodeToString(digest[:])
	result := c.flights.DoChan(key, func() (any, error) {
		if hit, ok := c.load(key); ok {
			return hit, nil
		}
		// One viewer disconnecting must not duplicate the already requested
		// grab when another request is waiting on it. No upload happens here.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
		defer cancel()
		value, err := fetch(work)
		if err != nil {
			return newznab.NZBPackage{}, err
		}
		if len(value.Body) > maxCachedNZB {
			return value, nil // adapter accepted it; do not retain oversized NZBs
		}
		identity, err := newznab.PackageIdentity(value.Body)
		if err != nil {
			return newznab.NZBPackage{}, newznab.ErrInvalidNZB
		}
		value.Identity = identity
		entry := cachedNZB{Version: 1, At: c.now(), Identity: identity, Body: append([]byte(nil), value.Body...), used: c.now()}
		c.store(key, entry)
		return value, nil
	})
	select {
	case <-ctx.Done():
		return newznab.NZBPackage{}, ctx.Err()
	case answer := <-result:
		if answer.Err != nil {
			return newznab.NZBPackage{}, answer.Err
		}
		value := answer.Val.(newznab.NZBPackage)
		value.Body = append([]byte(nil), value.Body...)
		return value, nil
	}
}

// Has reports whether source's NZB is cached and fresh, so fetching it needs
// no grab. It only looks; Get still validates the cached NZB.
func (c *NZBCache) Has(source string) bool {
	if c == nil {
		return false
	}
	digest := sha256.Sum256([]byte(source))
	key := hex.EncodeToString(digest[:])
	c.mu.Lock()
	entry, ok := c.memory[key]
	now := c.now()
	c.mu.Unlock()
	if ok && now.Sub(entry.At) < c.ttl {
		return true
	}
	info, err := os.Lstat(filepath.Join(c.dir, key+".json"))
	return err == nil && info.Mode().IsRegular() && info.Size() <= 2*maxCachedNZB && now.Sub(info.ModTime()) < c.ttl
}

func (c *NZBCache) load(key string) (newznab.NZBPackage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if entry, ok := c.memory[key]; ok {
		if now.Sub(entry.At) < c.ttl {
			entry.used = now
			c.memory[key] = entry
			return newznab.NZBPackage{Body: entry.Body, Identity: entry.Identity}, true
		}
		delete(c.memory, key)
		c.memoryBytes -= int64(len(entry.Body))
	}
	filename := filepath.Join(c.dir, key+".json")
	info, err := os.Lstat(filename)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2*maxCachedNZB {
		return newznab.NZBPackage{}, false
	}
	f, err := os.Open(filename)
	if err != nil {
		return newznab.NZBPackage{}, false
	}
	defer f.Close()
	var entry cachedNZB
	err = json.NewDecoder(io.LimitReader(f, 2*maxCachedNZB)).Decode(&entry)
	identity, validationErr := newznab.PackageIdentity(entry.Body)
	if err != nil || entry.Version != 1 || now.Sub(entry.At) >= c.ttl || entry.At.After(now.Add(time.Minute)) || len(entry.Body) > maxCachedNZB || validationErr != nil || identity != entry.Identity {
		_ = os.Remove(filename)
		return newznab.NZBPackage{}, false
	}
	entry.used = now
	c.keepMemory(key, entry)
	return newznab.NZBPackage{Body: entry.Body, Identity: entry.Identity}, true
}

func (c *NZBCache) keepMemory(key string, entry cachedNZB) {
	if int64(len(entry.Body)) > c.maxMemory {
		return
	}
	if old, ok := c.memory[key]; ok {
		c.memoryBytes -= int64(len(old.Body))
	}
	entry.bodyHash = sha256.Sum256(entry.Body)
	c.memory[key] = entry
	c.memoryBytes += int64(len(entry.Body))
	for c.memoryBytes > c.maxMemory {
		oldest := ""
		for name, candidate := range c.memory {
			if oldest == "" || candidate.used.Before(c.memory[oldest].used) {
				oldest = name
			}
		}
		c.memoryBytes -= int64(len(c.memory[oldest].Body))
		delete(c.memory, oldest)
	}
}

func (c *NZBCache) store(key string, entry cachedNZB) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keepMemory(key, entry)
	if c.maxDisk == 0 {
		return
	}
	raw, err := json.Marshal(entry)
	if err != nil || int64(len(raw)) > c.maxDisk {
		return
	}
	f, err := os.CreateTemp(c.dir, ".nzb-")
	if err != nil {
		slog.Warn("streaming NZB cache could not persist a validated grab")
		return
	}
	name := f.Name()
	defer os.Remove(name)
	_, writeErr := f.Write(raw)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil || os.Rename(name, filepath.Join(c.dir, key+".json")) != nil {
		slog.Warn("streaming NZB cache could not persist a validated grab")
		return
	}
	c.pruneDisk()
}

// Only this cache's fixed-length hashed JSON records are eligible for eviction.
func (c *NZBCache) pruneDisk() {
	entries, _ := os.ReadDir(c.dir)
	type file struct {
		name string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	for _, entry := range entries {
		name := entry.Name()
		if len(name) != 69 || !strings.HasSuffix(name, ".json") {
			continue
		}
		if _, err := hex.DecodeString(strings.TrimSuffix(name, ".json")); err != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if c.now().Sub(info.ModTime()) >= c.ttl {
			_ = os.Remove(filepath.Join(c.dir, name))
			continue
		}
		files = append(files, file{name, info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, file := range files {
		if total <= c.maxDisk {
			break
		}
		if os.Remove(filepath.Join(c.dir, file.name)) == nil {
			total -= file.size
		}
	}
}

// knownHash only uses a validated, fresh memory entry. Never read every
// disk-cached NZB to assemble a list, or infer equality from a release name.
func (c *NZBCache) knownHash(source string) [sha256.Size]byte {
	digest := sha256.Sum256([]byte(source))
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.memory[hex.EncodeToString(digest[:])]; ok && c.now().Sub(entry.At) < c.ttl {
		return entry.bodyHash
	}
	return [sha256.Size]byte{}
}
