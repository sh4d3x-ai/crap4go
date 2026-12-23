package coverage

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestChangedLineCoverage(t *testing.T) {
	t.Parallel()

	blocks := []Block{
		{File: "a.go", StartLine: 10, EndLine: 12, NumStmts: 4, Count: 1},
		{File: "a.go", StartLine: 13, EndLine: 15, NumStmts: 6, Count: 0},
		{File: "b.go", StartLine: 10, EndLine: 20, NumStmts: 100, Count: 1},
	}

	tests := []struct {
		name        string
		changed     map[string][]LineRange
		wantCovered int
		wantTotal   int
		wantPercent float64
	}{
		{
			name:        "overlap inclusion",
			changed:     map[string][]LineRange{"a.go": {{Start: 11, End: 14}}},
			wantCovered: 4,
			wantTotal:   10,
			wantPercent: 40,
		},
		{
			name:        "partial overlap",
			changed:     map[string][]LineRange{"a.go": {{Start: 12, End: 13}}},
			wantCovered: 4,
			wantTotal:   10,
			wantPercent: 40,
		},
		{
			name:        "exclusion of other lines",
			changed:     map[string][]LineRange{"a.go": {{Start: 20, End: 21}}},
			wantCovered: 0,
			wantTotal:   0,
			wantPercent: 100,
		},
		{
			name:        "other files ignored",
			changed:     map[string][]LineRange{"c.go": {{Start: 10, End: 20}}},
			wantCovered: 0,
			wantTotal:   0,
			wantPercent: 100,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			covered, total, percent := ChangedLineCoverage(blocks, tt.changed)
			if covered != tt.wantCovered || total != tt.wantTotal || percent != tt.wantPercent {
				t.Fatalf("ChangedLineCoverage() = (%d, %d, %v), want (%d, %d, %v)",
					covered, total, percent, tt.wantCovered, tt.wantTotal, tt.wantPercent)
			}
		})
	}
}

func TestChangedLineCoverageUntrackedFileRangeCountsEveryBlock(t *testing.T) {
	t.Parallel()

	blocks := []Block{
		{File: "untracked.go", StartLine: 1, EndLine: 3, NumStmts: 2, Count: 1},
		{File: "untracked.go", StartLine: 20, EndLine: 25, NumStmts: 4, Count: 0},
		{File: "tracked.go", StartLine: 1, EndLine: 100, NumStmts: 7, Count: 1},
	}

	covered, total, percent := ChangedLineCoverage(blocks, map[string][]LineRange{
		"untracked.go": {{Start: 1, End: math.MaxInt}},
	})
	if covered != 2 || total != 6 || percent != float64(2)*100/float64(6) {
		t.Fatalf("ChangedLineCoverage() = (%d, %d, %v), want (2, 6, %v)",
			covered, total, percent, float64(2)*100/float64(6))
	}
}

func TestChangedLineCoverageCountsOverlappingRangesOncePerBlock(t *testing.T) {
	t.Parallel()

	blocks := []Block{
		{File: "a.go", StartLine: 10, EndLine: 12, NumStmts: 4, Count: 1},
		{File: "a.go", StartLine: 13, EndLine: 15, NumStmts: 6, Count: 0},
	}
	changed := map[string][]LineRange{
		"a.go": {
			{Start: 11, End: 13},
			{Start: 12, End: 14},
		},
	}

	covered, total, percent := ChangedLineCoverage(blocks, changed)
	if covered != 4 || total != 10 || percent != 40 {
		t.Fatalf("ChangedLineCoverage() = (%d, %d, %v), want (4, 10, 40)",
			covered, total, percent)
	}
}

