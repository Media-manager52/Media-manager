package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

const viewerTokenPurpose = "streaming-viewer-token"

type pgViewerBackend struct {
	store   *postgres.Store
	secrets *integrationsecrets.Service
}

func newPGViewerBackend(store *postgres.Store, secrets *integrationsecrets.Service) stremio.ViewerBackend {
	if store == nil || secrets == nil {
		return nil
	}
	return &pgViewerBackend{store: store, secrets: secrets}
}

func mapViewerError(err error) error {
	switch {
	case errors.Is(err, postgres.ErrStreamingViewerExists):
		return stremio.ErrViewerExists
	case errors.Is(err, postgres.ErrStreamingViewerNotFound):
		return stremio.ErrViewerNotFound
	case errors.Is(err, postgres.ErrStreamingViewerInvalid):
		return stremio.ErrViewerInvalid
	default:
		return err
	}
}

func (backend *pgViewerBackend) sealViewer(viewer stremio.Viewer, now time.Time) (postgres.StreamingViewerRecord, error) {
	id := uuid.NewV7()
	if viewer.ID != "" {
		var err error
		id, err = uuid.Parse(viewer.ID)
		if err != nil {
			return postgres.StreamingViewerRecord{}, stremio.ErrViewerInvalid
		}
	}
	sum := sha256.Sum256([]byte(viewer.Token))
	sealed, err := backend.secrets.SealScoped(viewerTokenPurpose, id.String(), viewer.Token)
	if err != nil {
		return postgres.StreamingViewerRecord{}, fmt.Errorf("seal viewer token: %w", err)
	}
	createdAt := viewer.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	return postgres.StreamingViewerRecord{
		ID:                   id,
		Name:                 viewer.Name,
		Profile:              viewer.Profile,
		TokenHash:            sum[:],
		TokenCiphertext:      sealed,
		DolbyVision:          viewer.DolbyVision,
		Device:               viewer.Device,
		Language:             viewer.Language,
		ExpiresAt:            viewer.ExpiresAt,
		MaxConcurrentStreams: viewer.MaxConcurrentStreams,
		CreatedAt:            createdAt,
		UpdatedAt:            now,
	}, nil
}

func (backend *pgViewerBackend) openViewer(rec postgres.StreamingViewerRecord) (stremio.Viewer, error) {
	token, err := backend.secrets.OpenScoped(viewerTokenPurpose, rec.ID.String(), rec.TokenCiphertext)
	if err != nil {
		return stremio.Viewer{}, fmt.Errorf("decrypt viewer %q token: %w", rec.Name, err)
	}
	sum := sha256.Sum256([]byte(token))
	if !bytes.Equal(sum[:], rec.TokenHash) {
		return stremio.Viewer{}, fmt.Errorf("viewer %q token hash mismatch", rec.Name)
	}
	viewer := viewerWithoutAddress(rec)
	viewer.Token = token
	return viewer, nil
}

func viewerWithoutAddress(rec postgres.StreamingViewerRecord) stremio.Viewer {
	return stremio.Viewer{
		ID: rec.ID.String(), Name: rec.Name,
		Profile:              rec.Profile,
		CreatedAt:            rec.CreatedAt,
		DolbyVision:          rec.DolbyVision,
		Device:               rec.Device,
		Language:             rec.Language,
		MaxConcurrentStreams: rec.MaxConcurrentStreams,
		ExpiresAt:            rec.ExpiresAt,
	}
}

// viewerOrLocked opens a person's record. An address sealed with another key
// (a database restored without its secret-encryption.key) cannot be read: the
// person is kept without an address, so everything else works and the owner
// can give them a new one, or put the old key back.
func (backend *pgViewerBackend) viewerOrLocked(rec postgres.StreamingViewerRecord) stremio.Viewer {
	viewer, err := backend.openViewer(rec)
	if err != nil {
		viewer = viewerWithoutAddress(rec)
	}
	return viewer
}

func (backend *pgViewerBackend) Load(ctx context.Context) (stremio.ViewerState, error) {
	records, err := backend.store.ListStreamingViewers(ctx)
	if err != nil {
		return stremio.ViewerState{}, err
	}
	settings, err := backend.store.GetStreamingAddonSettings(ctx)
	if err != nil {
		return stremio.ViewerState{}, err
	}
	viewers := make([]stremio.Viewer, 0, len(records))
	locked := 0
	for _, rec := range records {
		viewer := backend.viewerOrLocked(rec)
		if viewer.Token == "" {
			locked++
		}
		viewers = append(viewers, viewer)
	}
	if locked > 0 {
		slog.Error("personal addresses cannot be read with this server's key; put the earlier secret-encryption.key back, or give each person a new address on the website", "people", locked, "of", len(records))
	}
	return stremio.ViewerState{
		Viewers:             viewers,
		SharedLinksDisabled: settings.SharedLinksDisabled,
	}, nil
}

func (backend *pgViewerBackend) ImportLegacy(ctx context.Context, state stremio.ViewerState) (int, bool, error) {
	now := time.Now().UTC()
	records := make([]postgres.StreamingViewerRecord, 0, len(state.Viewers))
	for _, viewer := range state.Viewers {
		if viewer.Token == "" {
			continue
		}
		rec, err := backend.sealViewer(viewer, now)
		if err != nil {
			return 0, false, err
		}
		records = append(records, rec)
	}
	return backend.store.ImportLegacyStreamingViewers(ctx, records, state.SharedLinksDisabled, now)
}

func (backend *pgViewerBackend) Add(ctx context.Context, viewer stremio.Viewer) error {
	rec, err := backend.sealViewer(viewer, time.Now().UTC())
	if err != nil {
		return err
	}
	_, err = backend.store.CreateStreamingViewer(ctx, rec)
	return mapViewerError(err)
}

func (backend *pgViewerBackend) Update(ctx context.Context, currentName string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time) (stremio.Viewer, error) {
	rec, err := backend.store.UpdateStreamingViewer(ctx, currentName, newName, dolbyVision, device, maxStreams, profile, expiresAt, time.Now().UTC())
	if err != nil {
		return stremio.Viewer{}, mapViewerError(err)
	}
	return backend.viewerOrLocked(rec), nil
}

func (backend *pgViewerBackend) UpdateLanguage(ctx context.Context, currentName, language string) (stremio.Viewer, error) {
	rec, err := backend.store.SetStreamingViewerLanguage(ctx, currentName, language, time.Now().UTC())
	if err != nil {
		return stremio.Viewer{}, mapViewerError(err)
	}
	return backend.viewerOrLocked(rec), nil
}

func (backend *pgViewerBackend) Remove(ctx context.Context, name string) error {
	return mapViewerError(backend.store.DeleteStreamingViewer(ctx, name, time.Now().UTC()))
}

func (backend *pgViewerBackend) SetSharedLinksDisabled(ctx context.Context, disabled bool) error {
	return backend.store.SetStreamingSharedLinksDisabled(ctx, disabled, time.Now().UTC())
}

func (backend *pgViewerBackend) Rotate(ctx context.Context, viewer stremio.Viewer) (stremio.Viewer, error) {
	sealed, err := backend.sealViewer(viewer, time.Now().UTC())
	if err != nil {
		return stremio.Viewer{}, err
	}
	rec, err := backend.store.RotateStreamingViewerToken(ctx, sealed.ID, sealed.TokenHash, sealed.TokenCiphertext, time.Now().UTC())
	if err != nil {
		return stremio.Viewer{}, mapViewerError(err)
	}
	return backend.openViewer(rec)
}
