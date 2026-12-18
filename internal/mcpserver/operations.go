package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

func (s *server) operation(ctx context.Context, id string) (operation, error) {
	operations, err := s.loadOperations(ctx, false)
	if err != nil {
		return operation{}, err
	}
	if op, ok := operations[id]; ok {
		return op, nil
	}
	// The server may have been upgraded since the document was loaded.
	if operations, err = s.loadOperations(ctx, true); err != nil {
		return operation{}, err
	}
	if op, ok := operations[id]; ok {
		return op, nil
	}
	return operation{}, fmt.Errorf("unknown operation_id %q; use list_operations", id)
}

func (s *server) loadOperations(ctx context.Context, refresh bool) (map[string]operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.operations != nil && !refresh {
		return s.operations, nil
	}
	status, body, err := s.http(ctx, http.MethodGet, s.config.BaseURL+"/api/v1/openapi.json", nil)
	if err != nil {
		return nil, err
	}
	document, ok := body.(map[string]any)
	if status != http.StatusOK || !ok {
		return nil, fmt.Errorf("could not load the OpenAPI document (HTTP %d)", status)
	}
	operations := map[string]operation{}
	paths, _ := document["paths"].(map[string]any)
	for path, rawItem := range paths {
		item, _ := rawItem.(map[string]any)
		for method, rawOp := range item {
			op, _ := rawOp.(map[string]any)
			id, _ := op["operationId"].(string)
			if id == "" {
				continue
			}
			parsed := operation{ID: id, Method: strings.ToUpper(method), Path: path, Raw: op, Summary: fmt.Sprint(op["summary"]), Effect: fmt.Sprint(op["x-mm-effect"]), Auth: fmt.Sprint(op["x-mm-auth"])}
			if tags, _ := op["tags"].([]any); len(tags) > 0 {
				parsed.Tag = fmt.Sprint(tags[0])
			}
			if requestBody, ok := op["requestBody"].(map[string]any); ok {
				parsed.HasBody = true
				content, _ := requestBody["content"].(map[string]any)
				if _, isJSON := content["application/json"]; len(content) > 0 && !isJSON {
					parsed.BinaryBody = true
				}
			}
			if responses, ok := op["responses"].(map[string]any); ok {
				success, _ := responses["2XX"].(map[string]any)
				content, _ := success["content"].(map[string]any)
				if _, isJSON := content["application/json"]; len(content) > 0 && !isJSON {
					parsed.BinaryReply = true
				}
			}
			operations[id] = parsed
		}
	}
	s.operations, s.document = operations, document
	return operations, nil
}

// referencedSchemas returns every component schema an operation refers to,
// transitively, so describe_operation is self-contained.
func (s *server) referencedSchemas(value any) map[string]any {
	s.mu.Lock()
	document := s.document
	s.mu.Unlock()
	components, _ := document["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	result := map[string]any{}
	var walk func(any)
	walk = func(node any) {
		switch typed := node.(type) {
		case map[string]any:
			if ref, ok := typed["$ref"].(string); ok {
				name := strings.TrimPrefix(ref, "#/components/schemas/")
				if _, seen := result[name]; !seen && schemas[name] != nil {
					result[name] = schemas[name]
					walk(schemas[name])
				}
			}
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(value)
	return result
}

func sortedOperations(operations map[string]operation) []operation {
	result := make([]operation, 0, len(operations))
	for _, op := range operations {
		result = append(result, op)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		return result[i].Method < result[j].Method
	})
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}
