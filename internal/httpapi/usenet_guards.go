package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/postgres"
)

// keepsAnActiveUsenetServer refuses to turn off the last enabled server:
// without one AltMount cannot download anything.
func (server *Server) keepsAnActiveUsenetServer(ctx context.Context, writer http.ResponseWriter, client *acquisition.UsenetServerClient, id string) bool {
	servers, err := client.ListProviders(ctx)
	if err != nil {
		writeUsenetServerError(writer, err)
		return false
	}
	for _, candidate := range servers {
		if candidate.ID == id && candidate.Enabled && enabledUsenetServers(servers) == 1 {
			writeLastActiveUsenetServer(writer)
			return false
		}
	}
	return true
}

func enabledUsenetServers(servers []acquisition.UsenetServer) int {
	count := 0
	for _, candidate := range servers {
		if candidate.Enabled {
			count++
		}
	}
	return count
}

func writeLastActiveUsenetServer(writer http.ResponseWriter) {
	writeErrorHint(writer, http.StatusConflict, "usenet_server_last_active", "This is the only active Usenet server; without one nothing can be downloaded", "Add or turn on another Usenet server first.")
}

func (server *Server) auditUsenetServer(ctx context.Context, integrationID uuid.UUID, action string, audit postgres.UsenetServerAudit) {
	if err := server.store.RecordUsenetServerChange(ctx, integrationID, action, audit, time.Now().UTC()); err != nil {
		slog.WarnContext(ctx, "could not audit a Usenet server change", "action", action, "error", err)
	}
}

// validateUsenetServer checks what the owner typed before AltMount sees it.
// A new server needs host, port, username and password; a change checks only
// the fields it sets. Text fields are trimmed in place.
func validateUsenetServer(input *acquisition.UsenetServerInput, creating bool) string {
	trim := func(value *string) {
		if value != nil {
			*value = strings.TrimSpace(*value)
		}
	}
	trim(input.Name)
	trim(input.Host)
	trim(input.Username)
	trim(input.AccountExpirationDate)
	if creating {
		switch {
		case input.Host == nil || *input.Host == "":
			return "host is required"
		case input.Port == nil:
			return "port is required"
		case input.Username == nil || *input.Username == "":
			return "username is required"
		case input.Password == nil || *input.Password == "":
			return "password is required"
		}
		if input.MaxConnections == nil {
			connections := 10
			input.MaxConnections = &connections
		}
		if input.Enabled == nil {
			enabled := true
			input.Enabled = &enabled
		}
	}
	switch {
	case input.Name != nil && len(*input.Name) > 100:
		return "name is at most 100 characters"
	case input.Host != nil && !usenetHostPattern.MatchString(*input.Host):
		return "host must be the news server's name, such as news.example.com, without http:// or a port"
	case input.Port != nil && (*input.Port < 1 || *input.Port > 65535):
		return "port must be between 1 and 65535"
	case input.Username != nil && (*input.Username == "" || len(*input.Username) > 200):
		return "username cannot be empty"
	case input.Password != nil && len(*input.Password) > 200:
		return "password is at most 200 characters"
	case input.MaxConnections != nil && (*input.MaxConnections < 1 || *input.MaxConnections > 500):
		return "max_connections must be between 1 and 500"
	case input.QuotaBytes != nil && *input.QuotaBytes < 0:
		return "quota_bytes cannot be negative"
	case input.QuotaPeriodHours != nil && (*input.QuotaPeriodHours < 0 || *input.QuotaPeriodHours > 24*366):
		return "quota_period_hours must be between 0 and 8784"
	case input.AccountExpirationDate != nil && *input.AccountExpirationDate != "" && !validUsenetDate(*input.AccountExpirationDate):
		return "account_expiration_date must be a date such as 2027-01-31"
	}
	return ""
}

func validUsenetDate(value string) bool {
	if !usenetDatePattern.MatchString(value) {
		return false
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

// changedUsenetFields names the fields a change set, for the audit trail. A
// new password is recorded as "password", never its value.
func changedUsenetFields(input acquisition.UsenetServerInput) []string {
	fields := []string{}
	add := func(set bool, name string) {
		if set {
			fields = append(fields, name)
		}
	}
	add(input.Name != nil, "name")
	add(input.Host != nil, "host")
	add(input.Port != nil, "port")
	add(input.Username != nil, "username")
	add(input.Password != nil && *input.Password != "", "password")
	add(input.MaxConnections != nil, "max_connections")
	add(input.TLS != nil, "tls")
	add(input.InsecureTLS != nil, "insecure_tls")
	add(input.Enabled != nil, "enabled")
	add(input.IsBackupProvider != nil, "is_backup_provider")
	add(input.QuotaBytes != nil, "quota_bytes")
	add(input.QuotaPeriodHours != nil, "quota_period_hours")
	add(input.AccountExpirationDate != nil, "account_expiration_date")
	return fields
}
