package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/postgres"
)

func TestNoStreamsIsExplainedByTheImportsFiles(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"nuvio/OnlyInfo/release.nfo", "nuvio/Pack/Show.S01E01.MKV", "nuvio/Pack/Show.S01E02.mkv"} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := openMovieSearchTestStore(t)
	ctx := context.Background()
	config, _ := json.Marshal(map[string]any{"base_url": "http://altmount:8080", "authentication": "anonymous_admin", "allow_http": true, "local_read_only_root": root})
	integration, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "altmount", Name: "Explain client", Config: config})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Pool.Exec(ctx, `UPDATE integration_instances SET enabled=(id=$1) WHERE kind='altmount'`, integration.ID.String()); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, storage string
		episode       bool
		want          error
	}{
		{"only an info file", "/nuvio/OnlyInfo", false, ErrStreamReleaseDead},
		{"only an info file, episode", "/nuvio/OnlyInfo", true, ErrStreamReleaseDead},
		{"a pack without the episode", "/nuvio/Pack", true, ErrStreamEpisodeMissing},
		{"videos for a film", "/nuvio/Pack", false, ErrStreamAmbiguous},
		{"an empty folder proves nothing", "/nuvio/Empty", true, ErrStreamAmbiguous},
		{"a folder that is gone proves nothing", "/nuvio/Gone", true, ErrStreamAmbiguous},
		{"no storage path", "", true, ErrStreamAmbiguous},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport := oldBoysAcquisitionTransport(func(r *http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]any{"data": map[string]any{"status": "completed", "storage_path": test.storage}})
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
			})
			client, err := altmount.NewStreamClient("http://altmount:8080", "key", true, transport)
			if err != nil {
				t.Fatal(err)
			}
			p := &StreamPreparer{Browse: &BrowseService{Search: &SearchService{Store: store}}}
			got := p.explainNoStreams(ctx, client, altmount.NoStreamsError{QueueItemID: 7}, test.episode)
			if !errors.Is(got, test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
			if isTransientAltMountPrepareError(got) {
				t.Fatalf("%v is treated as an outage", got)
			}
		})
	}
}

func TestAFailedReleaseIsNotAnOutage(t *testing.T) {
	if isTransientAltMountPrepareError(ErrStreamReleaseFailed) {
		t.Fatal("a release AltMount could not open was reported as AltMount being unavailable")
	}
	if !isTransientAltMountPrepareError(altmount.APIError{StatusCode: 503}) {
		t.Fatal("an AltMount outage is no longer transient")
	}
}
