package stremio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testAge(age int) *int { return &age }

func itemsWith(prefix string, count int) []catalogSnapshotItem {
	items := make([]catalogSnapshotItem, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, catalogSnapshotItem{ID: fmt.Sprintf("%s%d", prefix, i), Name: fmt.Sprintf("%s %d", prefix, i)})
	}
	return items
}

func warningsByCode(report CatalogLintReport, code string) []CatalogLintWarning {
	var found []CatalogLintWarning
	for _, warning := range report.Warnings {
		if warning.Code == code {
			found = append(found, warning)
		}
	}
	return found
}

func TestCatalogLintFlagsRowsOverlappingMoreThanSixtyPercent(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"a","name":"Populære"},{"id":"b","name":"Nye"}]}]}`
	shared := itemsWith("tt", 6)
	over := append(append([]catalogSnapshotItem{}, shared...), itemsWith("extra", 3)...)
	// 6 shared of 9 combined = 66 %.
	report := lintCatalogReport([]byte(config), &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"a": shared, "b": over}}, false)
	overlaps := warningsByCode(report, lintCodeRowsOverlap)
	if len(overlaps) != 1 || overlaps[0].Percent != 66 {
		t.Fatalf("overlaps = %+v", overlaps)
	}
	if got := overlaps[0].Rows; len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("affected rows = %+v", got)
	}

	// Exactly 60 % is not over the threshold.
	boundary := append(append([]catalogSnapshotItem{}, shared...), itemsWith("extra", 4)...)
	report = lintCatalogReport([]byte(config), &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"a": shared, "b": boundary}}, false)
	if overlaps := warningsByCode(report, lintCodeRowsOverlap); len(overlaps) != 0 {
		t.Fatalf("60 %% overlap warned: %+v", overlaps)
	}

	// A small row inside a much larger row is normal (10 % of the union).
	big := itemsWith("tt", 10)
	small := itemsWith("tt", 3)
	configSmall := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"a","name":"Action"},{"id":"b","name":"James Bond"}]}]}`
	report = lintCatalogReport([]byte(configSmall), &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"a": big, "b": small}}, false)
	if overlaps := warningsByCode(report, lintCodeRowsOverlap); len(overlaps) != 0 {
		t.Fatalf("small row inside big row warned: %+v", overlaps)
	}
}

func TestCatalogLintFlagsEmptyAndSmallRows(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"empty","name":"Tom"},
		{"id":"four","name":"Fire"},
		{"id":"five","name":"Fem"},
		{"id":"short","name":"Kort","limit":3},
		{"id":"off","name":"Slukket","enabled":false},
		{"id":"episodes","name":"Afsnit","episodes":"new"},
		{"id":"unbuilt","name":"Ikke bygget"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"empty":    {},
		"four":     itemsWith("four", 4),
		"five":     itemsWith("five", 5),
		"short":    itemsWith("short", 10),
		"off":      {},
		"episodes": {},
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	if len(report.Errors) != 0 || report.Rows != 6 {
		t.Fatalf("errors=%v rows=%d", report.Errors, report.Rows)
	}
	empty := warningsByCode(report, lintCodeRowEmpty)
	if len(empty) != 2 || empty[0].Rows[0].ID != "empty" || empty[1].Rows[0].ID != "unbuilt" {
		t.Fatalf("empty warnings = %+v", empty)
	}
	tooFew := warningsByCode(report, lintCodeRowTooFew)
	if len(tooFew) != 2 || tooFew[0].Rows[0].ID != "four" || tooFew[0].Count != 4 ||
		tooFew[1].Rows[0].ID != "short" || tooFew[1].Count != 3 || tooFew[1].Limit != catalogLintMinTitles {
		t.Fatalf("too-few warnings = %+v", tooFew)
	}
	for _, warning := range report.Warnings {
		if warning.Code == lintCodeRowTooFew && warning.Rows[0].ID == "five" {
			t.Fatal("a row with five titles was called too small")
		}
	}
}

