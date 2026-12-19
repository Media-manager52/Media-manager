package stremio

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type streamEntry struct {
	release        usenetRelease
	ready          bool
	verified       bool
	size           int64
	completeSeries bool
	groupRank      int
	speechRank     int
}

const (
	healthVersion     = 3
	maxUsenetStreams  = 8
	blockedReleaseTTL = 2 * time.Hour
	// Missing Usenet articles do not come back, so a release AltMount could
	// not assemble stays hidden far longer than a transient failure.
	deadReleaseTTL   = 7 * 24 * time.Hour
	probedReleaseTTL = 6 * time.Hour
)

var preparedSuffix = regexp.MustCompile(`(?i)\.mm-[0-9a-f]+$`)
var camTag = regexp.MustCompile(`(?i)(^|[.\s_-])(cam|camrip|ts|telesync|tele-sync|hdcam|hdts)([.\s_-]|$)`)
var hdrTag = regexp.MustCompile(`(?i)(^|[.\s_-])hdr(10\+?|10plus)?([.\s_-]|$)`)
var dolbyVisionTag = regexp.MustCompile(`(?i)(^|[.\s_-])(dv|dovi)([.\s_-]|$)|dolby[\s.]*vision`)
var hlgTag = regexp.MustCompile(`(?i)(^|[.\s_-])hlg([.\s_-]|$)`)
var webTag = regexp.MustCompile(`(?i)(^|[.\s_-])web([.\s_-]|$)`)
var multiSeasonTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]*-[.\s_-]*(?:S)?[0-9]{1,3}(?:[.\s_-]|$)`)

func releaseTitleFromURL(raw string) string {
	prepared, ok := preparedPath(raw)
	if !ok {
		return ""
	}
	cleaned := strings.TrimPrefix(prepared, "/")
	return preparedSuffix.ReplaceAllString(path.Base(path.Dir(cleaned)), "")
}
func danishSubtitleEvidence(label string) bool {
	return strings.Contains(label, "Indexer reported") || strings.Contains(label, "Verified")
}
func subtitleEvidenceRank(label string) int {
	switch {
	case strings.Contains(label, "Indexer reported") || strings.Contains(label, "Verified"):
		return 3
	case strings.Contains(label, "Release tag"):
		return 2
	case strings.Contains(label, "Conflicting"):
		return 0
	case strings.Contains(label, "Not listed by indexer"):
		return -1
	default:
		return 1
	}
}
func (u *usenetService) loadPreparedTitles() {
	entries, err := os.ReadDir(u.a.cfg.UsenetStateDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(u.a.cfg.UsenetStateDir, entry.Name()))
		if err != nil {
			continue
		}
		var p preparedStream
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		// Expired completed or failed per-choice records are pruned from disk
		// on startup; interrupted-preparation markers (URL=="" && Error=="")
		// stay intact so a restart cannot repeat an interrupted grab.
		nameID := strings.TrimSuffix(entry.Name(), ".json")
		if releaseIDPattern.MatchString(nameID) && (p.URL != "" || p.Error != "") && time.Since(p.At) > 24*time.Hour {
			_ = os.Remove(filepath.Join(u.a.cfg.UsenetStateDir, entry.Name()))
			continue
		}
		if p.URL == "" || p.Error != "" {
			continue
		}
		prepared, ok := preparedPath(p.URL)
		if !ok || u.isBlocked(fileHealthKey(prepared)) {
			continue
		}
		if prepared != p.URL {
			// Rewrite state from before Media Manager prepared streams, so
			// AltMount's download key does not stay on disk.
			p.URL = prepared
			if scrubbed, err := json.Marshal(p); err == nil {
				target := filepath.Join(u.a.cfg.UsenetStateDir, entry.Name())
				if os.WriteFile(target+".tmp", scrubbed, 0600) == nil {
					_ = os.Rename(target+".tmp", target)
				}
			}
		}
		if p.Choice != nil && (p.Choice.SeasonPack || isSeasonPack(p.Choice.Release)) {
			continue
		}
		if title := releaseTitleFromURL(p.URL); title != "" && !isSeasonPack(title) {
			u.rememberPreparedLocked(title, p.URL)
		}
	}
}
