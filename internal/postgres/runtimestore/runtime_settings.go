package runtimestore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// RuntimeSetting reads one owner setting into target. It reports false, and
// leaves target unchanged, when the setting was never saved.
func (store *RuntimeSettings) RuntimeSetting(ctx context.Context, key string, target any) (bool, error) {
	var raw []byte
	err := store.Pool.QueryRow(ctx, `SELECT value FROM runtime_settings WHERE key=$1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, target)
}

// SetRuntimeSetting saves one owner setting.
func (store *RuntimeSettings) SetRuntimeSetting(ctx context.Context, key string, value any, now time.Time) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = store.Pool.Exec(ctx, `INSERT INTO runtime_settings(key, value, updated_at) VALUES($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=EXCLUDED.updated_at`, key, raw, now.UTC())
	return err
}
