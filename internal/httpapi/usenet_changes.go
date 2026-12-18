package httpapi

import (
	"net/http"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/postgres"
)

func (server *Server) createUsenetServer(writer http.ResponseWriter, request *http.Request) {
	var input acquisition.UsenetServerInput
	if err := decodeJSON(request, &input, usenetServerBodyLimit); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be one Usenet server")
		return
	}
	if message := validateUsenetServer(&input, true); message != "" {
		writeError(writer, http.StatusBadRequest, "invalid_usenet_server", message)
		return
	}
	ctx, cancel := usenetContext(request)
	defer cancel()
	integration, client, ok := server.usenetAltMount(writer, request.WithContext(ctx))
	if !ok {
		return
	}
	defer client.Logout(ctx)
	unlock, err := server.store.LockUsenetServerChanges(ctx, integration.ID)
	if err != nil {
		writeDatabaseError(writer, err, "could not lock Usenet server settings")
		return
	}
	defer unlock()
	defer server.forgetUsenetStep()
	created, err := client.CreateProvider(ctx, input)
	if err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	unlock() // Release the connection before the separate audit write.
	server.auditUsenetServer(ctx, integration.ID, postgres.UsenetServerCreated, postgres.UsenetServerAudit{ServerID: created.ID, Host: created.Host, Name: created.Name})
	writeJSON(writer, http.StatusCreated, dataEnvelope{Data: created})
}

func (server *Server) updateUsenetServer(writer http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	var input acquisition.UsenetServerInput
	if err := decodeJSON(request, &input, usenetServerBodyLimit); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be the Usenet server fields to change")
		return
	}
	if message := validateUsenetServer(&input, false); message != "" {
		writeError(writer, http.StatusBadRequest, "invalid_usenet_server", message)
		return
	}
	ctx, cancel := usenetContext(request)
	defer cancel()
	integration, client, ok := server.usenetAltMount(writer, request.WithContext(ctx))
	if !ok {
		return
	}
	defer client.Logout(ctx)
	unlock, err := server.store.LockUsenetServerChanges(ctx, integration.ID)
	if err != nil {
		writeDatabaseError(writer, err, "could not lock Usenet server settings")
		return
	}
	defer unlock()
	if input.Enabled != nil && !*input.Enabled {
		if !server.keepsAnActiveUsenetServer(ctx, writer, client, id) {
			return
		}
	}
	defer server.forgetUsenetStep()
	updated, err := client.UpdateProvider(ctx, id, input)
	if err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	unlock() // Release the connection before the separate audit write.
	server.auditUsenetServer(ctx, integration.ID, postgres.UsenetServerChanged, postgres.UsenetServerAudit{ServerID: updated.ID, Host: updated.Host, Name: updated.Name, Fields: changedUsenetFields(input)})
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: updated})
}

func (server *Server) deleteUsenetServer(writer http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	ctx, cancel := usenetContext(request)
	defer cancel()
	integration, client, ok := server.usenetAltMount(writer, request.WithContext(ctx))
	if !ok {
		return
	}
	defer client.Logout(ctx)
	unlock, err := server.store.LockUsenetServerChanges(ctx, integration.ID)
	if err != nil {
		writeDatabaseError(writer, err, "could not lock Usenet server settings")
		return
	}
	defer unlock()
	servers, err := client.ListProviders(ctx)
	if err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	var removed *acquisition.UsenetServer
	for index := range servers {
		if servers[index].ID == id {
			removed = &servers[index]
		}
	}
	if removed == nil {
		writeError(writer, http.StatusNotFound, "not_found", "Usenet server was not found in AltMount")
		return
	}
	if removed.Enabled && enabledUsenetServers(servers) == 1 {
		writeLastActiveUsenetServer(writer)
		return
	}
	defer server.forgetUsenetStep()
	if err := client.DeleteProvider(ctx, id); err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	unlock() // Release the connection before the separate audit write.
	server.auditUsenetServer(ctx, integration.ID, postgres.UsenetServerDeleted, postgres.UsenetServerAudit{ServerID: removed.ID, Host: removed.Host, Name: removed.Name})
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]string{"status": "removed"}})
}

func (server *Server) reorderUsenetServers(writer http.ResponseWriter, request *http.Request) {
	var input usenetServerOrderInput
	if err := decodeJSON(request, &input, usenetServerBodyLimit); err != nil || len(input.IDs) == 0 {
		writeError(writer, http.StatusBadRequest, "invalid_json", "ids must list every Usenet server once, first to last")
		return
	}
	seen := map[string]bool{}
	for _, id := range input.IDs {
		if seen[id] {
			writeError(writer, http.StatusBadRequest, "invalid_usenet_server", "ids lists a Usenet server twice")
			return
		}
		seen[id] = true
	}
	ctx, cancel := usenetContext(request)
	defer cancel()
	integration, client, ok := server.usenetAltMount(writer, request.WithContext(ctx))
	if !ok {
		return
	}
	defer client.Logout(ctx)
	unlock, err := server.store.LockUsenetServerChanges(ctx, integration.ID)
	if err != nil {
		writeDatabaseError(writer, err, "could not lock Usenet server settings")
		return
	}
	defer unlock()
	defer server.forgetUsenetStep()
	if err := client.ReorderProviders(ctx, input.IDs); err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	unlock() // Release the connection before the separate audit write.
	server.auditUsenetServer(ctx, integration.ID, postgres.UsenetServerReordered, postgres.UsenetServerAudit{Order: input.IDs})
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]string{"status": "reordered"}})
}
