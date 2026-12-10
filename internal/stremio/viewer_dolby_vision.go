package stremio

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Each person says whether their TV shows Dolby Vision. It matters for
// measured files with Dolby Vision profile 5, which have no HDR10 fallback:
// a TV or player without Dolby Vision shows them in purple and green.
//
//   - "yes": profile 5 is fine; such cards are neither marked nor moved.
//   - "no":  profile-5 cards are left out whenever the list has other cards.
//   - "":    not known (also the profile's shared link): profile-5 cards say
//     "Kræver Dolby Vision-tv" and come after copies every TV shows right.
const (
	DolbyVisionYes     = "yes"
	DolbyVisionNo      = "no"
	DolbyVisionUnknown = ""
)

// ValidDolbyVision reports whether value is a Dolby Vision choice.
func ValidDolbyVision(value string) bool {
	return value == DolbyVisionYes || value == DolbyVisionNo || value == DolbyVisionUnknown
}

// dolbyVisionCacheSuffixes are the cache variants of one title's list.
var dolbyVisionCacheSuffixes = []string{"", "|dv:yes", "|dv:no"}

// dolbyVisionCacheSuffix keeps lists built for different choices apart.
func dolbyVisionCacheSuffix(ctx context.Context) string {
	if choice := viewerFrom(ctx).DolbyVision; choice != DolbyVisionUnknown {
		return "|dv:" + choice
	}
	return ""
}

// applyDolbyVisionChoice adapts a stream list to the viewer's TV.
func applyDolbyVisionChoice(ctx context.Context, entries []streamEntry) []streamEntry {
	switch viewerFrom(ctx).DolbyVision {
	case DolbyVisionYes:
		out := make([]streamEntry, len(entries))
		for i, entry := range entries {
			if needsDolbyVision(entry.release) {
				entry.release = withoutDolbyVisionProfile(entry.release)
			}
			out[i] = entry
		}
		return out
	case DolbyVisionNo:
		kept := make([]streamEntry, 0, len(entries))
		for _, entry := range entries {
			if !needsDolbyVision(entry.release) {
				kept = append(kept, entry)
			}
		}
		if len(kept) > 0 {
			return kept
		}
	}
	return entries
}

// withoutDolbyVisionProfile drops the profile facts, so the card is shown
// and ordered like any Dolby Vision file.
func withoutDolbyVisionProfile(r usenetRelease) usenetRelease {
	facts := make([]releaseFact, 0, len(r.Facts))
	for _, fact := range r.Facts {
		if fact.Name != "dv_profile" && fact.Name != "dv_compatibility" {
			facts = append(facts, fact)
		}
	}
	r.Facts = facts
	return r
}

func viewerLink(base string, viewer Viewer) ViewerLink {
	return ViewerLink{Name: viewer.Name, Profile: viewer.Profile, ManifestURL: base + "/" + viewer.Token + "/manifest.json", CreatedAt: viewer.CreatedAt, DolbyVision: viewer.DolbyVision}
}

// setDolbyVision stores a person's Dolby Vision choice.
func (store *viewerStore) setDolbyVision(name, choice string) (Viewer, error) {
	if !ValidDolbyVision(choice) {
		return Viewer{}, ErrViewerInvalid
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	for i, existing := range store.viewers {
		if strings.EqualFold(existing.Name, strings.TrimSpace(name)) {
			next := append([]Viewer(nil), store.viewers...)
			next[i].DolbyVision = choice
			if err := store.saveListLocked(next); err != nil {
				return Viewer{}, fmt.Errorf("save viewers: %w", err)
			}
			store.viewers = next
			return next[i], nil
		}
	}
	return Viewer{}, ErrViewerNotFound
}

// SetViewerDolbyVision stores whether a person's TV shows Dolby Vision
// ("yes", "no" or "" for not known). Their next stream lists follow it.
func (server *Server) SetViewerDolbyVision(name, choice string) (ViewerLink, error) {
	viewer, err := server.viewers.setDolbyVision(name, choice)
	if err != nil {
		return ViewerLink{}, err
	}
	return viewerLink(server.bases[viewer.Profile], viewer), nil
}
