package architecture

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type guideEntry struct {
	Path    string
	Role    string
	Symbols []string
}

var guideRow = regexp.MustCompile("^\\| \\[([^]]+\\.go)\\]\\([.][.]/[.][.]/[.][.]/([^)]*\\.go)\\) \\| ([^|]+) \\| ([^|]+) \\|$")

// TestGoGuide verifies a one-to-one mapping between source files and the
// hand-written package guides. The optional export is a local, offline view.
func TestGoGuide(t *testing.T) {
	root := repoRoot(t)
	guide := filepath.Join(root, "docs", "architecture", "go")
	pages, err := filepath.Glob(filepath.Join(guide, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(guide, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	remaining := make(map[string]string)
	var entries []guideEntry
	for _, page := range pages {
		name := filepath.Base(page)
		if name == "README.md" {
			continue
		}
		if !strings.Contains(string(index), "]("+name+")") {
			t.Errorf("unlinked guide %s", name)
		}
		body, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		start := len(entries)
		for n, line := range strings.Split(string(body), "\n") {
			m := guideRow.FindStringSubmatch(line)
			if m == nil {
				if strings.HasPrefix(line, "| [") {
					t.Errorf("%s:%d malformed guide row", name, n+1)
				}
				continue
			}
			file, role := m[2], strings.TrimSpace(m[3])
			pkg := strings.TrimPrefix(path.Dir(file), "internal/")
			if path.Base(file) != m[1] || strings.ReplaceAll(pkg, "/", "-")+".md" != name || role == "" || strings.Contains(role, "TODO") {
				t.Errorf("%s:%d check file name, package and responsibility", name, n+1)
				continue
			}
			if first, ok := remaining[file]; ok {
				t.Errorf("%s listed twice in %s and %s", file, first, name)
				continue
			}
			remaining[file] = name
			symbols := guideSymbols(t, filepath.Join(root, filepath.FromSlash(file)))
			if !hasGuideSymbol(symbols, m[4]) {
				t.Errorf("%s: check entry point %s in %s", file, m[4], name)
			}
			entries = append(entries, guideEntry{file, role, symbols})
		}
		if len(entries) == start {
			t.Errorf("%s has no Go files", name)
		}
	}
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(full string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(full, ".go") {
				return nil
			}
			rel, err := filepath.Rel(root, full)
			if err != nil {
				return err
			}
			file := filepath.ToSlash(rel)
			if _, ok := remaining[file]; !ok {
				t.Errorf("document %s in docs/architecture/go", file)
			}
			delete(remaining, file)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for file, page := range remaining {
		t.Errorf("remove missing %s from %s", file, page)
	}
	if output := os.Getenv("MM_GO_GUIDE_HTML"); output != "" && !t.Failed() {
		if err := exportGuide(output, entries); err != nil {
			t.Fatal(err)
		}
	}
}
