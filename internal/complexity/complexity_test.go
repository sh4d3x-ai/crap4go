package complexity

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAnalyzeErrNoMatchingFiles(t *testing.T) {
	t.Parallel()

	_, err := Analyze(fstest.MapFS{
		"p/a.go": &fstest.MapFile{Data: []byte("package p\nfunc F() {}\n")},
	}, "example.com/p", Options{Sources: []string{"./typo/..."}})
	if !errors.Is(err, ErrNoMatchingFiles) {
		t.Fatalf("Analyze() error = %v, want ErrNoMatchingFiles", err)
	}
}

func TestAnalyzePositionalPatternsReplaceSources(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"a/a.go": &fstest.MapFile{Data: []byte("package a\nfunc A() {}\n")},
		"b/b.go": &fstest.MapFile{Data: []byte("package b\nfunc B() {}\n")},
	}
	units, err := Analyze(files, "example.com/root", Options{
		Sources:  []string{"./..."},
		Patterns: []string{"./a"},
	})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 1 || units[0].File != "a/a.go" {
		t.Fatalf("Analyze() units = %v, want only a/a.go", units)
	}
}

func TestAnalyzeTrailingSlashPattern(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"internal/cli/a.go": &fstest.MapFile{Data: []byte("package cli\nfunc A() {}\n")},
	}
	units, err := Analyze(files, "example.com/root", Options{Patterns: []string{"./internal/cli/"}})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 1 || units[0].File != "internal/cli/a.go" {
		t.Fatalf("Analyze() units = %v, want internal/cli/a.go", units)
	}
}

func TestAnalyzeBackslashPattern(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"internal/cli/a.go": &fstest.MapFile{Data: []byte("package cli\nfunc A() {}\n")},
	}
	units, err := Analyze(files, "example.com/root", Options{
		Sources:  []string{`.\internal\cli`},
		Exclude:  []string{`vendor\**`},
		Patterns: nil,
	})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 1 || units[0].File != "internal/cli/a.go" {
		t.Fatalf("Analyze() units = %v, want internal/cli/a.go", units)
	}
}

