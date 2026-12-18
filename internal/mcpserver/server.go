// Package mcpserver exposes the Media Manager owner API to AI clients as a
// Model Context Protocol server over stdio (newline-delimited JSON-RPC 2.0).
//
// Tools are generated from the live OpenAPI document, so they always match
// the running API and inherit every server-side guard: the MCP server is only
// an HTTP client with the owner token. Destructive operations need an explicit
// confirm flag and browser-only operations are refused.
package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

const maxResultBytes = 120_000

const instructions = `Media Manager acquires Danish-friendly movies and TV through indexers, AltMount and Plex.
Start with the overview tool. Find routes with list_operations, read one with describe_operation, then call it with call_operation.
Every operation has an effect: read (safe), write (changes state), provider (contacts indexers/Seerr/Plex and spends budget; do not loop it),
destructive (ask the owner first, then pass confirm: true). For a workflow, read GET /api/v1/workflows/{id} and use its available_actions:
call only actions with available: true and send their body as given. A 409 response carries error.code and error.hint; follow the hint
instead of retrying. 202 means queued, not finished. Never weaken safeguards (Danish subtitles, retained-output caps, exclusions).`

// Config locates the API. Token is the owner bearer token.
type Config struct {
	BaseURL string
	Token   string
	Version string
	Client  *http.Client
}

type operation struct {
	ID          string
	Method      string
	Path        string
	Tag         string
	Effect      string
	Auth        string
	Summary     string
	Raw         map[string]any
	HasBody     bool
	BinaryBody  bool
	BinaryReply bool
}

type server struct {
	config     Config
	mu         sync.Mutex
	operations map[string]operation
	document   map[string]any
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Run serves MCP on input/output until input closes.
func Run(ctx context.Context, input io.Reader, output io.Writer, config Config) error {
	if strings.TrimSpace(config.Token) == "" {
		return errors.New("OWNER_TOKEN is required for the MCP server")
	}
	if config.BaseURL == "" {
		config.BaseURL = "http://127.0.0.1:8080"
	}
	config.BaseURL = strings.TrimRight(config.BaseURL, "/")
	if config.Client == nil {
		config.Client = &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	s := &server{config: config}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	encoder := json.NewEncoder(output)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var message request
		if err := json.Unmarshal(line, &message); err != nil || message.JSONRPC != "2.0" || message.Method == "" {
			if err := encoder.Encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "invalid JSON-RPC message"}}); err != nil {
				return err
			}
			continue
		}
		result, failure := s.handle(ctx, message)
		if len(message.ID) == 0 {
			continue // notification: never answered
		}
		reply := response{JSONRPC: "2.0", ID: message.ID, Result: result, Error: failure}
		if failure == nil && result == nil {
			reply.Result = map[string]any{}
		}
		if err := encoder.Encode(reply); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *server) handle(ctx context.Context, message request) (any, *rpcError) {
	switch message.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(message.Params, &params)
		version := supportedProtocolVersions[0]
		for _, supported := range supportedProtocolVersions {
			if params.ProtocolVersion == supported {
				version = supported
			}
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "media-manager", "title": "Media Manager", "version": firstNonEmpty(s.config.Version, "dev")},
			"instructions":    instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(message.Params, &params); err != nil || params.Name == "" {
			return nil, &rpcError{Code: -32602, Message: "tools/call needs a tool name"}
		}
		if len(params.Arguments) == 0 || string(params.Arguments) == "null" {
			params.Arguments = json.RawMessage("{}")
		}
		return s.callTool(ctx, params.Name, params.Arguments)
	}
	return nil, &rpcError{Code: -32601, Message: "method not found: " + message.Method}
}
