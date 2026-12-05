package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/mcpserver"
)

// healthcheck asks the running server's liveness endpoint (HEALTHCHECK_URL,
// by default the local API) and fails unless it answers 200.
func healthcheck() error {
	endpoint := os.Getenv("HEALTHCHECK_URL")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080/health/live"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(endpoint)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned HTTP %d", response.StatusCode)
	}
	return nil
}

// runMCP serves the Model Context Protocol over stdio for AI clients. It is
// an HTTP client of the local API, so every server-side guard still applies.
// Logs go to stderr; stdout carries only the protocol.
func runMCP() error {
	baseURL := os.Getenv("MEDIA_MANAGER_MCP_URL")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	return mcpserver.Run(context.Background(), os.Stdin, os.Stdout, mcpserver.Config{BaseURL: baseURL, Token: optionalSecret("OWNER_TOKEN"), Version: version})
}

func decryptBackup(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: media-manager backup-decrypt <encrypted.mmbak> <output.dump>")
	}
	keyText := optionalSecret(backups.KeyReference)
	if keyText == "" {
		return errors.New("BACKUP_ENCRYPTION_KEY is required")
	}
	key, err := backups.ParseKey(keyText)
	if err != nil {
		return err
	}
	inputPath, outputPath := args[0], args[1]
	inputInfo, err := os.Stat(inputPath)
	if err != nil {
		return fmt.Errorf("stat encrypted backup: %w", err)
	}
	if outputInfo, statErr := os.Stat(outputPath); statErr == nil && os.SameFile(inputInfo, outputInfo) {
		return errors.New("encrypted input and decrypted output must be different files")
	}
	source, err := os.Open(inputPath)
	if err != nil {
		return fmt.Errorf("open encrypted backup: %w", err)
	}
	defer source.Close()
	// Decrypt to a same-directory temporary file and rename only after the
	// authenticated stream and sync complete. A tampered/truncated backup must
	// not leave a partially plaintext dump at the requested path.
	temporary, err := os.CreateTemp(filepath.Dir(outputPath), ".media-manager-backup-*.dump")
	if err != nil {
		return fmt.Errorf("create temporary decrypted dump: %w", err)
	}
	temporaryPath := temporary.Name()
	removeTemporary := true
	defer func() {
		if removeTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("secure temporary decrypted dump: %w", err)
	}
	decryptErr := backups.Decrypt(temporary, source, key)
	syncErr := temporary.Sync()
	closeErr := temporary.Close()
	if decryptErr != nil {
		return fmt.Errorf("decrypt backup: %w", decryptErr)
	}
	if syncErr != nil {
		return fmt.Errorf("sync decrypted dump: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close decrypted dump: %w", closeErr)
	}
	if err := os.Rename(temporaryPath, outputPath); err != nil {
		return fmt.Errorf("publish decrypted dump: %w", err)
	}
	removeTemporary = false
	return nil
}
