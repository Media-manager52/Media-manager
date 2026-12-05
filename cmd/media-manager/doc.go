// Command media-manager runs the Media Manager API, the outbox workers, the
// built-in Stremio/Nuvio addon and the administrative commands from one
// binary. Commands: serve (default), migrate, prune-observations, version,
// healthcheck, backup-decrypt and mcp.
//
// main.go picks the command; serve.go starts the server from the parts in
// settings.go (environment and keys), seerr_setup.go, metadata.go,
// backup.go, background.go (queue workers and periodic jobs) and stremio.go.
package main
