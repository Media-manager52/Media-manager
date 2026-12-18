package prowlarrbackup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	ParserVersion        = "prowlarr-sqlite-v1"
	maximumBackupBytes   = 128 << 20
	maximumDatabaseBytes = 256 << 20
	maximumZipEntries    = 128
)

var (
	ErrInvalidBackup = errors.New("invalid Prowlarr backup")
	environmentToken = regexp.MustCompile(`[^A-Z0-9]+`)
)

type Candidate struct {
	Name               string          `json:"name"`
	Implementation     string          `json:"implementation"`
	BaseURL            string          `json:"base_url"`
	Categories         []int           `json:"categories"`
	SanitizedConfig    json.RawMessage `json:"sanitized_config"`
	SuggestedSecretRef string          `json:"suggested_secret_ref"`
	APIKey             string          `json:"api_key,omitempty"`
	ReviewState        string          `json:"review_state"`
	AttentionDetail    string          `json:"attention_detail,omitempty"`
}

type Result struct {
	SHA256     [32]byte    `json:"-"`
	Candidates []Candidate `json:"candidates"`
}

func Parse(ctx context.Context, backup []byte) (Result, error) {
	if len(backup) == 0 || len(backup) > maximumBackupBytes {
		return Result{}, ErrInvalidBackup
	}
	result := Result{SHA256: sha256.Sum256(backup)}
	archive, err := zip.NewReader(bytes.NewReader(backup), int64(len(backup)))
	if err != nil || len(archive.File) == 0 || len(archive.File) > maximumZipEntries {
		return Result{}, ErrInvalidBackup
	}
	var database *zip.File
	var total uint64
	for _, entry := range archive.File {
		total += entry.UncompressedSize64
		if total > maximumDatabaseBytes*2 || strings.ContainsRune(entry.Name, '\x00') {
			return Result{}, ErrInvalidBackup
		}
		if strings.EqualFold(filepath.Base(filepath.ToSlash(entry.Name)), "prowlarr.db") {
			if database != nil || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > maximumDatabaseBytes {
				return Result{}, ErrInvalidBackup
			}
			database = entry
		}
	}
	if database == nil {
		return Result{}, fmt.Errorf("%w: prowlarr.db is missing", ErrInvalidBackup)
	}
	reader, err := database.Open()
	if err != nil {
		return Result{}, ErrInvalidBackup
	}
	defer reader.Close()
	temporary, err := os.CreateTemp("", "media-manager-prowlarr-*.db")
	if err != nil {
		return Result{}, err
	}
	path := temporary.Name()
	defer os.Remove(path)
	defer temporary.Close()
	if err := temporary.Chmod(0o600); err != nil {
		return Result{}, err
	}
	written, err := io.Copy(temporary, io.LimitReader(reader, maximumDatabaseBytes+1))
	if err != nil || written <= 16 || written > maximumDatabaseBytes {
		return Result{}, ErrInvalidBackup
	}
	if err := temporary.Sync(); err != nil {
		return Result{}, err
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		return Result{}, err
	}
	header := make([]byte, 16)
	if _, err := io.ReadFull(temporary, header); err != nil || string(header) != "SQLite format 3\x00" {
		return Result{}, ErrInvalidBackup
	}
	if err := temporary.Close(); err != nil {
		return Result{}, err
	}

	databaseURL := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}).String()
	db, err := sql.Open("sqlite", databaseURL)
	if err != nil {
		return Result{}, ErrInvalidBackup
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	queryContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(queryContext); err != nil {
		return Result{}, ErrInvalidBackup
	}
	var quickCheck string
	if err := db.QueryRowContext(queryContext, `PRAGMA quick_check(1)`).Scan(&quickCheck); err != nil || !strings.EqualFold(quickCheck, "ok") {
		return Result{}, fmt.Errorf("%w: SQLite integrity check failed", ErrInvalidBackup)
	}
	table, columns, err := indexerTable(queryContext, db)
	if err != nil {
		return Result{}, err
	}
	result.Candidates, err = readCandidates(queryContext, db, table, columns)
	if err != nil {
		return Result{}, err
	}
	if len(result.Candidates) == 0 {
		return Result{}, fmt.Errorf("%w: no indexers were found", ErrInvalidBackup)
	}
	return result, nil
}
