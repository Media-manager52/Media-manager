package mcpserver

import (
	"context"
	"fmt"
	"net/http"
)

func (s *server) overview(ctx context.Context) map[string]any {
	result := map[string]any{}
	for key, path := range map[string]string{"info": "/api/v1/system/info", "health": "/api/v1/system/health", "queue": "/api/v1/system/queue", "indexers": "/api/v1/indexers"} {
		status, body, err := s.http(ctx, http.MethodGet, s.config.BaseURL+path, nil)
		if err != nil || status != http.StatusOK {
			result[key] = map[string]any{"status": status, "error": fmt.Sprint(err), "body": body}
			continue
		}
		data := body
		if envelope, ok := body.(map[string]any); ok {
			data = envelope["data"]
		}
		if key == "indexers" {
			data = compactIndexers(data)
		}
		result[key] = data
	}
	return toolResult(result, false)
}

func compactIndexers(data any) any {
	items, ok := data.([]any)
	if !ok {
		return data
	}
	compact := []map[string]any{}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		budget, _ := item["budget"].(map[string]any)
		usage, _ := item["usage"].(map[string]any)
		pacing, _ := item["pacing"].(map[string]any)
		compact = append(compact, map[string]any{
			"id": item["id"], "name": item["name"], "kind": item["kind"], "enabled": item["enabled"],
			"queries":      fmt.Sprintf("%v/%v", usage["queries_used"], budget["query_limit"]),
			"grabs":        fmt.Sprintf("%v/%v", usage["grabs_used"], budget["grab_limit"]),
			"last_outcome": pacing["last_outcome"], "consecutive_failures": pacing["consecutive_failures"],
		})
	}
	return compact
}
