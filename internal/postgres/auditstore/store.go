// Package auditstore records Plex, AltMount and Usenet configuration actions and serializes server edits.
package auditstore

import "github.com/jackc/pgx/v5/pgxpool"

// IntegrationAudit shares the owning store's pool and never closes it.
type IntegrationAudit struct{ Pool *pgxpool.Pool }