func TestCatalogLintFlagsDuplicateRowNamesWithinALibrary(t *testing.T) {
	config := `{"libraries":[
		{"id":"film","name":"Film","type":"movie","rows":[
			{"id":"a","name":"Populære"},
			{"id":"b","name":" populære "},
			{"id":"c","name":"Film · Populære"},
			{"id":"off","name":"Populære","enabled":false},
			{"id":"d","name":"Nye"}]},
		{"id":"serier","name":"Serier","type":"series","rows":[{"id":"e","name":"Populære"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"a": itemsWith("a", 5), "b": itemsWith("b", 5), "c": itemsWith("c", 5),
		"d": itemsWith("d", 5), "e": itemsWith("e", 5),
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	duplicates := warningsByCode(report, lintCodeDuplicateName)
	if len(duplicates) != 1 || duplicates[0].Count != 3 || len(duplicates[0].Rows) != 3 {
		t.Fatalf("duplicates = %+v", duplicates)
	}
	for i, wantID := range []string{"a", "b", "c"} {
		if duplicates[0].Rows[i].ID != wantID || duplicates[0].Rows[i].Library != "Film" {
			t.Fatalf("duplicate rows = %+v", duplicates[0].Rows)
		}
	}
	if overlaps := warningsByCode(report, lintCodeRowsOverlap); len(overlaps) != 0 {
		t.Fatalf("unrelated overlap = %+v", overlaps)
	}
}

func TestCatalogLintFlagsTalkShowsAndSoapsInKidsRows(t *testing.T) {
	config := `{"libraries":[{"id":"kids-serier","name":"Børneserier","type":"series","match":{"max_age":9},"rows":[{"id":"pop","name":"Populære"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"pop": {
		{ID: "tt1", Name: "The Tonight Show", Genres: []string{"Talk"}},
		{ID: "tt2", Name: "Coronation Street", Genres: []string{"Drama", "Soap"}},
		{ID: "tt3", Name: "En dansk serie", Genres: []string{"Sæbeopera"}},
		{ID: "tt4", Name: "Bluey", Genres: []string{"Animation", "Kids"}},
		{ID: "tt5", Name: "Frost", Genres: []string{"Animation"}},
		{ID: "tt6", Name: "Paw Patrol", Genres: []string{"Animation", "Family"}},
	}}}
	report := lintCatalogReport([]byte(config), snapshot, true)
	leaks := warningsByCode(report, lintCodeKidsTalkSoap)
	if len(leaks) != 1 || leaks[0].Count != 3 || leaks[0].Rows[0].ID != "pop" {
		t.Fatalf("talk/soap warnings = %+v", leaks)
	}
	if strings.Join(leaks[0].Titles, "|") != "The Tonight Show|Coronation Street|En dansk serie" {
		t.Fatalf("titles = %v", leaks[0].Titles)
	}
	// The adult profile may legitimately show talk shows and soaps.
	if adult := lintCatalogReport([]byte(config), snapshot, false); len(warningsByCode(adult, lintCodeKidsTalkSoap)) != 0 {
		t.Fatalf("adult profile flagged talk/soap: %+v", adult.Warnings)
	}
}

func TestCatalogLintFlagsKidsTitlesAboveTheAgeLimit(t *testing.T) {
	config := `{"libraries":[{"id":"kids-film","name":"Børnefilm","type":"movie","match":{"all":[{"max_age":7}]},"rows":[
		{"id":"pop","name":"Populære"},
		{"id":"mindst","name":"For de mindste","match":{"max_age":4}}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"pop": {
			{ID: "a", Name: "Fire", Age: testAge(4)},
			{ID: "b", Name: "Syv", Age: testAge(7)},
			{ID: "c", Name: "Otte", Age: testAge(8)},
			{ID: "d", Name: "Ti", Age: testAge(10)},
			{ID: "e", Name: "Uden alder"},
			{ID: "f", Name: "Tre", Age: testAge(3)},
		},
		"mindst": {
			{ID: "a", Name: "Fire", Age: testAge(4)},
			{ID: "b", Name: "Fem", Age: testAge(5)},
			{ID: "c", Name: "Tre", Age: testAge(3)},
			{ID: "d", Name: "To", Age: testAge(2)},
			{ID: "e", Name: "En", Age: testAge(1)},
			{ID: "f", Name: "Nul", Age: testAge(0)},
		},
	}}
	report := lintCatalogReport([]byte(config), snapshot, true)
	age := warningsByCode(report, lintCodeKidsAgeAbove)
	if len(age) != 2 {
		t.Fatalf("age warnings = %+v", age)
	}
	byRow := map[string]CatalogLintWarning{}
	for _, warning := range age {
		byRow[warning.Rows[0].ID] = warning
	}
	if got := byRow["pop"]; got.AgeLimit != 7 || got.Count != 2 || strings.Join(got.Titles, "|") != "Otte|Ti" {
		t.Fatalf("pop age warning = %+v", got)
	}
	if got := byRow["mindst"]; got.AgeLimit != 4 || got.Count != 1 || strings.Join(got.Titles, "|") != "Fem" {
		t.Fatalf("mindst age warning = %+v", got)
	}
	// Above the age limit is a kids-profile rule only.
	if adult := lintCatalogReport([]byte(config), snapshot, false); len(warningsByCode(adult, lintCodeKidsAgeAbove)) != 0 {
		t.Fatalf("adult profile age flags: %+v", adult.Warnings)
	}
	// Titles without an age are unknown, not above the limit.
	untagged := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"pop":    itemsWith("x", 6),
		"mindst": itemsWith("y", 6),
	}}
	if got := lintCatalogReport([]byte(config), untagged, true); len(warningsByCode(got, lintCodeKidsAgeAbove)) != 0 {
		t.Fatalf("unknown ages flagged: %+v", got.Warnings)
	}
}

func TestFilterMaxAge(t *testing.T) {
	max := func(v int) *int { return &v }
	cases := []struct {
		name   string
		filter catalogFilter
		want   int
		ok     bool
	}{
		{"all takes the strictest", catalogFilter{All: []catalogFilter{{MaxAge: max(7)}, {MaxAge: max(9)}}}, 7, true},
		{"any takes the most lenient bounded branch", catalogFilter{Any: []catalogFilter{{MaxAge: max(4)}, {MaxAge: max(7)}}}, 7, true},
		{"an unbounded any branch removes the limit", catalogFilter{Any: []catalogFilter{{MaxAge: max(4)}, {GenresAny: []string{"Animation"}}}}, -1, false},
		{"not never lowers the maximum", catalogFilter{Not: &catalogFilter{MaxAge: max(4)}}, -1, false},
		{"the strictest of profile, library and row wins", catalogFilter{All: []catalogFilter{{MaxAge: max(10)}, {All: []catalogFilter{{MaxAge: max(7)}}}}}, 7, true},
		{"no limit", catalogFilter{GenresAny: []string{"Animation"}}, -1, false},
	}
	for _, test := range cases {
		got, ok := filterMaxAge(test.filter)
		if got != test.want || ok != test.ok {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", test.name, got, ok, test.want, test.ok)
		}
	}
	if got, ok := catalogRowAgeLimit(catalogFilter{MaxAge: max(13)}, catalogFilter{MaxAge: max(9)}, catalogFilter{}); !ok || got != 9 {
		t.Fatalf("combined limit = %d, %v", got, ok)
	}
}

func TestSnapshotParsesCatalogAge(t *testing.T) {
	raw := []byte(`{"catalogs":{"row":[{"id":"tt1","name":"Frost","age":7},{"id":"tt2","name":"Uden alder"}]}}`)
	snapshot, err := parseCatalogSnapshot(raw, "test.json")
	if err != nil {
		t.Fatal(err)
	}
	if age := snapshot.Catalogs["row"][0].Age; age == nil || *age != 7 {
		t.Fatalf("age = %v", age)
	}
	if age := snapshot.Catalogs["row"][1].Age; age != nil {
		t.Fatalf("missing age parsed as %d", *age)
	}
}

func TestSaveCatalogConfigDoesNotBlockOnWarnings(t *testing.T) {
	defaults := t.TempDir()
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	builtin := []byte("{\"libraries\":[{\"id\":\"film\",\"name\":\"Film\",\"type\":\"movie\",\"rows\":[{\"id\":\"film-a\",\"name\":\"Populære\"}]}]}\n")
	if err := os.MkdirAll(filepath.Join(defaults, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaults, "config", "catalogs.json"), builtin, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalogs.json")
	if err := os.WriteFile(path, builtin, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &addon{cfg: config{CatalogConfig: path}}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	a.catalogSet.Store(set)
	shared := itemsWith("tt", 6)
	a.snapshot.Store(&catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"film-a": shared,
		"film-b": append(append([]catalogSnapshotItem{}, shared...), itemsWith("extra", 1)...),
	}})
	server := &Server{profiles: []*addon{a}, ctx: context.Background()}
	lint, err := server.SaveCatalogConfig("main", []byte(studioConfig), func([]byte) error { return nil })
	if err != nil {
		t.Fatalf("save with warnings failed: %v", err)
	}
	if len(lint.Warnings) == 0 || !strings.Contains(lint.Warnings[0], "næsten de samme titler") {
		t.Fatalf("expected advisory overlap warning, got %+v", lint)
	}
}

func TestCatalogLintZeroTitleRows(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"built-empty","name":"Bygget tom"},
		{"id":"not-built","name":"Ikke i snapshot"},
		{"id":"episodes","name":"Nye afsnit","episodes":"new"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"built-empty": {}}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	if len(report.Errors) != 0 || report.Rows != 3 {
		t.Fatalf("errors = %v rows = %d", report.Errors, report.Rows)
	}
	empty := warningsByCode(report, lintCodeRowEmpty)
	if len(empty) != 2 || empty[0].Rows[0].ID != "built-empty" || empty[1].Rows[0].ID != "not-built" {
		t.Fatalf("empty = %+v", empty)
	}
	if tooFew := warningsByCode(report, lintCodeRowTooFew); len(tooFew) != 0 {
		t.Fatalf("empty rows also warned too few: %+v", tooFew)
	}
	for _, warning := range empty {
		if warning.Rows[0].ID == "episodes" {
			t.Fatal("an episodes row with no items yet was called empty")
		}
	}
}

func TestCatalogLintMinimumRowSizeBoundary(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"exact","name":"Præcis fem"},
		{"id":"one-less","name":"Fire"},
		{"id":"limit-exact","name":"Fem vist","limit":5},
		{"id":"limit-less","name":"Fire vist","limit":4}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"exact":       itemsWith("exact", catalogLintMinTitles),
		"one-less":    itemsWith("one", catalogLintMinTitles-1),
		"limit-exact": itemsWith("limitexact", catalogLintMinTitles+5),
		"limit-less":  itemsWith("limitless", catalogLintMinTitles+5),
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	if len(report.Errors) != 0 {
		t.Fatalf("errors = %v", report.Errors)
	}
	tooFew := warningsByCode(report, lintCodeRowTooFew)
	if len(tooFew) != 2 {
		t.Fatalf("too-few warnings = %+v", tooFew)
	}
	if got := tooFew[0]; got.Rows[0].ID != "one-less" || got.Count != catalogLintMinTitles-1 || got.Limit != catalogLintMinTitles {
		t.Fatalf("warning = %+v", got)
	}
	if got := tooFew[1]; got.Rows[0].ID != "limit-less" || got.Count != 4 || got.Limit != catalogLintMinTitles {
		t.Fatalf("warning = %+v", got)
	}
	for _, warning := range tooFew {
		if warning.Rows[0].ID == "exact" || warning.Rows[0].ID == "limit-exact" {
			t.Fatalf("a row showing exactly the minimum was warned: %+v", warning)
		}
	}
}

func TestCatalogLintOverlapThresholdBoundary(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"a","name":"A"},{"id":"b","name":"B"}]}]}`
	shared := itemsWith("tt", 6)
	// 6 shared plus 2 unique in each row: union 10, exactly 60 %.
	atThresholdA := append(append([]catalogSnapshotItem{}, shared...), itemsWith("a-unique", 2)...)
	atThresholdB := append(append([]catalogSnapshotItem{}, shared...), itemsWith("b-unique", 2)...)
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"a": atThresholdA, "b": atThresholdB}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	if overlaps := warningsByCode(report, lintCodeRowsOverlap); len(overlaps) != 0 {
		t.Fatalf("60 %% overlap warned: %+v", overlaps)
	}
	// One fewer unique title in one row: 6 of 9 = 66 %.
	overB := append(append([]catalogSnapshotItem{}, shared...), itemsWith("b-unique", 1)...)
	snapshot = &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"a": atThresholdA, "b": overB}}
	report = lintCatalogReport([]byte(config), snapshot, false)
	overlaps := warningsByCode(report, lintCodeRowsOverlap)
	if len(overlaps) != 1 || overlaps[0].Percent != 66 {
		t.Fatalf("overlaps = %+v", overlaps)
	}
	if got := overlaps[0].Rows; len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("affected rows = %+v", got)
	}
}

