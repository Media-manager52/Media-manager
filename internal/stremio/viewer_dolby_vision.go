package stremio

import (
	"context"
	"fmt"
	"sort"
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

// dolbyVisionCacheSuffix keeps lists built for different choices apart.
func dolbyVisionCacheSuffix(ctx context.Context) string {
	switch choice := viewerFrom(ctx).DolbyVision; choice {
	case DolbyVisionYes, DolbyVisionNo:
		return "|dv:" + choice
	}
	return ""
}

// applyDolbyVisionChoice adapts the indexer cards to a viewer whose TV shows
// Dolby Vision: profile 5 is then like any other file. (A viewer without
// Dolby Vision is handled on the whole list, see withoutDolbyVisionOnly.)
func applyDolbyVisionChoice(ctx context.Context, entries []streamEntry) []streamEntry {
	if viewerFrom(ctx).DolbyVision != DolbyVisionYes {
		return entries
	}
	out := make([]streamEntry, len(entries))
	for i, entry := range entries {
		if needsDolbyVision(entry.release) {
			entry.release = withoutDolbyVisionProfile(entry.release)
		}
		out[i] = entry
	}
	return out
}

// withoutDolbyVisionOnly leaves profile-5 cards out of a complete list
// (library, saved packs, shared Plex and indexer cards together) for a
// viewer whose TV has no Dolby Vision, unless nothing else would be left.
func (a *addon) withoutDolbyVisionOnly(ctx context.Context, streams []map[string]any) []map[string]any {
	if viewerFrom(ctx).DolbyVision != DolbyVisionNo || a.usenet == nil {
		return streams
	}
	kept := make([]map[string]any, 0, len(streams))
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		if _, id, found := strings.Cut(address, "/usenet/"); found && a.usenet.choice(id).needsDolbyVision {
			continue
		}
		kept = append(kept, stream)
	}
	if len(kept) == 0 {
		return streams
	}
	return kept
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
	link := ViewerLink{Name: viewer.Name, Profile: viewer.Profile, CreatedAt: viewer.CreatedAt, DolbyVision: viewer.DolbyVision, Device: viewer.Device, Language: viewer.Language, MaxConcurrentStreams: viewer.MaxConcurrentStreams, ExpiresAt: viewer.ExpiresAt}
	if viewer.Token == "" {
		link.NeedsNewAddress = true
		return link
	}
	link.ManifestURL = base + "/" + viewer.Token + "/manifest.json"
	link.PortalURL = base + "/" + viewer.Token + "/" + portalSegment
	return link
}

// update renames a person and/or sets their playback preferences under one
// lock and one save. A nil field is kept. The optional language pointer is
// variadic so older callers keep working unchanged.
func (store *viewerStore) update(name string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time, languagePreference ...*string) (Viewer, error) {
	var language *string
	if len(languagePreference) > 0 {
		language = languagePreference[0]
	}
	if device != nil && !ValidDevice(*device) {
		return Viewer{}, ErrViewerInvalid
	}
	if dolbyVision != nil && !ValidDolbyVision(*dolbyVision) {
		return Viewer{}, ErrViewerInvalid
	}
	if language != nil && !ValidLanguage(*language) {
		return Viewer{}, ErrViewerInvalid
	}
	if maxStreams != nil && !ValidMaxConcurrentStreams(*maxStreams) {
		return Viewer{}, ErrViewerInvalid
	}
	if profile != nil && !ValidViewerProfile(*profile) {
		return Viewer{}, ErrViewerInvalid
	}
	if newName != nil {
		trimmed := strings.TrimSpace(*newName)
		if !validViewerName(trimmed) {
			return Viewer{}, ErrViewerInvalid
		}
		newName = &trimmed
	}
	if store.backend != nil {
		store.writeMu.Lock()
		defer store.writeMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), viewerBackendTimeout)
		defer cancel()
		updated, err := store.backend.Update(ctx, strings.TrimSpace(name), newName, dolbyVision, device, maxStreams, profile, expiresAt)
		if err != nil {
			return Viewer{}, err
		}
		if language != nil {
			if backend, ok := store.backend.(ViewerLanguageBackend); ok {
				updated, err = backend.UpdateLanguage(ctx, updated.Name, *language)
				if err != nil {
					return Viewer{}, err
				}
			} else {
				updated.Language = *language
			}
		}
		store.mu.Lock()
		next := make([]Viewer, 0, len(store.viewers))
		replaced := false
		for _, existing := range store.viewers {
			if strings.EqualFold(existing.Name, strings.TrimSpace(name)) {
				next = append(next, updated)
				replaced = true
			} else {
				next = append(next, existing)
			}
		}
		if !replaced {
			next = append(next, updated)
		}
		store.replaceStateLocked(next, store.sharedLinksDisabled)
		store.mu.Unlock()
		return updated, nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.checkedAt = time.Time{}
	store.reloadLocked()
	index := -1
	for i, existing := range store.viewers {
		if strings.EqualFold(existing.Name, strings.TrimSpace(name)) {
			index = i
		} else if newName != nil && strings.EqualFold(existing.Name, *newName) {
			return Viewer{}, ErrViewerExists
		}
	}
	if index < 0 {
		return Viewer{}, ErrViewerNotFound
	}
	next := append([]Viewer(nil), store.viewers...)
	if newName != nil {
		next[index].Name = *newName
	}
	if dolbyVision != nil {
		next[index].DolbyVision = *dolbyVision
	}
	if device != nil {
		next[index].Device = *device
	}
	if language != nil {
		next[index].Language = *language
	}
	if maxStreams != nil {
		next[index].MaxConcurrentStreams = *maxStreams
	}
	if profile != nil {
		// Only Unge <-> Børn; see accountstore.sameAddon.
		if addonProfile(next[index].Profile) != addonProfile(*profile) {
			return Viewer{}, ErrViewerInvalid
		}
		next[index].Profile = *profile
	}
	if expiresAt != nil {
		next[index].ExpiresAt = nil
		if !expiresAt.IsZero() {
			at := expiresAt.UTC()
			next[index].ExpiresAt = &at
		}
	}
	updated := next[index]
	sort.SliceStable(next, func(i, j int) bool {
		return strings.ToLower(next[i].Name) < strings.ToLower(next[j].Name)
	})
	if err := store.saveListLocked(next); err != nil {
		return Viewer{}, fmt.Errorf("save viewers: %w", err)
	}
	store.replaceStateLocked(next, store.sharedLinksDisabled)
	return updated, nil
}

// UpdateViewer applies the supplied preferences and name in one save.
// Omitted fields keep their values. Earlier playback moves to a new name.
func (server *Server) UpdateViewer(name string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time) (ViewerLink, error) {
	viewer, err := server.viewers.update(name, newName, dolbyVision, device, maxStreams, profile, expiresAt)
	if err != nil {
		return ViewerLink{}, err
	}
	if newName != nil {
		server.tracker.renameViewer(viewer.ID, name, viewer.Name)
	}
	return viewerLink(server.bases[addonProfile(viewer.Profile)], viewer), nil
}

// UpdateViewerLanguage saves one person's language preference.
func (server *Server) UpdateViewerLanguage(name string, language *string) (ViewerLink, error) {
	viewer, err := server.viewers.update(name, nil, nil, nil, nil, nil, nil, language)
	if err != nil {
		return ViewerLink{}, err
	}
	return viewerLink(server.bases[addonProfile(viewer.Profile)], viewer), nil
}
