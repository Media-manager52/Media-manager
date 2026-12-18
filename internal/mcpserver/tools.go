package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func toolDefinitions() []map[string]any {
	object := func(properties map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}
	return []map[string]any{
		{"name": "overview", "title": "Media Manager overview", "description": "Version, health, background queue and indexer budgets in one read. Start here.", "inputSchema": object(map[string]any{}), "annotations": readOnly},
		{"name": "list_operations", "title": "List API operations", "description": "List API operations with operation_id, method, path, effect and summary. Filter by tag (workflows, requests, media, settings, system, ...), effect (read, write, provider, destructive) or free text.", "inputSchema": object(map[string]any{
			"tag":    map[string]any{"type": "string"},
			"effect": map[string]any{"type": "string", "enum": []string{"read", "write", "provider", "destructive"}},
			"query":  map[string]any{"type": "string", "description": "Case-insensitive text matched against id, path and summary."},
		}), "annotations": readOnly},
		{"name": "describe_operation", "title": "Describe an API operation", "description": "Full description of one operation: parameters, request body schema, response schema, effect and any confirmation phrase.", "inputSchema": object(map[string]any{"operation_id": map[string]any{"type": "string"}}, "operation_id"), "annotations": readOnly},
		{"name": "call_operation", "title": "Call an API operation", "description": "Call one API operation by operation_id. Effects: read is safe; write changes state; provider contacts indexers, Seerr or Plex and spends budget; destructive needs the owner's approval and confirm: true. Returns the HTTP status and JSON body; on 409 follow error.hint.", "inputSchema": object(map[string]any{
			"operation_id": map[string]any{"type": "string"},
			"path_params":  map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Values for {placeholders} in the path, e.g. {\"id\": \"<uuid>\"}."},
			"query":        map[string]any{"type": "object", "additionalProperties": map[string]any{"type": []string{"string", "number", "boolean"}}},
			"body":         map[string]any{"description": "JSON request body, exactly as the operation's schema (or available_actions[].body) describes."},
			"confirm":      map[string]any{"type": "boolean", "description": "Required true for destructive operations, after the owner approved."},
		}, "operation_id"), "annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "openWorldHint": true}},
	}
}

func toolResult(value any, isError bool) map[string]any {
	text, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		text = []byte(fmt.Sprint(value))
	}
	if len(text) > maxResultBytes {
		text = append(text[:maxResultBytes], []byte("\n… truncated; use limit/offset or a narrower query.")...)
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(text)}}, "isError": isError}
}

func toolError(message string) map[string]any {
	return toolResult(map[string]string{"error": message}, true)
}

func (s *server) callTool(ctx context.Context, name string, arguments json.RawMessage) (any, *rpcError) {
	switch name {
	case "overview":
		return s.overview(ctx), nil
	case "list_operations":
		var args struct{ Tag, Effect, Query string }
		if err := strictDecode(arguments, &args); err != nil {
			return toolError(err.Error()), nil
		}
		operations, err := s.loadOperations(ctx, false)
		if err != nil {
			return toolError(err.Error()), nil
		}
		query := strings.ToLower(args.Query)
		var result []map[string]string
		for _, op := range sortedOperations(operations) {
			if (args.Tag != "" && op.Tag != args.Tag) || (args.Effect != "" && op.Effect != args.Effect) {
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(op.ID+" "+op.Path+" "+op.Summary), query) {
				continue
			}
			result = append(result, map[string]string{"operation_id": op.ID, "method": op.Method, "path": op.Path, "effect": op.Effect, "tag": op.Tag, "summary": op.Summary})
		}
		return toolResult(map[string]any{"count": len(result), "operations": result}, false), nil
	case "describe_operation":
		var args struct {
			OperationID string `json:"operation_id"`
		}
		if err := strictDecode(arguments, &args); err != nil {
			return toolError(err.Error()), nil
		}
		op, err := s.operation(ctx, args.OperationID)
		if err != nil {
			return toolError(err.Error()), nil
		}
		return toolResult(map[string]any{"operation_id": op.ID, "method": op.Method, "path": op.Path, "effect": op.Effect, "auth": op.Auth, "operation": op.Raw, "schemas": s.referencedSchemas(op.Raw)}, false), nil
	case "call_operation":
		var args struct {
			OperationID string            `json:"operation_id"`
			PathParams  map[string]string `json:"path_params"`
			Query       map[string]any    `json:"query"`
			Body        json.RawMessage   `json:"body"`
			Confirm     bool              `json:"confirm"`
		}
		if err := strictDecode(arguments, &args); err != nil {
			return toolError(err.Error()), nil
		}
		op, err := s.operation(ctx, args.OperationID)
		if err != nil {
			return toolError(err.Error()), nil
		}
		return s.call(ctx, op, args.PathParams, args.Query, args.Body, args.Confirm), nil
	}
	return nil, &rpcError{Code: -32602, Message: "unknown tool: " + name}
}

func strictDecode(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid arguments: %v", err)
	}
	return nil
}
