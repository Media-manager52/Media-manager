package httpapi

import (
	"net/http"
	"strings"

	"github.com/media-manager/media-manager/internal/acquisition"
)

func (server *Server) testUsenetServer(writer http.ResponseWriter, request *http.Request) {
	var input acquisition.UsenetServerTest
	if err := decodeJSON(request, &input, usenetServerBodyLimit); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be the login to test")
		return
	}
	input.Host, input.Username = strings.TrimSpace(input.Host), strings.TrimSpace(input.Username)
	switch {
	case !usenetHostPattern.MatchString(input.Host):
		writeError(writer, http.StatusBadRequest, "invalid_usenet_server", "host must be the news server's name, such as news.example.com")
		return
	case input.Port < 1 || input.Port > 65535:
		writeError(writer, http.StatusBadRequest, "invalid_usenet_server", "port must be between 1 and 65535")
		return
	case input.Username == "" || input.Password == "":
		writeError(writer, http.StatusBadRequest, "invalid_usenet_server", "type the username and password to test them")
		return
	}
	ctx, cancel := usenetContext(request)
	defer cancel()
	_, client, ok := server.usenetAltMount(writer, request.WithContext(ctx))
	if !ok {
		return
	}
	defer client.Logout(ctx)
	result, err := client.TestProvider(ctx, input)
	if err != nil {
		writeUsenetServerError(writer, err)
		return
	}
	detail := strings.ReplaceAll(result.ErrorMessage, input.Password, "***")
	if len(detail) > 300 {
		detail = detail[:300]
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: usenetServerTestResult{OK: result.Success, Detail: detail, RTTMs: result.RTTMs}})
}
