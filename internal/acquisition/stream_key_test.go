package acquisition

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

// ownAltMount answers like an AltMount with a login and its stream endpoint
// turned off, and counts how often its settings are read and changed.
func ownAltMount(t *testing.T, key string) (address string, reads, changes *int) {
	t.Helper()
	reads, changes = new(int), new(int)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		session, _ := request.Cookie("JWT")
		body, _ := io.ReadAll(request.Body)
		switch {
		case request.URL.Path == "/api/auth/login" && strings.Contains(string(body), "own-password"):
			http.SetCookie(writer, &http.Cookie{Name: "JWT", Value: "logged-in", Path: "/"})
			_, _ = io.WriteString(writer, `{"success":true,"data":{"user":{"id":"u1","is_admin":true}}}`)
		case session == nil:
			writer.WriteHeader(http.StatusUnauthorized)
		case request.Method == http.MethodGet && request.URL.Path == "/api/config":
			*reads++
			_, _ = io.WriteString(writer, `{"success":true,"data":{"api_key":"`+key+`","stremio":{"enabled":false}}}`)
		case request.Method == http.MethodPatch && request.URL.Path == "/api/config/stremio":
			*changes++
			_, _ = io.WriteString(writer, `{"success":true,"data":{}}`)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL, reads, changes
}

// TestStreamKeyIsReadFromTheConnectedAltMount proves playback works with the
// owner's own AltMount without copying its API key, and that a key read from
// one AltMount is never used for another.
func TestStreamKeyIsReadFromTheConnectedAltMount(t *testing.T) {
	ctx := context.Background()
	resolve := func(reference string) (string, error) {
		return `{"username":"admin","password":"own-password"}`, nil
	}
	preparer := &StreamPreparer{Browse: &BrowseService{Search: &SearchService{ResolveSecret: resolve}}, KeyFromConnection: true}
	if !preparer.Configured() {
		t.Fatal("preparation must be possible without ALTMOUNT_API_KEY")
	}
	firstURL, firstReads, firstChanges := ownAltMount(t, "first-key")
	secondURL, secondReads, _ := ownAltMount(t, "second-key")
	connection := postgres.Integration{ID: uuid.NewV7(), Kind: "altmount", SecretRef: "own-login"}
	config := altMountConfig{BaseURL: firstURL, AllowHTTP: true, Authentication: "session"}
	for range 2 {
		key, err := preparer.connectionKey(ctx, connection, config)
		if err != nil || key != "first-key" {
			t.Fatalf("key=%q err=%v", key, err)
		}
	}
	if *firstReads != 1 || *firstChanges != 1 {
		t.Fatalf("the key must be read once and the stream endpoint turned on once: reads=%d changes=%d", *firstReads, *firstChanges)
	}
	// The same connection at a new address is another AltMount.
	config.BaseURL = secondURL
	if key, err := preparer.connectionKey(ctx, connection, config); err != nil || key != "second-key" {
		t.Fatalf("after moving the connection: key=%q err=%v", key, err)
	}
	// So is another connection.
	if _, err := preparer.connectionKey(ctx, postgres.Integration{ID: uuid.NewV7(), Kind: "altmount", SecretRef: "own-login"}, config); err != nil || *secondReads != 2 {
		t.Fatalf("another connection must read its own key: reads=%d err=%v", *secondReads, err)
	}
}
