package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var placeholder = regexp.MustCompile(`\{([A-Za-z]+)\}`)

func (s *server) call(ctx context.Context, op operation, pathParams map[string]string, query map[string]any, body json.RawMessage, confirm bool) map[string]any {
	switch {
	case op.Auth == "seerr_webhook":
		return toolError(op.ID + " is called by Seerr, not by agents.")
	case op.BinaryBody || op.BinaryReply:
		return toolError(op.ID + " transfers a binary file and is not available through MCP.")
	case op.Effect == "destructive" && !confirm:
		return toolError(op.ID + " is destructive. Ask the owner first; after they approve, repeat the call with confirm: true. " + firstNonEmpty(fmt.Sprint(op.Raw["description"]), ""))
	}
	path := op.Path
	missing := []string{}
	path = placeholder.ReplaceAllStringFunc(path, func(token string) string {
		name := token[1 : len(token)-1]
		value, ok := pathParams[name]
		if !ok || strings.TrimSpace(value) == "" {
			missing = append(missing, name)
			return token
		}
		return url.PathEscape(value)
	})
	if len(missing) > 0 {
		return toolError("missing path_params: " + strings.Join(missing, ", "))
	}
	values := url.Values{}
	for key, value := range query {
		values.Set(key, fmt.Sprint(value))
	}
	target := s.config.BaseURL + path
	if len(values) > 0 {
		target += "?" + values.Encode()
	}
	hasBody := len(body) > 0 && string(body) != "null"
	if hasBody && !op.HasBody {
		return toolError(op.ID + " takes no request body.")
	}
	var reader io.Reader
	if hasBody {
		reader = bytes.NewReader(body)
	}
	status, decoded, err := s.http(ctx, op.Method, target, reader)
	if err != nil {
		return toolError(err.Error())
	}
	return toolResult(map[string]any{"status": status, "body": decoded}, status >= 400)
}

func (s *server) http(ctx context.Context, method, target string, body io.Reader) (int, any, error) {
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+s.config.Token)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "media-manager-mcp/1")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := s.config.Client.Do(request)
	if err != nil {
		return 0, nil, fmt.Errorf("Media Manager API unreachable: %v", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return response.StatusCode, nil, err
	}
	var decoded any
	if len(raw) > 0 && json.Unmarshal(raw, &decoded) != nil {
		decoded = string(raw)
	}
	return response.StatusCode, decoded, nil
}
