package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCinemetaSendsUserAgent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("Cinemeta request has no User-Agent")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"meta":{"name":"Lupin","year":"2021–","type":"series"}}`))
	}))
	defer server.Close()

	meta, err := (cinemeta{base: server.URL, client: server.Client()}).Meta(context.Background(), "series", "tt2531336")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "Lupin" || meta.FirstYear() != 2021 {
		t.Fatalf("meta = %#v", meta)
	}
}

func TestCinemetaYearFallsBackToReleaseInfo(t *testing.T) {
	for _, tc := range []struct {
		meta cinemetaMeta
		want int
	}{
		{cinemetaMeta{Year: "2003–2020"}, 2003},
		{cinemetaMeta{ReleaseInfo: "2025"}, 2025},
		{cinemetaMeta{Year: "?", ReleaseInfo: "2025"}, 2025},
		{cinemetaMeta{}, 0},
	} {
		if got := tc.meta.FirstYear(); got != tc.want {
			t.Errorf("%+v: %d want %d", tc.meta, got, tc.want)
		}
	}
}
