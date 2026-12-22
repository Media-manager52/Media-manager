package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

type tileHeroInput struct {
	// Hero is an https picture address shown behind the focused tile; empty removes it.
	Hero string `json:"hero"`
}

func tileError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, stremio.ErrCatalogMissing):
		writeError(w, http.StatusNotFound, "catalog_missing", "unknown profile")
	case errors.Is(err, stremio.ErrCatalogDisabled):
		writeError(w, http.StatusConflict, "collections_unavailable", "this profile keeps no collection art")
	case errors.Is(err, stremio.ErrTileMissing):
		writeError(w, http.StatusNotFound, "not_found", "no tile with that id")
	case errors.Is(err, stremio.ErrArtInvalid):
		writeError(w, http.StatusBadRequest, "invalid_picture", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "collections_unavailable", "the collection could not be read or saved")
	default:
		return false
	}
	return true
}

func (s *Server) listNuvioCollections(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	profile := r.PathValue("profile")
	collections, err := s.stremio.Collections(r.Context(), profile)
	if tileError(w, err) {
		return
	}
	// The addon serves own pictures on its own address, where the website may
	// not load them from. The time makes a replaced picture show at once.
	picture := func(tile, kind string, at time.Time) string {
		return fmt.Sprintf("/api/v1/system/nuvio-collections/%s/tiles/%s/%s?v=%d", url.PathEscape(profile), url.PathEscape(tile), kind, at.UnixMilli())
	}
	for _, collection := range collections {
		for i := range collection.Folders {
			tile := &collection.Folders[i]
			if tile.OwnCover {
				tile.Cover = picture(tile.ID, "cover", tile.CoverAt)
			}
			if tile.OwnLogo {
				tile.Logo = picture(tile.ID, "logo", tile.LogoAt)
			}
		}
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: collections})
}

func (s *Server) getTileArt(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	file, err := s.stremio.TileArt(r.PathValue("profile"), r.PathValue("tile"), r.PathValue("kind"))
	if tileError(w, err) {
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, file)
}

func (s *Server) putTileArt(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	picture, err := io.ReadAll(http.MaxBytesReader(w, r.Body, stremio.MaxArtBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_picture", stremio.ErrArtInvalid.Error())
		return
	}
	if tileError(w, s.stremio.SetTileArt(r.Context(), r.PathValue("profile"), r.PathValue("tile"), r.PathValue("kind"), picture)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteTileArt(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	if tileError(w, s.stremio.RemoveTileArt(r.Context(), r.PathValue("profile"), r.PathValue("tile"), r.PathValue("kind"))) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) putTileHero(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	var input tileHeroInput
	if err := decodeJSON(r, &input, 4<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be {\"hero\": \"https://…\"}")
		return
	}
	if tileError(w, s.stremio.SetTileHero(r.Context(), r.PathValue("profile"), r.PathValue("tile"), input.Hero)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
