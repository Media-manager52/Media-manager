package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/media-manager/media-manager/internal/relay"
)

// runStreamRelay runs the small proxy in front of the Stremio/Nuvio addon
// that rides out Media Manager restarts (internal/relay). It needs no
// database and no secrets:
//
//	RELAY_LISTEN    address to listen on (default 127.0.0.1:28096)
//	RELAY_UPSTREAM  the addon (default http://127.0.0.1:28095)
//	RELAY_WINDOW    how long to wait for Media Manager to come back (default 2m)
func runStreamRelay() error {
	listen := os.Getenv("RELAY_LISTEN")
	if listen == "" {
		listen = "127.0.0.1:28096"
	}
	rawUpstream := os.Getenv("RELAY_UPSTREAM")
	if rawUpstream == "" {
		rawUpstream = "http://127.0.0.1:28095"
	}
	upstream, err := url.Parse(rawUpstream)
	if err != nil || upstream.Scheme == "" || upstream.Host == "" {
		return fmt.Errorf("RELAY_UPSTREAM %q is not an address", rawUpstream)
	}
	proxy := relay.New(upstream)
	proxy.Window = relay.ParseDuration(os.Getenv("RELAY_WINDOW"), 2*time.Minute)
	proxy.Log = slog.Default()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.Info("stream relay listening", "address", listen, "upstream", upstream.Host, "window", proxy.Window)
	return relay.Serve(ctx, listen, proxy)
}
