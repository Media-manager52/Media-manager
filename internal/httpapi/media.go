package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	metadataservice "github.com/media-manager/media-manager/internal/metadata"
)

const metadataUnavailableMessage = "title search needs Plex, TMDB or Seerr: sign in with Plex or add a TMDB read access token under Settings → Connections"

// discovery returns the provider for title search: Seerr when it is
// connected, otherwise TMDB directly when a token is available, otherwise
// Plex's metadata service through the Plex connection.
func (server *Server) discovery(ctx context.Context) (metadataservice.DiscoveryProvider, bool) {
	if server.config.MetadataProvider != nil {
		return server.config.MetadataProvider, true
	}
	if server.config.TMDBDiscovery != nil && server.config.TMDBDiscovery.Configured(ctx) {
		return server.config.TMDBDiscovery, true
	}
	if server.config.PlexDiscovery != nil && server.config.PlexDiscovery.Configured(ctx) {
		return server.config.PlexDiscovery, true
	}
	return nil, false
}

func (server *Server) discoverySearch(writer http.ResponseWriter, request *http.Request) {
	provider, ok := server.discovery(request.Context())
	if !ok {
		writeError(writer, http.StatusServiceUnavailable, "metadata_unavailable", metadataUnavailableMessage)
		return
	}
	query := strings.TrimSpace(request.URL.Query().Get("query"))
	page, _ := strconv.Atoi(request.URL.Query().Get("page"))
	if page == 0 {
		page = 1
	}
	if len(query) < 2 || len(query) > 200 || page < 1 || page > 100 {
		writeError(writer, http.StatusBadRequest, "invalid_query", "query must contain 2 to 200 characters and page must be between 1 and 100")
		return
	}
	result, err := provider.Search(request.Context(), query, page)
	if err != nil {
		writeError(writer, http.StatusBadGateway, "metadata_error", "TMDB title search failed")
		return
	}
	filtered := result.Results[:0]
	for _, item := range result.Results {
		if item.ID > 0 && (item.MediaType == "movie" || item.MediaType == "tv") {
			filtered = append(filtered, item)
		}
	}
	result.Results = filtered
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
}

func (server *Server) discoveryMetadata(writer http.ResponseWriter, request *http.Request) {
	provider, ok := server.discovery(request.Context())
	if !ok {
		writeError(writer, http.StatusServiceUnavailable, "metadata_unavailable", metadataUnavailableMessage)
		return
	}
	kind := request.PathValue("kind")
	if kind != "movie" && kind != "tv" {
		writeError(writer, http.StatusBadRequest, "invalid_kind", "metadata kind must be movie or tv")
		return
	}
	tmdbID, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
	if err != nil || tmdbID <= 0 {
		writeError(writer, http.StatusBadRequest, "invalid_id", "TMDB ID is invalid")
		return
	}
	discovered, err := server.config.MetadataEnricher.Discover(request.Context(), provider, kind, tmdbID, time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusBadGateway, "metadata_error", "TMDB metadata lookup failed or could not be normalized safely")
		return
	}
	mediaKind, title, year, identities, enriched := discovered.Kind, discovered.Title, discovered.Year, discovered.Identities, discovered.Result
	response := discoveryDetail{Kind: mediaKind, Title: title, Year: year, Identities: identities, TMDBID: tmdbID, Metadata: enriched.Metadata, EnrichmentState: enriched.EnrichmentState, ProviderStates: enriched.ProviderStates}
	if rawSeason := request.URL.Query().Get("season"); rawSeason != "" {
		if kind != "tv" {
			writeError(writer, http.StatusBadRequest, "invalid_season", "season metadata is available only for TV")
			return
		}
		season, parseErr := strconv.ParseInt(rawSeason, 10, 16)
		if parseErr != nil || season < 0 {
			writeError(writer, http.StatusBadRequest, "invalid_season", "season number is invalid")
			return
		}
		details, detailsErr := provider.SeasonMetadata(request.Context(), tmdbID, int16(season))
		if detailsErr != nil {
			writeError(writer, http.StatusBadGateway, "metadata_error", "TMDB season metadata lookup failed")
			return
		}
		episodes := make([]discoveryEpisode, 0, len(details.Episodes))
		for _, episode := range details.Episodes {
			if episode.EpisodeNumber <= 0 {
				continue
			}
			episodes = append(episodes, discoveryEpisode{Number: episode.EpisodeNumber, ProviderID: "tmdb:" + strconv.FormatInt(episode.ID, 10), Title: episode.Name, AirDate: episode.AirDate})
		}
		response.Season = &discoverySeason{Number: details.SeasonNumber, Episodes: episodes}
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: response})
}
