package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/postgres"
)

func (server *Server) refreshMediaMetadata(writer http.ResponseWriter, request *http.Request) {
	provider, ok := server.discovery(request.Context())
	if !ok {
		writeError(writer, http.StatusServiceUnavailable, "metadata_unavailable", metadataUnavailableMessage)
		return
	}
	mediaID, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	item, err := server.store.GetMedia(request.Context(), mediaID)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "media was not found")
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load media")
		return
	}
	var tmdbID int64
	for _, identity := range item.Identities {
		if identity.Namespace == "tmdb" && identity.State == catalog.IdentityVerified {
			tmdbID, _ = strconv.ParseInt(identity.Value, 10, 64)
			break
		}
	}
	if tmdbID <= 0 {
		writeError(writer, http.StatusUnprocessableEntity, "tmdb_identity_required", "metadata refresh requires a verified TMDB identity")
		return
	}
	providerKind := "movie"
	if item.Kind == catalog.KindSeries {
		providerKind = "tv"
	}
	providerMetadata, err := provider.Metadata(request.Context(), providerKind, tmdbID)
	if err != nil {
		writeError(writer, http.StatusBadGateway, "metadata_error", "TMDB metadata lookup failed")
		return
	}
	label := metadataservice.SourceLabel(provider)
	identities := append([]catalog.ExternalIdentity(nil), item.Identities...)
	if providerMetadata.ExternalIDs.TVDBID != nil && *providerMetadata.ExternalIDs.TVDBID > 0 && !identityNamespacePresent(identities, "tvdb") {
		identities = append(identities, catalog.ExternalIdentity{Namespace: "tvdb", Value: strconv.FormatInt(*providerMetadata.ExternalIDs.TVDBID, 10), State: catalog.IdentityVerified, Source: label})
	}
	if strings.TrimSpace(providerMetadata.ExternalIDs.IMDbID) != "" && !identityNamespacePresent(identities, "imdb") {
		identities = append(identities, catalog.ExternalIdentity{Namespace: "imdb", Value: providerMetadata.ExternalIDs.IMDbID, State: catalog.IdentityVerified, Source: label})
	}
	enricher := server.config.MetadataEnricher
	if enricher == nil {
		enricher = &metadataservice.Service{}
	}
	enriched, err := enricher.Build(request.Context(), item.Kind, tmdbID, providerMetadata, identities, time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusBadGateway, "metadata_error", "metadata response could not be normalized safely")
		return
	}
	updated, err := server.store.RefreshMediaMetadata(request.Context(), item.ID, enriched.Metadata, enriched.Identities, "owner", time.Now().UTC())
	if errors.Is(err, postgres.ErrIdentityNeedsAttention) {
		writeError(writer, http.StatusConflict, "identity_conflict", "provider identities conflict with the existing catalog")
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "metadata_persistence_failed", "metadata could not be persisted")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]any{"media": updated, "enrichment_state": enriched.EnrichmentState, "provider_states": enriched.ProviderStates}})
}

func identityNamespacePresent(identities []catalog.ExternalIdentity, namespace string) bool {
	for _, identity := range identities {
		if identity.Namespace == namespace {
			return true
		}
	}
	return false
}