func TestParseProfile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		profile    string
		modulePath string
		want       []Block
		wantErr    bool
	}{
		{
			name:       "header only",
			profile:    "mode: set\n",
			modulePath: "example.com/mod",
			want:       []Block{},
		},
		{
			name:       "set count and atomic modes",
			profile:    "mode: set\nexample.com/mod/a.go:1.1,2.2 3 1\n",
			modulePath: "example.com/mod",
			want:       []Block{{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 1}},
		},
		{
			name:       "count mode",
			profile:    "mode: count\nexample.com/mod/a.go:1.1,2.2 2 4\n",
			modulePath: "example.com/mod",
			want:       []Block{{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 2, Count: 4}},
		},
		{
			name:       "atomic mode",
			profile:    "mode: atomic\nexample.com/mod/a.go:1.1,2.2 2 7\n",
			modulePath: "example.com/mod",
			want:       []Block{{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 2, Count: 7}},
		},
		{
			name:       "merged duplicate",
			profile:    "mode: set\nexample.com/mod/a.go:1.1,2.2 3 0\nexample.com/mod/a.go:1.1,2.2 3 1\n",
			modulePath: "example.com/mod",
			want:       []Block{{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 1}},
		},
		{
			name:       "outside module",
			profile:    "mode: set\nexample.com/other/a.go:1.1,2.2 3 1\n",
			modulePath: "example.com/mod",
			want:       []Block{},
		},
		{name: "missing header", profile: "example.com/mod/a.go:1.1,2.2 3 1\n", modulePath: "example.com/mod", wantErr: true},
		{name: "bad mode", profile: "mode: weird\n", modulePath: "example.com/mod", wantErr: true},
		{name: "truncated block", profile: "mode: set\nexample.com/mod/a.go:1.1,2.2 3\n", modulePath: "example.com/mod", wantErr: true},
		{name: "bad numbers", profile: "mode: set\nexample.com/mod/a.go:x.1,2.2 3 1\n", modulePath: "example.com/mod", wantErr: true},
		{name: "inverted range", profile: "mode: set\nexample.com/mod/a.go:5.1,3.2 1 1\n", modulePath: "example.com/mod", wantErr: true},
		{name: "inverted same-line range", profile: "mode: set\nexample.com/mod/a.go:5.5,5.3 1 1\n", modulePath: "example.com/mod", wantErr: true},
		{name: "empty", profile: "", modulePath: "example.com/mod", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseProfile(strings.NewReader(tt.profile), tt.modulePath)
			if tt.wantErr {
				if err == nil {
					t.Fatal("ParseProfile() error = nil, want error")
				}
				if tt.profile != "" && !strings.Contains(err.Error(), "line") {
					t.Errorf("ParseProfile() error = %q, want line context", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseProfile() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseProfile() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAttributeSameLineByColumn(t *testing.T) {
	t.Parallel()

	units := []UnitRange{
		{ID: "a", File: "a.go", Line: 2, StartLine: 2, StartCol: 1, EndLine: 2, EndCol: 26},
		{ID: "b", File: "a.go", Line: 2, StartLine: 2, StartCol: 28, EndLine: 2, EndCol: 53},
		{ID: "f", File: "a.go", Line: 3, StartLine: 3, StartCol: 22, EndLine: 3, EndCol: 32},
		{ID: "g", File: "a.go", Line: 3, StartLine: 3, StartCol: 55, EndLine: 3, EndCol: 65},
	}
	blocks := []Block{
		{File: "a.go", StartLine: 2, StartCol: 16, EndLine: 2, EndCol: 26, NumStmts: 1, Count: 1},
		{File: "a.go", StartLine: 2, StartCol: 43, EndLine: 2, EndCol: 53, NumStmts: 1, Count: 0},
		{File: "a.go", StartLine: 3, StartCol: 22, EndLine: 3, EndCol: 32, NumStmts: 1, Count: 1},
		{File: "a.go", StartLine: 3, StartCol: 55, EndLine: 3, EndCol: 65, NumStmts: 1, Count: 0},
	}
	got := Attribute(units, blocks)
	for key, want := range map[string]float64{
		"a.go:2:1":  1,
		"a.go:2:28": 0,
		"a.go:3:22": 1,
		"a.go:3:55": 0,
	} {
		stats, ok := got[key]
		if !ok {
			t.Errorf("Attribute() missing %q", key)
			continue
		}
		if stats.Cov != want {
			t.Errorf("Attribute()[%q].Cov = %v, want %v", key, stats.Cov, want)
		}
	}
}

func TestAttribute(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		units  []UnitRange
		blocks []Block
		want   map[string]StatementStats
	}{
		{
			name: "innermost units",
			units: []UnitRange{
				{ID: "Outer", File: "a.go", Line: 1, EndLine: 20},
				{ID: "Inner", File: "a.go", Line: 5, EndLine: 10},
				{ID: "Empty", File: "a.go", Line: 12, EndLine: 12},
				{ID: "OtherFile", File: "b.go", Line: 1, EndLine: 20},
			},
			blocks: []Block{
				{File: "a.go", StartLine: 1, EndLine: 4, NumStmts: 2, Count: 1},
				{File: "a.go", StartLine: 5, EndLine: 8, NumStmts: 3, Count: 1},
				{File: "a.go", StartLine: 9, EndLine: 10, NumStmts: 2, Count: 0},
				{File: "a.go", StartLine: 13, EndLine: 14, NumStmts: 4, Count: 1},
				{File: "missing.go", StartLine: 1, EndLine: 2, NumStmts: 8, Count: 1},
			},
			want: map[string]StatementStats{
				"a.go:1": {Covered: 6, Total: 6, Cov: 1},
				"a.go:5": {Covered: 3, Total: 5, Cov: 0.6},
			},
		},
		{
			name: "empty blocks",
			units: []UnitRange{
				{ID: "A", File: "a.go", Line: 1, EndLine: 10},
				{ID: "B", File: "b.go", Line: 1, EndLine: 10},
			},
			blocks: []Block{},
			want:   map[string]StatementStats{},
		},
		{
			name:   "empty units",
			units:  []UnitRange{},
			blocks: []Block{{File: "a.go", StartLine: 1, EndLine: 2, NumStmts: 1, Count: 1}},
			want:   map[string]StatementStats{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Attribute(tt.units, tt.blocks)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Attribute() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMergeBlock(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		blocks []Block
		want   Block
	}{
		{
			name: "three duplicates covered",
			blocks: []Block{
				{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 0},
				{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 1},
				{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 4},
			},
			want: Block{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 1},
		},
		{
			name: "covered then uncovered",
			blocks: []Block{
				{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 2},
				{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 0},
			},
			want: Block{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 3, Count: 2},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			merged := make(map[blockKey]Block)
			for _, block := range tt.blocks {
				mergeBlock(merged, block)
			}
			if len(merged) != 1 {
				t.Fatalf("mergeBlock() merged length = %d, want 1", len(merged))
			}
			for _, got := range merged {
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("mergeBlock() = %+v, want %+v", got, tt.want)
				}
			}
		})
	}
}

func TestSortedBlocksDeterministicTieBreakers(t *testing.T) {
	t.Parallel()

	merged := map[blockKey]Block{
		{file: "a.go", startLine: 1, startCol: 1, endLine: 2, endCol: 2, numStmts: 2}: {
			File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 2, Count: 3,
		},
		{file: "a.go", startLine: 1, startCol: 1, endLine: 2, endCol: 2, numStmts: 1}: {
			File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 1, Count: 4,
		},
	}
	got := sortedBlocks(merged)
	want := []Block{
		{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 1, Count: 4},
		{File: "a.go", StartLine: 1, StartCol: 1, EndLine: 2, EndCol: 2, NumStmts: 2, Count: 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sortedBlocks() = %+v, want %+v", got, want)
	}
}

func TestAttributeZeroStatementsCoverageOne(t *testing.T) {
	t.Parallel()

	units := []UnitRange{{ID: "NoStatements", File: "a.go", Line: 1, StartLine: 1, EndLine: 1}}
	got := Attribute(units, []Block{{File: "a.go", StartLine: 1, EndLine: 1, NumStmts: 0, Count: 0}})
	if stats, ok := got["a.go:1"]; !ok {
		t.Fatal("Attribute() missing unit")
	} else if stats.Covered != 0 || stats.Total != 0 || stats.Cov != 1 {
		t.Errorf("Attribute() stats = %+v, want zero statements", stats)
	}
}

func TestParseProfileNilReader(t *testing.T) {
	t.Parallel()

	if _, err := ParseProfile(nil, "example.com/mod"); err == nil {
		t.Fatal("ParseProfile(nil) error = nil, want error")
	}
}

func TestTotalStatementCoverage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		blocks      []Block
		wantCovered int
		wantTotal   int
		wantPercent float64
	}{
		{name: "multiple blocks", blocks: []Block{
			{NumStmts: 8, Count: 1},
			{NumStmts: 2, Count: 0},
		}, wantCovered: 8, wantTotal: 10, wantPercent: 80},
		{name: "empty", blocks: nil, wantCovered: 0, wantTotal: 0, wantPercent: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			covered, total, percent := TotalStatementCoverage(tt.blocks)
			if covered != tt.wantCovered || total != tt.wantTotal || percent != tt.wantPercent {
				t.Fatalf("TotalStatementCoverage() = %d, %d, %v; want %d, %d, %v",
					covered, total, percent, tt.wantCovered, tt.wantTotal, tt.wantPercent)
			}
		})
	}
}

func TestCoverageFixtureHandVerified(t *testing.T) {
	t.Parallel()

	profile, err := os.Open("../../testdata/coverage_basic/coverage.out")
	if err != nil {
		t.Fatalf("Open(coverage.out) error = %v", err)
	}
	defer func() {
		_ = profile.Close()
	}()

	blocks, err := ParseProfile(profile, "example.com/fixture")
	if err != nil {
		t.Fatalf("ParseProfile(fixture) error = %v", err)
	}
	units := []UnitRange{
		{ID: "Plain", File: "basic.go", Line: 3, EndLine: 5},
		{ID: "Branch", File: "basic.go", Line: 7, EndLine: 12},
	}
	got := Attribute(units, blocks)

	data, err := os.ReadFile("../../testdata/coverage_basic/expected.json")
	if err != nil {
		t.Fatalf("ReadFile(expected.json) error = %v", err)
	}
	var want map[string]struct {
		Covered int     `json:"covered"`
		Total   int     `json:"total"`
		Cov     float64 `json:"cov"`
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatalf("json.Unmarshal(expected.json) error = %v", err)
	}
	for id, expected := range want {
		actual, ok := got[id]
		if !ok {
			t.Errorf("Attribute(fixture) missing %q", id)
			continue
		}
		if actual.Covered != expected.Covered || actual.Total != expected.Total {
			t.Errorf("stats[%q] = %+v, want covered=%d total=%d", id, actual, expected.Covered, expected.Total)
		}
		if actual.Cov != expected.Cov {
			t.Errorf("cov[%q] = %v, want %v", id, actual.Cov, expected.Cov)
		}
	}
}
