package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

// decryptKeys are the keys to try on a backup: the one in the key file, then
// BACKUP_ENCRYPTION_KEY. A new server has already made its own key file when
// the owner sets the saved key from the old one, and that key opens the backup.
func decryptKeys() ([][]byte, error) {
	keys := [][]byte{}
	var invalid error
	add := func(text string) {
		if text = strings.TrimSpace(text); text == "" {
			return
		}
		key, err := backups.ParseKey(text)
		if err != nil {
			invalid = err
			return
		}
		keys = append(keys, key)
	}
	fromFile, _ := secretFromFile(backups.KeyReference)
	add(fromFile)
	if own := strings.TrimSpace(os.Getenv(backups.KeyReference)); own != fromFile {
		add(own)
	}
	if len(keys) == 0 {
		if invalid != nil {
			return nil, invalid
		}
		return nil, errors.New("BACKUP_ENCRYPTION_KEY is required")
	}
	return keys, nil
}

// decryptWithAny decrypts source with the first key that opens it, writing
// each attempt over the last. The error is the last key's.
func decryptWithAny(output *os.File, source io.ReadSeeker, keys [][]byte) error {
	var err error
	for _, key := range keys {
		if _, err = source.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err = output.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err = output.Truncate(0); err != nil {
			return err
		}
		if err = backups.Decrypt(output, source, key); err == nil {
			return nil
		}
	}
	return err
}

func decryptBackup(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: media-manager backup-decrypt <encrypted.mmbak> <output.dump>")
	}
	keys, err := decryptKeys()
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
	decryptErr := decryptWithAny(temporary, source, keys)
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
