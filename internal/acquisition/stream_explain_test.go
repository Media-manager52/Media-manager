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
	config, _ := json.Marshal(map[string]any{"base_url": "http://altmount:8080", "authentication": "session", "allow_http": true, "reported_root": "/imports", "local_read_only_root": root})
	integration, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "altmount", Name: "Explain client", SecretRef: "explain-login", Config: config})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Pool.Exec(ctx, `UPDATE integration_instances SET enabled=(id=$1) WHERE kind='altmount'`, integration.ID.String()); err != nil {
		t.Fatal(err)
	}
	secrets := func(ref string) (string, error) {
		if ref != "explain-login" {
			return "", errors.New("unknown secret " + ref)
		}
		return `{"username":"viewer","password":"example"}`, nil
	}
	for _, test := range []struct {
		name, status, storage string
		episode               bool
		want                  error
	}{
		{"only an info file", "completed", "/imports/nuvio/OnlyInfo", false, ErrStreamReleaseDead},
		{"only an info file, episode", "completed", "/imports/nuvio/OnlyInfo", true, ErrStreamReleaseDead},
		{"a pack without the episode", "completed", "/imports/nuvio/Pack", true, ErrStreamEpisodeMissing},
		{"videos for a film", "completed", "/imports/nuvio/Pack", false, ErrStreamAmbiguous},
		{"an import that is still running", "processing", "/imports/nuvio/OnlyInfo", false, ErrStreamAmbiguous},
		{"an empty folder proves nothing", "completed", "/imports/nuvio/Empty", true, ErrStreamAmbiguous},
		{"a folder that is gone proves nothing", "completed", "/imports/nuvio/Gone", true, ErrStreamAmbiguous},
		{"a folder outside the mount proves nothing", "completed", "/nuvio/OnlyInfo", false, ErrStreamAmbiguous},
		{"the mount itself proves nothing", "completed", "/imports", true, ErrStreamAmbiguous},
		{"a path that is not clean proves nothing", "completed", "/imports/nuvio/Gone/../OnlyInfo", false, ErrStreamAmbiguous},
		{"no storage path", "completed", "", true, ErrStreamAmbiguous},
	} {
		t.Run(test.name, func(t *testing.T) {
			// This AltMount opens its queue only to the client's own login.
			transport := oldBoysAcquisitionTransport(func(r *http.Request) (*http.Response, error) {
				status, header, data := http.StatusOK, http.Header{}, any(nil)
				cookie, _ := r.Cookie("JWT")
				switch {
				case r.URL.Path == "/api/auth/login":
					header.Set("Set-Cookie", "JWT=session; Path=/")
					data = map[string]any{"user": map[string]any{"id": "viewer"}}
				case cookie == nil || cookie.Value != "session":
					status = http.StatusUnauthorized
				case r.URL.Path == "/api/queue/7":
					data = map[string]any{"id": 7, "status": test.status, "storage_path": test.storage}
				default:
					status = http.StatusNotFound
				}
				body, _ := json.Marshal(map[string]any{"success": status == http.StatusOK, "data": data})
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
			})
			p := &StreamPreparer{Transport: transport, Browse: &BrowseService{Search: &SearchService{Store: store, ResolveSecret: secrets}}}
			chosen, chosenConfig, err := p.altMount(ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := p.explainNoStreams(ctx, chosen, chosenConfig, altmount.NoStreamsError{QueueItemID: 7}, test.episode)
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
