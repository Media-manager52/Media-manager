package stremio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNuvioBridgeWritesOneRequestAndReadsTheResult(t *testing.T) {
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	server := &Server{}
	if status := server.NuvioSync(); status.Available {
		t.Fatal("available without the helper")
	}
	if _, err := server.RequestNuvioSync("check"); !errors.Is(err, ErrBridgeMissing) {
		t.Fatalf("without helper err = %v", err)
	}
	dir := filepath.Join(data, nuvioBridgeDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "enabled"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := server.RequestNuvioSync("rm -rf"); !errors.Is(err, ErrBridgeMissing) {
		t.Fatalf("bad mode err = %v", err)
	}
	if _, err := server.RequestNuvioSync("apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.RequestNuvioSync("check"); !errors.Is(err, ErrBridgeBusy) {
		t.Fatalf("second request err = %v", err)
	}
	status := server.NuvioSync()
	if !status.Available || status.Pending == nil || status.Pending.Mode != "apply" {
		t.Fatalf("status = %+v", status)
	}
	// The helper answers and removes the request.
	if err := os.WriteFile(filepath.Join(dir, "result.json"), []byte(`{"mode":"apply","ok":true,"summary":"skal opdateres: 0, problemer: 0","output":["a","b"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "request.json")); err != nil {
		t.Fatal(err)
	}
	status = server.NuvioSync()
	if status.Pending != nil || status.Last == nil || !status.Last.OK || len(status.Last.Output) != 2 {
		t.Fatalf("status = %+v", status)
	}
}
