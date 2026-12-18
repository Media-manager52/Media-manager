package postgres

import (
	"context"
	"encoding/json"
	"uuid"
)

func (store *Store) ListIntegrations(ctx context.Context) ([]Integration, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text,kind,name,enabled,is_default,config,COALESCE(secret_ref,''),created_at,updated_at FROM integration_instances ORDER BY kind,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Integration{}
	for rows.Next() {
		var item Integration
		var idText string
		var config []byte
		if err := rows.Scan(&idText, &item.Kind, &item.Name, &item.Enabled, &item.Default, &config, &item.SecretRef, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		item.Config = append(json.RawMessage(nil), config...)
		result = append(result, item)
	}
	return result, rows.Err()
}
