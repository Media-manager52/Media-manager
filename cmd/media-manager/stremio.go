package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/media-manager/media-manager/internal/httpapi"
	"github.com/media-manager/media-manager/internal/stremio"
)

// handlerTransport answers HTTP requests by calling handler directly. The
// built-in Stremio addon talks to Media Manager's API through it: the same
// routes, checks and JSON as over the network, without a socket.
type handlerTransport struct {
	handler http.Handler
}

func (transport handlerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	inner := request.Clone(request.Context())
	inner.RequestURI = request.URL.RequestURI()
	inner.RemoteAddr = "127.0.0.1:0"
	if inner.Body == nil {
		inner.Body = http.NoBody
	}
	recorder := &responseRecorder{header: http.Header{}}
	transport.handler.ServeHTTP(recorder, inner)
	if request.Body != nil {
		_ = request.Body.Close()
	}
	status := recorder.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        recorder.header,
		Body:          io.NopCloser(bytes.NewReader(recorder.body.Bytes())),
		ContentLength: int64(recorder.body.Len()),
		Request:       request,
	}, nil
}

type responseRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (recorder *responseRecorder) Header() http.Header { return recorder.header }

func (recorder *responseRecorder) WriteHeader(status int) {
	if recorder.status == 0 {
		recorder.status = status
	}
}

func (recorder *responseRecorder) Write(data []byte) (int, error) {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return recorder.body.Write(data)
}

type stremioBackends struct {
	Viewers         stremio.ViewerBackend
	Playback        stremio.PlaybackBackend
	ReleaseHealth   stremio.ReleaseHealthBackend
	Library         stremio.LibraryBackend
	Support         stremio.SupportBackend
	Watchlist       stremio.WatchlistBackend
	ReleaseBans     stremio.ReleaseBanBackend
	ReleaseFailures stremio.ReleaseFailureBackend
	Insights        stremio.MeasurementInsightsBackend
	Sharing         stremio.SharingBackend
	LimitRefusals   stremio.StreamLimitRefusalBackend
	Lanes           stremio.LanePauseBackend
}

// startStremioAddon runs the built-in addon on its own listener when
// STREMIO_ADDON_TOKEN is set. It has its own server because playback streams
// for hours, longer than the API's write timeout allows.
func startStremioAddon(ctx context.Context, api http.Handler, ownerToken, playerToken string, secrets stremio.Secrets, backends stremioBackends, info *httpapi.StremioAddon) (*stremio.Server, func(), error) {
	if !stremio.Enabled() {
		return nil, func() {}, nil
	}
	token := playerToken
	if token == "" {
		token = ownerToken
	}
	if backends.Viewers == nil {
		slog.Warn("secret encryption key is not configured; Stremio viewers remain in viewers.json instead of PostgreSQL")
	}
	addon, err := stremio.NewServer(ctx, stremio.Options{
		Transport:                  handlerTransport{handler: api},
		Token:                      token,
		Secrets:                    secrets,
		ViewerBackend:              backends.Viewers,
		PlaybackBackend:            backends.Playback,
		LimitRefusalBackend:        backends.LimitRefusals,
		SupportBackend:             backends.Support,
		WatchlistBackend:           backends.Watchlist,
		ReleaseBanBackend:          backends.ReleaseBans,
		ReleaseFailureBackend:      backends.ReleaseFailures,
		ReleaseHealthBackend:       backends.ReleaseHealth,
		LibraryBackend:             backends.Library,
		MeasurementInsightsBackend: backends.Insights,
		SharingBackend:             backends.Sharing,
		LanePauseBackend:           backends.Lanes,
	})
	if err != nil {
		return nil, func() {}, err
	}
	server, links := addon.HTTP, addon.Links
	*info = httpapi.StremioAddon{Enabled: true, Version: links.Version, ManifestURL: links.ManifestURL, ConfigureURL: links.ConfigureURL, KidsManifestURL: links.KidsManifestURL, KidsConfigureURL: links.KidsConfigureURL}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("the Stremio addon stopped", "error", err)
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
		addon.FlushPlayback()
	}()
	return addon, func() { <-done }, nil
}
