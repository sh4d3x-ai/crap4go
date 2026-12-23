package complexity

import (
	"testing"
	"testing/fstest"
)

func TestAnalyzeTestAssertionsFlagsEmptyAndCallOnly(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"pkg/a_test.go": &fstest.MapFile{Data: []byte(`package pkg
import "testing"
func TestCallOnly(t *testing.T) { Prod() }
`)},
	}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestCallOnly" || findings[0].File != "pkg/a_test.go" || findings[0].Line != 3 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsAllowsTestingFailures(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestError(t *testing.T) { t.Error("bad") }
func TestErrorf(t *testing.T) { t.Errorf("%s", "bad") }
func TestFatal(t *testing.T) { t.Fatal("bad") }
func TestFatalf(t *testing.T) { t.Fatalf("%s", "bad") }
func TestFail(t *testing.T) { t.Fail() }
func TestFailNow(t *testing.T) { t.FailNow() }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsIsolatedImportedGomega(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"testing"
	"github.com/onsi/gomega"
)
func TestGomega(t *testing.T) { gomega.Expect(1).To(gomega.Equal(1)) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsIsolatedGomega(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"testing"
	. "github.com/onsi/gomega"
)
func TestGomega(t *testing.T) { Expect(1).To(Equal(1)) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestGomega" {
		t.Fatalf("dot-imported gomega limitation finding = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsIsolatedAssertAndRequire(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"errors"
	"testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)
func TestAssertEqual(t *testing.T) { assert.Equal(t, 1, 1) }
func TestRequireNoError(t *testing.T) { require.NoError(t, errors.New("x")) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsReportsUnimportedAssert(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestLocalAssert(t *testing.T) { assert.Equal(t, 1, 1) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestLocalAssert" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsAllowsPointerToTHelperArgument(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestPointerHelper(t *testing.T) { helper(&t) }
func helper(tp **testing.T) {}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsAllowsPanicAndHelpers(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"testing"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	qt "github.com/frankban/quicktest"
)
func TestPanic(t *testing.T) { panic("bad") }
func TestHelper(t *testing.T) { helper(t, 1) }
func TestAssert(t *testing.T) { assert.Equal(t, 1, 1) }
func TestRequire(t *testing.T) { require.NoError(t, nil) }
func TestCmp(t *testing.T) { diff := cmp.Diff(1, 1); if diff != "" { t.Error(diff) } }
func TestQuick(t *testing.T) { qt.Assert(t, true) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsChecksSubtests(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestParent(t *testing.T) {
	t.Run("child", func(t *testing.T) { Prod() })
}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestParent" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsExemptsFuzzAndTestMain(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestMain(m *testing.M) { m.Run() }
func FuzzFoo(f *testing.F) { f.Fuzz(func(t *testing.T, s string) {}) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsHonorsGateExclude(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"p/a_test.go": &fstest.MapFile{Data: []byte("package p\nimport \"testing\"\nfunc TestA(t *testing.T) { Prod() }\n")},
		"p/b_test.go": &fstest.MapFile{Data: []byte("package p\nimport \"testing\"\nfunc TestB(t *testing.T) { Prod() }\n")},
	}
	findings, err := AnalyzeTestAssertions(files, Options{Exclude: []string{"p/b_test.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestA" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsHonorsExplicitTestExclude(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte("package p\nimport \"testing\"\nfunc TestA(t *testing.T) { Prod() }\n")}}
	findings, err := AnalyzeTestAssertions(files, Options{Exclude: []string{"**/*_test.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsReportsRegexpMustCompile(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"regexp"
	"testing"
)
func TestRegexp(t *testing.T) { regexp.MustCompile("x") }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestRegexp" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsAllowsSubtestTFailure(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestParent(t *testing.T) {
	t.Run("sub", func(tt *testing.T) { tt.Errorf("bad") })
}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsSupportsAliasedTestingImport(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import tst "testing"
func TestAlias(t *tst.T) { Prod() }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestAlias" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsReportsUnnamedTestingParameter(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestUnnamed(*testing.T) { Prod() }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestUnnamed" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsReportsDiscardedCmpDiff(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestCmpDiscarded(t *testing.T) { cmp.Diff(1, 2) }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestCmpDiscarded" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsIgnoresLowercaseTestSuffix(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func Testhelper(t *testing.T) { Prod() }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsDeterministicTestingAliases(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	stdt "testing"
	other "testing"
)
func TestAlias(t *stdt.T) { Prod() }
func TestOther(u *other.T) { Prod() }
`)}}
	wantNames := []string{"TestAlias", "TestOther"}
	for run := range 100 {
		findings, err := AnalyzeTestAssertions(files, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(findings) != len(wantNames) {
			t.Fatalf("run %d: findings = %#v", run, findings)
		}
		for i, name := range wantNames {
			if findings[i].Name != name {
				t.Fatalf("run %d: finding %d = %q, want %q", run, i, findings[i].Name, name)
			}
		}
	}
}

func TestAnalyzeTestAssertionsCmpDiffFailureUses(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"testing"
	"github.com/google/go-cmp/cmp"
)
func TestDiscard(t *testing.T) { _ = cmp.Diff(1, 2) }
func TestEmptyIf(t *testing.T) { if cmp.Diff(1, 2) != "" {} }
func TestIfFailure(t *testing.T) { if cmp.Diff(1, 2) != "" { t.Errorf("diff") } }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 {
		t.Fatalf("findings = %#v", findings)
	}
	names := map[string]bool{}
	for _, finding := range findings {
		names[finding.Name] = true
	}
	if !names["TestDiscard"] || !names["TestEmptyIf"] {
		t.Fatalf("findings = %#v", findings)
	}
	if names["TestIfFailure"] {
		t.Fatalf("TestIfFailure must not be reported: %#v", findings)
	}
}

func TestAnalyzeTestAssertionsIgnoresLocalRequire(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestLocalRequire(t *testing.T) {
	require := localRequire{}
	require.Foo()
}
type localRequire struct{}
func (localRequire) Foo() {}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestLocalRequire" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsReportsBareTestName(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func Test(*testing.T) { Prod() }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "Test" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsRejectsMultiParameterTestSignatures(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestTwoNames(t, u *testing.T) { Prod() }
func TestExtraParameter(t *testing.T, x int) { Prod() }
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsDoesNotCountShadowedT(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestShadow(t *testing.T) {
	func() {
		t := mockT{}
		t.Errorf("bad")
	}()
}
type mockT struct{}
func (mockT) Errorf(string, ...any) {}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestShadow" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsDeepSelectorsDoNotPanic(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestDeep(t *testing.T) {
	a.b.c.d()
	f().x.Y()
}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestDeep" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsAllowsQuicktestAssertAndCheck(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"testing"
	qt "github.com/frankban/quicktest"
)
var tb qt.TB
func TestQuickCheck(t *testing.T) { qt.Check(tb, qt.IsTrue, true) }
`)},
		"p/b_test.go": &fstest.MapFile{Data: []byte(`package p
import (
	"testing"
	"github.com/frankban/quicktest"
)
var tb quicktest.TB
func TestQuickAssert(t *testing.T) { quicktest.Assert(tb, true) }
`)},
	}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestAnalyzeTestAssertionsDoesNotCountBlockShadowedT(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{"p/a_test.go": &fstest.MapFile{Data: []byte(`package p
import "testing"
func TestBlockShadow(t *testing.T) {
	if true {
		t := mockT{}
		t.Errorf("bad")
	}
}
type mockT struct{}
func (mockT) Errorf(string, ...any) {}
`)}}
	findings, err := AnalyzeTestAssertions(files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Name != "TestBlockShadow" {
		t.Fatalf("findings = %#v", findings)
	}
}
