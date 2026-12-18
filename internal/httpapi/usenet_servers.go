package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/postgres"
)

// Usenet servers are AltMount's NNTP providers, managed from Media Manager so
// the owner only types each news server's login. The servers and their
// passwords live in AltMount alone: Media Manager passes a password straight
// through, never stores, logs, audits or returns it, and shows only whether
// AltMount holds one.

type usenetServersView struct {
	AltMount usenetServersConnection    `json:"altmount"`
	Servers  []acquisition.UsenetServer `json:"servers"`
}

type usenetServersConnection struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type usenetServerOrderInput struct {
	IDs []string `json:"ids"`
}

type usenetServerTestResult struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
	RTTMs  int64  `json:"rtt_ms,omitempty"`
}

const usenetServerBodyLimit = 16 << 10

var (
	usenetHostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	usenetDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// usenetAltMount opens the AltMount connection the servers are managed
// through: the enabled default AltMount connection, or the only enabled one.
func (server *Server) usenetAltMount(writer http.ResponseWriter, request *http.Request) (postgres.Integration, *acquisition.UsenetServerClient, bool) {
	integrations, err := server.store.ListIntegrations(request.Context())
	if err != nil {
		writeDatabaseError(writer, err, "could not load integrations")
		return postgres.Integration{}, nil, false
	}
	var chosen []postgres.Integration
	for _, integration := range integrations {
		if integration.Kind == "altmount" && integration.Enabled {
			if integration.Default {
				chosen = []postgres.Integration{integration}
				break
			}
			chosen = append(chosen, integration)
		}
	}
	if len(chosen) != 1 {
		writeErrorHint(writer, http.StatusConflict, "altmount_not_configured", "Usenet servers are managed through AltMount, and no single enabled AltMount connection was found", "Add AltMount under Indstillinger → Forbindelser, enable it and make it the default.")
		return postgres.Integration{}, nil, false
	}
	client, err := acquisition.AltMountProviderClient(request.Context(), chosen[0], server.resolveSecret, nil)
	if err != nil {
		writeError(writer, http.StatusBadGateway, "altmount_unavailable", safeConnectionError(err))
		return postgres.Integration{}, nil, false
	}
	return chosen[0], client, true
}

// writeUsenetServerError turns AltMount's answer into Media Manager's error
// shape. AltMount's refusal reason is kept; it never carries a password.
func writeUsenetServerError(writer http.ResponseWriter, err error) {
	status, message, refused := acquisition.UsenetServerRefusal(err)
	switch {
	case errors.Is(err, acquisition.ErrInvalidUsenetServerID):
		writeError(writer, http.StatusBadRequest, "invalid_id", "Usenet server ID is invalid")
	case refused && status == http.StatusNotFound:
		writeError(writer, http.StatusNotFound, "not_found", "Usenet server was not found in AltMount")
	case refused && status >= 400 && status < 500:
		if message == "" {
			message = "AltMount refused the change"
		}
		writeError(writer, http.StatusUnprocessableEntity, "usenet_server_rejected", message)
	default:
		writeError(writer, http.StatusBadGateway, "altmount_unavailable", safeConnectionError(err))
	}
}

func usenetContext(request *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(request.Context(), 60*time.Second)
}

func (server *Server) listUsenetServers(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := usenetContext(request)
	defer cancel()
	integration, client, ok := server.usenetAltMount(writer, request.WithContext(ctx))
	if !ok {
		return
	}
	defer client.Logout(ctx)
	servers, err := client.ListProviders(ctx)
	if err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: usenetServersView{AltMount: usenetServersConnection{ID: integration.ID, Name: integration.Name}, Servers: servers}})
}
