package altmount

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestStreamAccessTurnsTheStreamEndpointOnAndReturnsTheKey(t *testing.T) {
	enabled := false
	client, requests := fakeProviderAltMount(t, func(writer http.ResponseWriter, request providerRequest) {
		switch {
		case request.Method == http.MethodGet && request.Path == "/api/config":
			if enabled {
				_, _ = io.WriteString(writer, `{"success":true,"data":{"api_key":"bundled-key","stremio":{"enabled":true}}}`)
			} else {
				_, _ = io.WriteString(writer, `{"success":true,"data":{"api_key":"bundled-key","stremio":{"enabled":false}}}`)
			}
		case request.Method == http.MethodPatch && request.Path == "/api/config/stremio":
			stremio, _ := request.Body["stremio"].(map[string]any)
			if len(request.Body) != 1 || len(stremio) != 1 || stremio["enabled"] != true {
				t.Errorf("patch body=%v", request.Body)
			}
			enabled = true
			_, _ = io.WriteString(writer, `{"success":true,"data":{}}`)
		default:
			t.Errorf("unexpected %s %s", request.Method, request.Path)
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	key, err := client.StreamAccess(context.Background())
	if err != nil || key != "bundled-key" || !enabled || len(*requests) != 2 {
		t.Fatalf("key=%q err=%v enabled=%v requests=%+v", key, err, enabled, *requests)
	}
	// Already on: one read, no change.
	key, err = client.StreamAccess(context.Background())
	if err != nil || key != "bundled-key" || len(*requests) != 3 {
		t.Fatalf("second call key=%q err=%v requests=%+v", key, err, *requests)
	}
}

func TestStreamAccessRefusesAnAnswerWithoutKey(t *testing.T) {
	client, _ := fakeProviderAltMount(t, func(writer http.ResponseWriter, request providerRequest) {
		_, _ = io.WriteString(writer, `{"success":true,"data":{"stremio":{"enabled":true}}}`)
	})
	if _, err := client.StreamAccess(context.Background()); !errors.Is(err, ErrNoStreamKey) {
		t.Fatalf("err=%v", err)
	}
}
