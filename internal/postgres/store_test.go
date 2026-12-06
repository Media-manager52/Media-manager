package postgres

import "testing"

func TestResolveMaxConns(t *testing.T) {
	cases := []struct {
		name, env, url string
		parsed, want   int32
	}{
		{"default", "", "postgres://mm:mm@localhost/mm", 4, 12},
		{"env override", "24", "postgres://mm:mm@localhost/mm", 4, 24},
		{"env overrides url", "20", "postgres://mm:mm@localhost/mm?pool_max_conns=8", 8, 20},
		{"url pool_max_conns preserved", "", "postgres://mm:mm@localhost/mm?pool_max_conns=18", 18, 18},
		{"out of bounds env falls back", "500", "postgres://mm:mm@localhost/mm", 4, 12},
		{"too small env falls back", "1", "postgres://mm:mm@localhost/mm", 4, 12},
		{"non-numeric env falls back", "abc", "postgres://mm:mm@localhost/mm", 4, 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveMaxConns(tc.env, tc.url, tc.parsed); got != tc.want {
				t.Fatalf("resolveMaxConns(%q, %q, %d) = %d, want %d", tc.env, tc.url, tc.parsed, got, tc.want)
			}
		})
	}
}
