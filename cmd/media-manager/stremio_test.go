package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The addon's requests reach the API handler unchanged, and its answers come
// back as ordinary responses, without a socket.
func TestHandlerTransportCallsTheHandler(t *testing.T) {
	var seen *http.Request
	var body string
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		seen = request
		raw, _ := io.ReadAll(request.Body)
		body = string(raw)
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(`{"data":"ok"}`))
	})
	client := &http.Client{Transport: handlerTransport{handler: handler}}
	request, _ := http.NewRequest(http.MethodPost, "http://media-manager.internal/api/v1/media?x=1", strings.NewReader(`{"a":1}`))
	request.Header.Set("Authorization", "Bearer token")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	answer, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusCreated || string(answer) != `{"data":"ok"}` || response.Header.Get("Content-Type") != "application/json" || response.ContentLength != int64(len(answer)) {
		t.Fatalf("response = %d %q %v", response.StatusCode, answer, response.Header)
	}
	if seen.Method != http.MethodPost || seen.URL.Path != "/api/v1/media" || seen.URL.RawQuery != "x=1" || seen.RequestURI != "/api/v1/media?x=1" || seen.Header.Get("Authorization") != "Bearer token" || body != `{"a":1}` {
		t.Fatalf("request = %s %s %q %v %q", seen.Method, seen.URL, seen.RequestURI, seen.Header, body)
	}
}

func TestHandlerTransportDefaultsToOK(t *testing.T) {
	client := &http.Client{Transport: handlerTransport{handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {})}}
	response, err := client.Get("http://media-manager.internal/health/live")
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("response = %v, %v", response, err)
	}
}
