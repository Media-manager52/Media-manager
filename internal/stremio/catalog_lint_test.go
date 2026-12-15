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

func TestCatalogLintZeroAndExactlyMinimumTitleCounts(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"zero","name":"Tom"},
		{"id":"four","name":"Fire"},
		{"id":"five","name":"Fem"},
		{"id":"six","name":"Seks"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"zero": {},
		"four": itemsWith("four", 4),
		"five": itemsWith("five", 5),
		"six":  itemsWith("six", 6),
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	if len(report.Errors) != 0 {
		t.Fatalf("errors = %v", report.Errors)
	}
	empty := warningsByCode(report, lintCodeRowEmpty)
	if len(empty) != 1 || empty[0].Rows[0].ID != "zero" {
		t.Fatalf("empty warnings = %+v", empty)
	}
	tooFew := warningsByCode(report, lintCodeRowTooFew)
	if len(tooFew) != 1 || tooFew[0].Rows[0].ID != "four" || tooFew[0].Count != 4 {
		t.Fatalf("too-few warnings = %+v", tooFew)
	}
	if overlaps := warningsByCode(report, lintCodeRowsOverlap); len(overlaps) != 0 {
		t.Fatalf("unrelated rows reported as overlapping: %+v", overlaps)
	}
}

func TestCatalogLintOverlapThresholdIsExclusive(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"a","name":"A"},{"id":"b","name":"B"}]}]}`
	// Three shared titles of five combined is exactly 60 %.
	boundary := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"a": {{ID: "tt1"}, {ID: "tt2"}, {ID: "tt3"}, {ID: "tt4"}},
		"b": {{ID: "tt1"}, {ID: "tt2"}, {ID: "tt3"}, {ID: "tt5"}},
	}}
	report := lintCatalogReport([]byte(config), boundary, false)
	if overlaps := warningsByCode(report, lintCodeRowsOverlap); len(overlaps) != 0 {
		t.Fatalf("exactly 60 %% overlap warned: %+v", overlaps)
	}
	// Four shared titles of six combined is above the threshold.
	over := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"a": {{ID: "tt1"}, {ID: "tt2"}, {ID: "tt3"}, {ID: "tt4"}, {ID: "tt5"}},
		"b": {{ID: "tt1"}, {ID: "tt2"}, {ID: "tt3"}, {ID: "tt4"}, {ID: "tt6"}},
	}}
	report = lintCatalogReport([]byte(config), over, false)
	overlaps := warningsByCode(report, lintCodeRowsOverlap)
	if len(overlaps) != 1 || overlaps[0].Percent != 66 {
		t.Fatalf("overlaps = %+v", overlaps)
	}
}

func TestCatalogLintDuplicateNamesIgnoreCaseAndSpacing(t *testing.T) {
	config := `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"a","name":"Populære"},
		{"id":"b","name":"  POPULÆRE  "},
		{"id":"c","name":"film · populære"},
		{"id":"d","name":"Populære  Film"},
		{"id":"e","name":"Populære Film"},
		{"id":"f","name":"Nye"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"a": itemsWith("a", 5), "b": itemsWith("b", 5), "c": itemsWith("c", 5),
		"d": itemsWith("d", 5), "e": itemsWith("e", 5), "f": itemsWith("f", 5),
	}}
	report := lintCatalogReport([]byte(config), snapshot, false)
	duplicates := warningsByCode(report, lintCodeDuplicateName)
	if len(duplicates) != 2 {
		t.Fatalf("duplicates = %+v", duplicates)
	}
	first := duplicates[0]
	if first.Count != 3 || len(first.Rows) != 3 {
		t.Fatalf("first duplicate group = %+v", first)
	}
	for i, want := range []string{"a", "b", "c"} {
		if first.Rows[i].ID != want {
			t.Fatalf("first duplicate rows = %+v", first.Rows)
		}
	}
	second := duplicates[1]
	if second.Count != 2 || len(second.Rows) != 2 || second.Rows[0].ID != "d" || second.Rows[1].ID != "e" {
		t.Fatalf("second duplicate group = %+v", second)
	}
}