func TestCatalogLintFlagsDuplicateRowNamesDifferingInCaseOrSpacing(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"a","name":"Nye film"},
		{"id":"b","name":"NYE FILM"},
		{"id":"c","name":" Nye  film "},
		{"id":"d","name":"Nye\tfilm"},
		{"id":"e","name":"Film · Nye film"},
		{"id":"f","name":"Klassikere"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"a": itemsWith("a", 5), "b": itemsWith("b", 5), "c": itemsWith("c", 5),
		"d": itemsWith("d", 5), "e": itemsWith("e", 5), "f": itemsWith("f", 5),
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	if len(report.Errors) != 0 {
		t.Fatalf("errors = %v", report.Errors)
	}
	duplicates := warningsByCode(report, lintCodeDuplicateName)
	if len(duplicates) != 1 || duplicates[0].Count != 5 || len(duplicates[0].Rows) != 5 {
		t.Fatalf("duplicates = %+v", duplicates)
	}
	for i, wantID := range []string{"a", "b", "c", "d", "e"} {
		if duplicates[0].Rows[i].ID != wantID {
			t.Fatalf("duplicate rows = %+v", duplicates[0].Rows)
		}
	}
}

func TestCatalogLintDuplicateNamesAreScopedPerLibrary(t *testing.T) {
	config := `{"libraries":[
		{"id":"a","name":"Film","type":"movie","rows":[{"id":"a1","name":"Populære"},{"id":"a2","name":"Populære"}]},
		{"id":"b","name":"Serier","type":"series","rows":[{"id":"b1","name":"Populære"},{"id":"b2","name":"Populære"}]},
		{"id":"c","name":"Børnefilm","type":"movie","rows":[{"id":"c1","name":"Populære"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"a1": itemsWith("a1", 5), "a2": itemsWith("a2", 5), "b1": itemsWith("b1", 5),
		"b2": itemsWith("b2", 5), "c1": itemsWith("c1", 5),
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	duplicates := warningsByCode(report, lintCodeDuplicateName)
	if len(duplicates) != 2 {
		t.Fatalf("duplicates = %+v", duplicates)
	}
	if duplicates[0].Rows[0].Library != "Film" || duplicates[1].Rows[0].Library != "Serier" {
		t.Fatalf("duplicate libraries = %+v", duplicates)
	}
}

func TestCatalogLintKidsAgeBoundaryAndUnknownAges(t *testing.T) {
	config := `{"libraries":[{"id":"kids-film","name":"Børnefilm","type":"movie","match":{"max_age":6},"rows":[
		{"id":"pop","name":"Populære"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"pop": {
		{ID: "tt1", Name: "Seks", Age: testAge(6)},
		{ID: "tt2", Name: "Fem", Age: testAge(5)},
		{ID: "tt3", Name: "Uden alder"},
		{ID: "tt4", Name: "Syv", Age: testAge(7)},
		{ID: "tt5", Name: "Otte", Age: testAge(8)},
	}}}
	report := lintCatalogReport([]byte(config), snapshot, true)
	age := warningsByCode(report, lintCodeKidsAgeAbove)
	if len(age) != 1 {
		t.Fatalf("age warnings = %+v", age)
	}
	if got := age[0]; got.AgeLimit != 6 || got.Count != 2 || strings.Join(got.Titles, "|") != "Syv|Otte" {
		t.Fatalf("age warning = %+v", got)
	}
	// Unknown ages alone are never treated as above the limit.
	unknown := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"pop": {
		{ID: "tt1", Name: "En"}, {ID: "tt2", Name: "To"}, {ID: "tt3", Name: "Tre"},
		{ID: "tt4", Name: "Fire"}, {ID: "tt5", Name: "Fem"},
	}}}
	if got := lintCatalogReport([]byte(config), unknown, true); len(warningsByCode(got, lintCodeKidsAgeAbove)) != 0 {
		t.Fatalf("unknown ages flagged: %+v", got.Warnings)
	}
}

func TestCatalogLintTalkSoapSignals(t *testing.T) {
	config := `{"libraries":[{"id":"kids-serier","name":"Børneserier","type":"series","match":{"max_age":9},"rows":[{"id":"pop","name":"Populære"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"pop": {
		{ID: "tt1", Name: "MorgenTV", Genres: []string{" TALK-SHOW "}},
		{ID: "tt2", Name: "Genvej", Genres: []string{"Soap Opera"}},
		{ID: "tt3", Name: "Naboen", Genres: []string{"sæbeopera", "Drama"}},
		// A talk-ish title without a talk/soap genre is not evidence of a talk show.
		{ID: "tt4", Name: "The Tonight Show", Genres: []string{"Drama"}},
		{ID: "tt5", Name: "En sæbeopera i provinsen"},
		{ID: "tt6", Name: "Frost", Genres: []string{"Animation"}},
	}}}
	report := lintCatalogReport([]byte(config), snapshot, true)
	leaks := warningsByCode(report, lintCodeKidsTalkSoap)
	if len(leaks) != 1 || leaks[0].Count != 3 {
		t.Fatalf("leaks = %+v", leaks)
	}
	if strings.Join(leaks[0].Titles, "|") != "MorgenTV|Genvej|Naboen" {
		t.Fatalf("titles = %v", leaks[0].Titles)
	}
}

func TestCatalogLintKidsTalkSoapSamplesAtMostThreeTitles(t *testing.T) {
	config := `{"libraries":[{"id":"kids-serier","name":"Børneserier","type":"series","match":{"max_age":9},"rows":[{"id":"pop","name":"Populære"}]}]}`
	items := make([]catalogSnapshotItem, 0, 5)
	for i, name := range []string{"Et", "To", "Tre", "Fire"} {
		items = append(items, catalogSnapshotItem{ID: fmt.Sprintf("tt%d", i), Name: name, Genres: []string{"Talk"}})
	}
	items = append(items, catalogSnapshotItem{ID: "tt9", Name: "Fem", Genres: []string{"Animation"}})
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"pop": items}}
	report := lintCatalogReport([]byte(config), snapshot, true)
	leaks := warningsByCode(report, lintCodeKidsTalkSoap)
	if len(leaks) != 1 || leaks[0].Count != 4 || len(leaks[0].Titles) != catalogLintTitleSamples {
		t.Fatalf("leaks = %+v", leaks)
	}
}

func TestCatalogLintManyLibraries(t *testing.T) {
	libraryConfigs := make([]string, 0, 12)
	catalogs := map[string][]catalogSnapshotItem{}
	for i := 0; i < 12; i++ {
		kind := "movie"
		if i%2 == 1 {
			kind = "series"
		}
		libraryID := fmt.Sprintf("lib%d", i)
		rowA := fmt.Sprintf("%s-a", libraryID)
		rowB := fmt.Sprintf("%s-b", libraryID)
		libraryConfigs = append(libraryConfigs, fmt.Sprintf(
			`{"id":%q,"name":"Bibliotek %d","type":%q,"rows":[{"id":%q,"name":"Populære"},{"id":%q,"name":"Nye"}]}`,
			libraryID, i, kind, rowA, rowB))
		catalogs[rowA] = itemsWith(rowA, 6)
		catalogs[rowB] = itemsWith(rowB, 6)
	}
	config := `{"libraries":[` + strings.Join(libraryConfigs, ",") + `]}`
	report := lintCatalogReport([]byte(config), &catalogSnapshot{Catalogs: catalogs}, false)
	if len(report.Errors) != 0 || report.Rows != 24 {
		t.Fatalf("errors = %v rows = %d", report.Errors, report.Rows)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("warnings = %+v", report.Warnings)
	}
}