func TestAnalyzeDotPatternsSelectWholeModule(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"root.go":       &fstest.MapFile{Data: []byte("package root\nfunc Root() {}\n")},
		"internal/a.go": &fstest.MapFile{Data: []byte("package internal\nfunc A() {}\n")},
	}
	for _, pattern := range []string{".", "./", `.\`} {
		t.Run(pattern, func(t *testing.T) {
			units, err := Analyze(files, "example.com/root", Options{Patterns: []string{pattern}})
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if len(units) != 2 {
				t.Fatalf("Analyze() units = %v, want whole module", units)
			}
		})
	}
}

func TestAnalyzeMalformedPattern(t *testing.T) {
	t.Parallel()

	_, err := Analyze(fstest.MapFS{
		"p/a.go": &fstest.MapFile{Data: []byte("package p\nfunc F() {}\n")},
	}, "example.com/root", Options{Patterns: []string{"["}})
	if err == nil {
		t.Fatal("Analyze() error = nil, want malformed pattern error")
	}
	if !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("Analyze() error = %v, want ErrInvalidPattern", err)
	}
}

func TestAnalyzeDoublestarPatterns(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"internal/mocks/x.go":     &fstest.MapFile{Data: []byte("package mocks\nfunc X() {}\n")},
		"internal/mocks/a/b/m.go": &fstest.MapFile{Data: []byte("package mocks\nfunc M() {}\n")},
		"a/c.go":                  &fstest.MapFile{Data: []byte("package a\nfunc C() {}\n")},
		"a/x/y/c.go":              &fstest.MapFile{Data: []byte("package a\nfunc DeepC() {}\n")},
		"pkg/sub/f.go":            &fstest.MapFile{Data: []byte("package sub\nfunc F() {}\n")},
		"pkg/x/sub/f.go":          &fstest.MapFile{Data: []byte("package sub\nfunc DeepF() {}\n")},
	}
	units, err := Analyze(files, "example.com/root", Options{
		Sources: []string{"pkg/**/sub/*.go"},
		Exclude: []string{"internal/mocks/**", "a/**/c.go"},
	})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 2 {
		t.Fatalf("Analyze() units = %v, want two pkg units", units)
	}
}

func TestAnalyzeSkipsNestedGoMod(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"go.mod":     &fstest.MapFile{Data: []byte("module example.com/root\n")},
		"p/a.go":     &fstest.MapFile{Data: []byte("package p\nfunc A() {}\n")},
		"sub/go.mod": &fstest.MapFile{Data: []byte("module example.com/sub\n")},
		"sub/p/s.go": &fstest.MapFile{Data: []byte("package p\nfunc S() {}\n")},
	}
	units, err := Analyze(files, "example.com/root", Options{})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 1 || units[0].File != "p/a.go" {
		t.Fatalf("Analyze() units = %v, want only root p/a.go", units)
	}
}

func TestSameLineFunctionsAndVarLiteralsHaveDistinctColumns(t *testing.T) {
	t.Parallel()

	src := "package p\nfunc a() int { return 1 }; func b() int { return 2 }\nvar f = func() int { return 3 }; var g = func() int { return 4 }\n"
	units, err := Analyze(fstest.MapFS{"p.go": &fstest.MapFile{Data: []byte(src)}}, "example.com/p", Options{})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 4 {
		t.Fatalf("Analyze() units = %v, want 4", units)
	}
	seen := make(map[string]Unit)
	for _, unit := range units {
		seen[unit.ID] = unit
	}
	for _, id := range []string{"example.com/p.a", "example.com/p.b", "f", "g"} {
		unit, ok := seen[id]
		if !ok {
			t.Errorf("missing unit %q", id)
			continue
		}
		if unit.Col <= 0 || unit.EndCol <= 0 {
			t.Errorf("unit %q columns = %d,%d, want positive", id, unit.Col, unit.EndCol)
		}
	}
	if seen["example.com/p.a"].Col == seen["example.com/p.b"].Col {
		t.Errorf("same-line functions have identical columns: %+v", units)
	}
	if seen["f"].Col == seen["g"].Col {
		t.Errorf("same-line var literals have identical columns: %+v", units)
	}
}

func TestAnalyzeCountingRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want map[string]int
	}{
		{name: "plain", src: "package p\nfunc Plain() {}\n", want: map[string]int{"example.com/p.Plain": 1}},
		{name: "if", src: "package p\nfunc F(x bool) { if x {} }\n", want: map[string]int{"example.com/p.F": 2}},
		{name: "else if", src: "package p\nfunc F(x, y bool) { if x {} else if y {} }\n", want: map[string]int{"example.com/p.F": 3}},
		{name: "for", src: "package p\nfunc F(xs []int) { for range xs {} }\n", want: map[string]int{"example.com/p.F": 2}},
		{name: "infinite for", src: "package p\nfunc F() { for {} }\n", want: map[string]int{"example.com/p.F": 2}},
		{name: "classic for", src: "package p\nfunc F() { for i := 0; i < 10; i++ {} }\n", want: map[string]int{"example.com/p.F": 2}},
		{name: "binary operators", src: "package p\nfunc F(a, b, c bool) { if a && b || c {} }\n", want: map[string]int{"example.com/p.F": 4}},
		{name: "switch", src: "package p\nfunc F(x int) { switch x { case 1: case 2: default: } }\n", want: map[string]int{"example.com/p.F": 3}},
		{name: "type switch", src: "package p\nfunc F(x any) { switch x.(type) { case int: case string: default: } }\n", want: map[string]int{"example.com/p.F": 3}},
		{name: "select", src: "package p\nfunc F(a, b chan int) { select { case <-a: case <-b: default: } }\n", want: map[string]int{"example.com/p.F": 3}},
		{name: "closure rolls up", src: "package p\nfunc F(x bool) { _ = func() { if x {} }; if x {} }\n", want: map[string]int{"example.com/p.F": 3}},
		{name: "method strips type parameters", src: "package p\ntype List[T any] []T\nfunc (*List[T]) Push(v T) {}\n", want: map[string]int{"example.com/p.(*List).Push": 1}},
		{name: "generic multi-parameter receiver", src: "package p\ntype Pair[K, V any] struct{}\nfunc (*Pair[K, V]) M() {}\n", want: map[string]int{"example.com/p.(*Pair).M": 1}},
		{name: "package var closure", src: "package p\nvar callback = func(x bool) { if x {} }\n", want: map[string]int{"callback": 2}},
		{name: "package var empty collection", src: "package p\nvar ()\n", want: map[string]int{}},
		{name: "package var one name", src: "package p\nvar callback = func() {}\n", want: map[string]int{"callback": 1}},
		{name: "package var three names", src: "package p\nvar a, b, callback = 1, 2, func(x bool) { if x {} }\n", want: map[string]int{"callback": 2}},
		{name: "package var mixed non-func", src: "package p\nvar a = 1\nvar callback = func() {}\nvar b, c = 2, 3\n", want: map[string]int{"callback": 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mapFS := fstest.MapFS{"p.go": &fstest.MapFile{Data: []byte(tt.src)}}
			units, err := Analyze(mapFS, "example.com/p", Options{})
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			got := make(map[string]int, len(units))
			for _, unit := range units {
				got[unit.ID] = unit.Complexity
			}
			if len(got) != len(tt.want) {
				t.Fatalf("Analyze() got %v, want %v", got, tt.want)
			}
			for id, complexity := range tt.want {
				if got[id] != complexity {
					t.Errorf("complexity[%q] = %d, want %d", id, got[id], complexity)
				}
			}
		})
	}
}

func TestAnalyzeExclusionsAndCollections(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"main.go":       &fstest.MapFile{Data: []byte("package p\nfunc Kept() {}\n")},
		"x_test.go":     &fstest.MapFile{Data: []byte("package p\nfunc TestOnly() {}\n")},
		"generated.go":  &fstest.MapFile{Data: []byte("// Code generated by fixture. DO NOT EDIT.\n\npackage p\nfunc Generated() {}\n")},
		"vendor/a.go":   &fstest.MapFile{Data: []byte("package a\nfunc Vendor() {}\n")},
		"testdata/a.go": &fstest.MapFile{Data: []byte("package a\nfunc Fixture() {}\n")},
		".hidden/a.go":  &fstest.MapFile{Data: []byte("package a\nfunc Hidden() {}\n")},
		"_hidden/a.go":  &fstest.MapFile{Data: []byte("package a\nfunc Underscore() {}\n")},
	}

	units, err := Analyze(files, "example.com/p", Options{})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 1 || units[0].ID != "example.com/p.Kept" {
		t.Fatalf("Analyze() units = %v, want only Kept", units)
	}

	empty, err := Analyze(fstest.MapFS{}, "example.com/p", Options{})
	if !errors.Is(err, ErrNoMatchingFiles) {
		t.Fatalf("Analyze(empty) = %v, %v, want ErrNoMatchingFiles", empty, err)
	}
}

func TestAnalyzeSyntaxErrorHasFileContext(t *testing.T) {
	t.Parallel()

	_, err := Analyze(fstest.MapFS{
		"broken.go": &fstest.MapFile{Data: []byte("package p\nfunc Broken( {\n")},
	}, "example.com/p", Options{})
	if err == nil {
		t.Fatal("Analyze() error = nil, want syntax error")
	}
	if !strings.Contains(err.Error(), "broken.go") {
		t.Fatalf("Analyze() error = %q, want file context", err)
	}
}

func TestAnalyzeFileBranches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		file      string
		fsys      fstest.MapFS
		wantUnits int
		wantErr   bool
	}{
		{name: "non go", file: "asset.txt", fsys: fstest.MapFS{}, wantUnits: 0},
		{name: "test file", file: "p_test.go", fsys: fstest.MapFS{}, wantUnits: 0},
		{name: "read error", file: "missing.go", fsys: fstest.MapFS{}, wantErr: true},
		{name: "generated", file: "generated.go", fsys: fstest.MapFS{"generated.go": &fstest.MapFile{Data: []byte("// Code generated by x. DO NOT EDIT.\npackage p\nfunc F() {}\n")}}, wantUnits: 0},
		{name: "function without body", file: "sub/p.go", fsys: fstest.MapFS{"sub/p.go": &fstest.MapFile{Data: []byte("package p\nfunc F()\n")}}, wantUnits: 0},
		{name: "var and const declarations", file: "sub/p.go", fsys: fstest.MapFS{"sub/p.go": &fstest.MapFile{Data: []byte("package p\nconst C = 1\nvar callback = func() {}\n")}}, wantUnits: 1},
		{name: "syntax error", file: "broken.go", fsys: fstest.MapFS{"broken.go": &fstest.MapFile{Data: []byte("package p\nfunc F( {\n")}}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			units, err := analyzeFile(tt.fsys, tt.file, "example.com/root")
			if (err != nil) != tt.wantErr {
				t.Fatalf("analyzeFile() error = %v, wantErr %v", err, tt.wantErr)
			}
			if len(units) != tt.wantUnits {
				t.Fatalf("analyzeFile() units = %v, want %d", units, tt.wantUnits)
			}
		})
	}
}

func TestReceiverIdentityIsDeterministic(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want string
	}{
		{name: "paren", src: "package p\ntype T struct{}\nfunc (T) M() {}\n", want: "example.com/p.(T).M"},
		{name: "star paren", src: "package p\ntype T struct{}\nfunc (*(T)) M() {}\n", want: "example.com/p.(*T).M"},
		{name: "slice unsupported", src: "package p\nfunc ([]int) M() {}\n", want: "example.com/p.(?).M"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mapFS := fstest.MapFS{"p.go": &fstest.MapFile{Data: []byte(tt.src)}}
			first, err := Analyze(mapFS, "example.com/p", Options{})
			if err != nil {
				t.Fatalf("first Analyze() error = %v", err)
			}
			second, err := Analyze(mapFS, "example.com/p", Options{})
			if err != nil {
				t.Fatalf("second Analyze() error = %v", err)
			}
			if len(first) != 1 || len(second) != 1 {
				t.Fatalf("Analyze() units = %v / %v, want one unit", first, second)
			}
			if first[0].ID != second[0].ID {
				t.Fatalf("unit IDs differ: %q != %q", first[0].ID, second[0].ID)
			}
			if first[0].ID != tt.want {
				t.Errorf("unit ID = %q, want %q", first[0].ID, tt.want)
			}
		})
	}
}

func TestSourceSelectedPatterns(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{
		"main.go":      &fstest.MapFile{Data: []byte("package p\nfunc Root() {}\n")},
		"sub/child.go": &fstest.MapFile{Data: []byte("package sub\nfunc Child() {}\n")},
	}

	root, err := Analyze(files, "example.com/p", Options{Sources: []string{"."}})
	if err != nil {
		t.Fatalf("Analyze(dot) error = %v", err)
	}
	if len(root) != 2 {
		t.Fatalf("Analyze(dot) = %v, want whole module", root)
	}

	emptyExclude, err := Analyze(files, "example.com/p", Options{Exclude: []string{""}})
	if err != nil {
		t.Fatalf("Analyze(empty exclude) error = %v", err)
	}
	if len(emptyExclude) != 2 {
		t.Fatalf("Analyze(empty exclude) = %v, want both files", emptyExclude)
	}
}

type readErrorFS struct {
	fstest.MapFS
}

func (f readErrorFS) Open(name string) (fs.File, error) {
	if strings.HasSuffix(name, ".bin") {
		return nil, fs.ErrInvalid
	}
	return f.MapFS.Open(name)
}

func (f readErrorFS) ReadFile(name string) ([]byte, error) {
	if strings.HasSuffix(name, ".bin") {
		return nil, fs.ErrInvalid
	}
	return f.MapFS.ReadFile(name)
}

func TestAnalyzeSkipsNonGoBeforeRead(t *testing.T) {
	t.Parallel()

	fsys := readErrorFS{MapFS: fstest.MapFS{
		"main.go":   &fstest.MapFile{Data: []byte("package p\nfunc Kept() {}\n")},
		"asset.bin": &fstest.MapFile{Data: []byte("not go")},
	}}
	units, err := Analyze(fsys, "example.com/p", Options{})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(units) != 1 || units[0].ID != "example.com/p.Kept" {
		t.Fatalf("Analyze() = %v, want only Kept", units)
	}
}

func TestBenchmarkFixtureHandVerified(t *testing.T) {
	t.Parallel()

	fsys := osDirFS("../../testdata/complexity_basic")
	units, err := Analyze(fsys, "fixture.local/complexity_basic", Options{})
	if err != nil {
		t.Fatalf("Analyze(fixture) error = %v", err)
	}
	expectedData, err := os.ReadFile("../../testdata/complexity_basic/expected.json")
	if err != nil {
		t.Fatalf("ReadFile(expected.json) error = %v", err)
	}
	var want []Unit
	if err := json.Unmarshal(expectedData, &want); err != nil {
		t.Fatalf("json.Unmarshal(expected.json) error = %v", err)
	}
	if len(units) != len(want) {
		t.Fatalf("Analyze(fixture) got %v, want %v", units, want)
	}
	for i := range want {
		if units[i] != want[i] {
			t.Errorf("unit[%d] = %+v, want %+v", i, units[i], want[i])
		}
	}
}

func osDirFS(root string) fs.FS {
	return os.DirFS(root)
}