func TestCatalogLintKidsAgeIgnoresTitlesWithoutAge(t *testing.T) {
	config := `{"libraries":[{"id":"kids-film","name":"Børnefilm","type":"movie","match":{"max_age":7},"rows":[
		{"id":"pop","name":"Populære"},
		{"id":"strict","name":"Mindste","match":{"max_age":4}}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{
		"pop": {
			{ID: "a", Name: "Ingen alder"},
			{ID: "b", Name: "Fire", Age: testAge(4)},
			{ID: "c", Name: "Syv", Age: testAge(7)},
			{ID: "d", Name: "Otte", Age: testAge(8)},
			{ID: "e", Name: "Tom"},
		},
		"strict": {
			{ID: "a", Name: "Ingen alder"},
			{ID: "b", Name: "Tre", Age: testAge(3)},
			{ID: "c", Name: "Fire", Age: testAge(4)},
			{ID: "d", Name: "Fem", Age: testAge(5)},
			{ID: "e", Name: "Otte", Age: testAge(8)},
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
	if got := byRow["pop"]; got.Count != 1 || strings.Join(got.Titles, "|") != "Otte" || got.AgeLimit != 7 {
		t.Fatalf("pop age warning = %+v", got)
	}
	if got := byRow["strict"]; got.Count != 2 || strings.Join(got.Titles, "|") != "Fem|Otte" || got.AgeLimit != 4 {
		t.Fatalf("strict age warning = %+v", got)
	}
}

func TestCatalogLintTalkSoapIsDetectedByGenreOnly(t *testing.T) {
	config := `{"libraries":[{"id":"kids-serier","name":"Børneserier","type":"series","match":{"max_age":9},"rows":[{"id":"pop","name":"Populære"}]}]}`
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"pop": {
		{ID: "tt1", Name: "The Tonight Show"},
		{ID: "tt2", Name: "Bluey", Genres: []string{" Talk "}},
		{ID: "tt3", Name: "Coronation Street", Genres: []string{"SOAP"}},
		{ID: "tt4", Name: "En dansk serie", Genres: []string{"Sæbeopera"}},
		{ID: "tt5", Name: "Frost", Genres: []string{"Animation"}},
	}}}
	report := lintCatalogReport([]byte(config), snapshot, true)
	leaks := warningsByCode(report, lintCodeKidsTalkSoap)
	if len(leaks) != 1 {
		t.Fatalf("talk/soap warnings = %+v", leaks)
	}
	if leaks[0].Count != 3 || strings.Join(leaks[0].Titles, "|") != "Bluey|Coronation Street|En dansk serie" {
		t.Fatalf("talk/soap warning = %+v", leaks[0])
	}
}

func TestCatalogLintManyLibraries(t *testing.T) {
	const libraries = 25
	var config strings.Builder
	config.WriteString(`{"libraries":[`)
	catalogs := map[string][]catalogSnapshotItem{}
	for i := 0; i < libraries; i++ {
		if i > 0 {
			config.WriteString(",")
		}
		libraryID := fmt.Sprintf("lib-%d", i)
		libraryName := fmt.Sprintf("Bibliotek %d", i)
		config.WriteString(fmt.Sprintf(`{"id":%q,"name":%q,"type":"movie","rows":[`, libraryID, libraryName))
		for rowIndex, rowName := range []string{"Populære", "Nye"} {
			if rowIndex > 0 {
				config.WriteString(",")
			}
			rowID := fmt.Sprintf("%s-row-%d", libraryID, rowIndex)
			config.WriteString(fmt.Sprintf(`{"id":%q,"name":%q}`, rowID, rowName))
			catalogs[rowID] = itemsWith(rowID, 5)
		}
		config.WriteString("]}")
	}
	config.WriteString("]}")
	report := lintCatalogReport([]byte(config.String()), &catalogSnapshot{Catalogs: catalogs}, false)
	if len(report.Errors) != 0 {
		t.Fatalf("errors = %v", report.Errors)
	}
	if report.Rows != libraries*2 {
		t.Fatalf("rows = %d, want %d", report.Rows, libraries*2)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("warnings = %+v", report.Warnings)
	}
}
