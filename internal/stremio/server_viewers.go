package stremio

import (
	"context"
	"strings"
	"time"
)

// Viewers lists the people with an own install address.
func (server *Server) Viewers() []ViewerLink {
	var links []ViewerLink
	for _, viewer := range server.viewers.list() {
		if base, ok := server.bases[addonProfile(viewer.Profile)]; ok {
			links = append(links, viewerLink(base, viewer))
		}
	}
	return links
}

// AddViewer gives a person an own install address for a profile.
func (server *Server) AddViewer(name, profile string, expiresAt *time.Time) (ViewerLink, error) {
	base, ok := server.bases[addonProfile(profile)]
	if !ok || !ValidViewerProfile(profile) {
		return ViewerLink{}, ErrViewerInvalid
	}
	viewer, err := server.viewers.add(name, profile, expiresAt)
	if err != nil {
		return ViewerLink{}, err
	}
	return viewerLink(base, viewer), nil
}

// RotateViewer gives a person a new address; the old one stops at once.
func (server *Server) RotateViewer(name string) (ViewerLink, error) {
	viewer, err := server.viewers.rotate(name)
	if err != nil {
		return ViewerLink{}, err
	}
	if server.tracker != nil {
		server.tracker.resolveSharing(viewer.ID, viewer.Name)
	}
	return viewerLink(server.bases[addonProfile(viewer.Profile)], viewer), nil
}

// RemoveViewer stops a person's address from working.
func (server *Server) RemoveViewer(name string) error {
	viewerID := ""
	viewerName := strings.TrimSpace(name)
	if server.viewers != nil {
		for _, viewer := range server.viewers.list() {
			if strings.EqualFold(viewer.Name, strings.TrimSpace(name)) {
				viewerID = viewer.ID
				break
			}
		}
	}
	if err := server.viewers.remove(name); err != nil {
		return err
	}
	if server.tracker != nil {
		server.tracker.resolveSharing(viewerID, viewerName)
	}
	return nil
}

// SharingAlerts lists personal links that streamed at the same time from two
// different public addresses. Only the owner routes expose this.
func (server *Server) SharingAlerts() []ViewerSharingAlert {
	if server == nil || server.tracker == nil {
		return nil
	}
	return server.tracker.SharingAlerts()
}

// SharedLinksEnabled reports whether the profile-wide shared links are allowed.
func (server *Server) SharedLinksEnabled() bool {
	if server == nil || server.viewers == nil {
		return true
	}
	return server.viewers.sharedLinksEnabled()
}

// SetSharedLinksEnabled turns the profile-wide shared links on or off.
func (server *Server) SetSharedLinksEnabled(enabled bool) error {
	if server == nil || server.viewers == nil {
		return nil
	}
	return server.viewers.setSharedLinksEnabled(enabled)
}

// ClearSharedPlaybackHistory removes finished playback entries recorded on a
// shared profile link and reports how many rows were removed once durable
// deletion succeeds.
func (server *Server) ClearSharedPlaybackHistory(ctx context.Context) (int, error) {
	if server == nil || server.tracker == nil {
		return 0, nil
	}
	return server.tracker.clearSharedHistory(ctx)
}
