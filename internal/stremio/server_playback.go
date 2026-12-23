package stremio

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"
)

// NewServer loads the addon's settings (STREMIO_*), starts its background
// work (catalog reloads, the episode schedule) until ctx ends, and returns
// the HTTP server to run. The server has no write timeout: playback streams
// for as long as the film runs.
// Server is the running addon: its HTTP server, its install links, and what
// Media Manager's website shows and changes (playback, viewers).
type Server struct {
	// bans stores owner release bans (nil without PostgreSQL).
	bans     ReleaseBanBackend
	failures ReleaseFailureBackend
	support  SupportBackend
	profiles []*addon
	ctx      context.Context
	secrets  Secrets
	HTTP     *http.Server
	Links    Links
	tracker  *playbackTracker
	viewers  *viewerStore
	bases    map[string]string // profile ("main", "kids") -> public base URL

	// premeasureTonightAt rate-limits the owner's "Klargør til i aften"
	// trigger; premeasureTonightClock is time.Now unless tests set it.
	premeasureTonightMu    sync.Mutex
	premeasureTonightAt    time.Time
	premeasureTonightClock func() time.Time
}

// ViewerLink is a viewer with the address it installs the addon with.
type ViewerLink struct {
	Name        string `json:"name"`
	Profile     string `json:"profile"`
	ManifestURL string `json:"manifest_url"`
	// PortalURL is the person's own page (Min side): install help, their TV
	// preferences and what they watched. It carries the personal token.
	PortalURL string    `json:"portal_url"`
	CreatedAt time.Time `json:"created_at"`
	// DolbyVision is "yes", "no" or "" (not known): whether the person's
	// TV shows Dolby Vision.
	DolbyVision          string `json:"dolby_vision"`
	Device               string `json:"device"`
	Language             string `json:"language"`
	MaxConcurrentStreams int    `json:"max_concurrent_streams,omitempty"`
	// ExpiresAt is when a guest pass stops working (absent: no end).
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// NeedsNewAddress is set when the saved address cannot be read with this
	// server's key (a restored database without its key). ManifestURL and
	// PortalURL are then empty until the owner makes a new address.
	NeedsNewAddress bool `json:"needs_new_address,omitempty"`
}

// Played reports whether anything was played lately. Unlike Playback it knows
// what stopped a moment ago, which is not in the history yet.
func (server *Server) Played() bool {
	live, history := server.tracker.snapshot()
	return len(live)+len(history) > 0
}

// Playback returns the live sessions (newest first) and optionally the finished ones.
func (server *Server) Playback(liveOnly bool) (live, history []PlaybackSession) {
	return server.tracker.liveView(liveOnly)
}

// PlaybackShield reports whether the live QoS Playback Shield is enabled and
// currently throttling background premeasure/probe bursts.
func (server *Server) PlaybackShield() PlaybackShieldStatus {
	if server == nil {
		return PlaybackShieldStatus{}
	}
	return server.tracker.shieldStatus()
}

// PersistQueues reports the durable-write queues' depth and cumulative drop
// and failure counters for the owner health view.
func (server *Server) PersistQueues() []PersistQueueStats {
	if server == nil {
		return []PersistQueueStats{}
	}
	out := make([]PersistQueueStats, 0, 4)
	if server.tracker != nil {
		waitCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		if server.tracker.lockContext(waitCtx) {
			playback := server.tracker.writer
			sharing := server.tracker.sharing.writer
			server.tracker.mu.Unlock()
			if playback != nil {
				out = append(out, playback.snapshot())
			}
			if sharing != nil {
				out = append(out, sharing.snapshot())
			}
		}
		cancel()
	}
	for _, profile := range server.profiles {
		if profile != nil && profile.usenet != nil && profile.usenet.healthWriter != nil {
			out = append(out, profile.usenet.healthWriter.snapshot())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// TerminatePlayback immediately aborts active transfers for sessionID and
// prevents immediate client reconnects for a brief cooldown.
func (server *Server) TerminatePlayback(sessionID string) (bool, int) {
	if server == nil || server.tracker == nil {
		return false, 0
	}
	return server.tracker.terminate(sessionID)
}

// FlushPlayback writes active playback sessions and drains pending release
// health updates to durable storage during graceful shutdown.
func (server *Server) FlushPlayback() {
	if server == nil {
		return
	}
	server.tracker.flush()
	for _, profile := range server.profiles {
		if profile != nil && profile.usenet != nil {
			profile.usenet.flushHealth()
		}
	}
}
