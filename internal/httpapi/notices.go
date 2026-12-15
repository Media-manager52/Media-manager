package httpapi

import "net/http"

func (server *Server) listNotices(writer http.ResponseWriter, request *http.Request) {
	feed, err := server.noticeService.Current(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load owner notices")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: feed})
}
