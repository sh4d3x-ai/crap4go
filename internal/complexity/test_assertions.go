package complexity

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TestFinding describes a test with no detected failure path.
type TestFinding struct {
	Name string
	File string
	Line int
}

// AnalyzeTestAssertions inspects Test functions in *_test.go files.
func AnalyzeTestAssertions(fsys fs.FS, opts Options) ([]TestFinding, error) {
	if fsys == nil {
		return nil, fmt.Errorf("analyze test assertions: nil filesystem")
	}
	if err := validatePatterns(opts); err != nil {
		return nil, err
	}
	findings, err := walkTestFindings(fsys, opts)
	if err != nil {
		return nil, err
	}
	sortTestFindings(findings)
	return findings, nil
}

func walkTestFindings(fsys fs.FS, opts Options) ([]TestFinding, error) {
	findings := make([]TestFinding, 0)
	err := fs.WalkDir(fsys, ".", func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk test sources: %w", walkErr)
		}
		if entry.IsDir() {
			return skipTestDirectory(fsys, file)
		}
		if !strings.HasSuffix(file, "_test.go") || !testSourceSelected(file, opts) {
			return nil
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		if isGenerated(data) {
			return nil
		}
		fileFindings, err := analyzeTestFile(file, data)
		if err != nil {
			return err
		}
		findings = append(findings, fileFindings...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return findings, nil
}

func sortTestFindings(findings []TestFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Name < findings[j].Name
	})
}

func skipTestDirectory(fsys fs.FS, file string) error {
	if file == "." {
		return nil
	}
	if excludedDirectory(file) {
		return fs.SkipDir
	}
	if _, err := fs.Stat(fsys, pathJoin(file, "go.mod")); err == nil {
		return fs.SkipDir
	}
	return nil
}

func pathJoin(dir, name string) string {
	if dir == "." {
		return name
	}
	return dir + "/" + name
}

func testSourceSelected(file string, opts Options) bool {
	for _, excluded := range opts.Exclude {
		if strings.TrimSpace(excluded) == "" {
			continue
		}
		if matchesPattern(file, normalizePattern(excluded)) {
			return false
		}
	}
	patterns := opts.Sources
	if len(opts.Patterns) > 0 {
		patterns = opts.Patterns
	}
	if len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		if matchesPattern(file, normalizePattern(pattern)) {
			return true
		}
	}
	return false
}

func analyzeTestFile(file string, data []byte) ([]TestFinding, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, data, parser.AllErrors)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	imports := collectImports(parsed)
	testingAliases := testingImportAliases(imports)
	findings := make([]TestFinding, 0)
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tNames, ok := testParameter(fn, testingAliases)
		if !ok {
			continue
		}
		if testHasFailurePath(fn.Body, tNames, testingAliases, imports) {
			continue
		}
		findings = append(findings, TestFinding{
			Name: fn.Name.Name,
			File: file,
			Line: fset.Position(fn.Pos()).Line,
		})
	}
	return findings, nil
}

func testingImportAliases(imports map[string]string) map[string]bool {
	aliases := make(map[string]bool)
	for local, path := range imports {
		if path == "testing" {
			aliases[local] = true
		}
	}
	if len(aliases) == 0 {
		aliases["testing"] = true
	}
	return aliases
}

func collectImports(parsed *ast.File) map[string]string {
	imports := make(map[string]string)
	for _, spec := range parsed.Imports {
		pathValue, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local := importLocalName(spec, pathValue)
		imports[local] = pathValue
	}
	return imports
}

func importLocalName(spec *ast.ImportSpec, pathValue string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	parts := strings.Split(pathValue, "/")
	return parts[len(parts)-1]
}

func testParameter(fn *ast.FuncDecl, testingAliases map[string]bool) (map[string]bool, bool) {
	if fn.Recv != nil || fn.Name.Name == "TestMain" ||
		!isGoTestName(fn.Name.Name) || fn.Type.Params == nil ||
		len(fn.Type.Params.List) != 1 || fn.Type.Results != nil && len(fn.Type.Results.List) != 0 {
		return nil, false
	}
	field := fn.Type.Params.List[0]
	if len(field.Names) > 1 {
		return nil, false
	}
	names := make(map[string]bool)
	selector, ok := testingParameterType(field.Type)
	if !ok || !testingAliases[selector] {
		return nil, false
	}
	for _, name := range field.Names {
		names[name.Name] = true
	}
	return names, true
}

func isGoTestName(name string) bool {
	if name == "Test" {
		return true
	}
	if len(name) < 5 || name[:4] != "Test" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name[4:])
	return !unicode.IsLower(r)
}

func testingParameterType(expr ast.Expr) (string, bool) {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return "", false
	}
	pkg, ok := star.X.(*ast.SelectorExpr)
	if !ok || pkg.Sel.Name != "T" {
		return "", false
	}
	name, ok := pkg.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	return name.Name, true
}

func testHasFailurePath(body *ast.BlockStmt, outerNames, testingAliases map[string]bool, imports map[string]string) bool {
	tNames := testingTNames(body, outerNames, testingAliases)
	consumedCmp := consumedCmpCalls(body, imports, tNames)
	shadowedCalls := shadowedTestingCalls(body, testingAliases)
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if shadowedCalls[call] {
			return true
		}
		if builtinPanic(call) || testingTFailure(call, tNames) ||
			assertionCall(call, imports, consumedCmp) || passesTestingT(call, tNames) {
			found = true
			return false
		}
		return true
	})
	return found
}

func testingTNames(body *ast.BlockStmt, outerNames, testingAliases map[string]bool) map[string]bool {
	names := make(map[string]bool)
	for name := range outerNames {
		names[name] = true
	}
	ast.Inspect(body, func(node ast.Node) bool {
		literal, ok := node.(*ast.FuncLit)
		if !ok {
			return true
		}
		for _, field := range literal.Type.Params.List {
			pkgName, ok := testingParameterType(field.Type)
			if !ok || !testingAliases[pkgName] {
				continue
			}
			for _, name := range field.Names {
				names[name.Name] = true
			}
		}
		return true
	})
	return names
}

func shadowedTestingCalls(body *ast.BlockStmt, testingAliases map[string]bool) map[*ast.CallExpr]bool {
	shadowed := make(map[*ast.CallExpr]bool)
	ast.Inspect(body, func(node ast.Node) bool {
		literal, ok := node.(*ast.FuncLit)
		if ok {
			names := shadowNames(literal, testingAliases)
			ast.Inspect(literal.Body, func(inner ast.Node) bool {
				call, ok := inner.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				receiver, ok := selector.X.(*ast.Ident)
				if ok && names[receiver.Name] {
					shadowed[call] = true
				}
				return true
			})
		}
		return true
	})
	ast.Inspect(body, func(node ast.Node) bool {
		block, ok := node.(*ast.BlockStmt)
		if !ok {
			return true
		}
		names := blockShadowNames(block)
		markShadowedCalls(block, names, shadowed)
		return true
	})
	return shadowed
}

func blockShadowNames(block *ast.BlockStmt) map[string]bool {
	names := make(map[string]bool)
	for _, stmt := range block.List {
		if value, ok := stmt.(*ast.AssignStmt); ok {
			collectBlockAssignmentNames(value, names)
		}
	}
	return names
}

func collectBlockAssignmentNames(stmt *ast.AssignStmt, names map[string]bool) {
	for _, expr := range stmt.Lhs {
		if ident, ok := expr.(*ast.Ident); ok {
			names[ident.Name] = true
		}
	}
}

func markShadowedCalls(block *ast.BlockStmt, names map[string]bool, shadowed map[*ast.CallExpr]bool) {
	ast.Inspect(block, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BlockStmt:
			if value != block {
				return false
			}
		case *ast.CallExpr:
			selector, ok := value.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := selector.X.(*ast.Ident)
			if ok && names[receiver.Name] {
				shadowed[value] = true
			}
		}
		return true
	})
}

func shadowNames(literal *ast.FuncLit, testingAliases map[string]bool) map[string]bool {
	names := make(map[string]bool)
	collectShadowParameters(literal, testingAliases, names)
	collectShadowAssignments(literal.Body, names)
	return names
}

func collectShadowParameters(literal *ast.FuncLit, testingAliases, names map[string]bool) {
	for _, field := range literal.Type.Params.List {
		pkgName, isTesting := testingParameterType(field.Type)
		if isTesting && testingAliases[pkgName] {
			continue
		}
		for _, name := range field.Names {
			names[name.Name] = true
		}
	}
}

func collectShadowAssignments(body *ast.BlockStmt, names map[string]bool) {
	ast.Inspect(body, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for _, expr := range value.Lhs {
				if ident, ok := expr.(*ast.Ident); ok {
					names[ident.Name] = true
				}
			}
		case *ast.ValueSpec:
			for _, name := range value.Names {
				names[name.Name] = true
			}
		}
		return true
	})
}

func builtinPanic(call *ast.CallExpr) bool {
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == "panic"
}

func testingTFailure(call *ast.CallExpr, tNames map[string]bool) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	if !ok || !tNames[receiver.Name] {
		return false
	}
	switch selector.Sel.Name {
	case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow":
		return true
	default:
		return false
	}
}

func assertionCall(call *ast.CallExpr, imports map[string]string, consumedCmp map[*ast.CallExpr]bool) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkgName, ok := selectorPackageName(selector)
	if !ok {
		return false
	}
	name := selector.Sel.Name
	pkgPath := imports[pkgName]
	if isPackage(pkgPath, "cmp") && name == "Diff" {
		return consumedCmp[call]
	}
	return assertionPackageCall(pkgPath, name)
}

func selectorPackageName(selector *ast.SelectorExpr) (string, bool) {
	switch value := selector.X.(type) {
	case *ast.Ident:
		return value.Name, true
	case *ast.SelectorExpr:
		ident, ok := value.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		return ident.Name, ok
	default:
		return "", false
	}
}

func assertionPackageCall(pkgPath, name string) bool {
	if pkgPath == "github.com/frankban/quicktest" {
		return name == "Assert" || name == "Check"
	}
	if isPackage(pkgPath, "assert") ||
		isPackage(pkgPath, "require") {
		return true
	}
	if isPackage(pkgPath, "gomega") {
		return name == "Expect" || name == "Eventually" || name == "Consistently"
	}
	return false
}

func isPackage(pkgPath, packageName string) bool {
	if pkgPath == "" {
		return false
	}
	parts := strings.Split(pkgPath, "/")
	return parts[len(parts)-1] == packageName
}

func passesTestingT(call *ast.CallExpr, tNames map[string]bool) bool {
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		if receiver, ok := selector.X.(*ast.Ident); ok {
			switch receiver.Name {
			case "assert", "require", "gomega":
				return false
			}
		}
	}
	for _, argument := range call.Args {
		if ident, ok := argument.(*ast.Ident); ok && tNames[ident.Name] {
			return true
		}
		if unary, ok := argument.(*ast.UnaryExpr); ok && unary.Op == token.AND {
			if ident, ok := unary.X.(*ast.Ident); ok && tNames[ident.Name] {
				return true
			}
		}
	}
	return false
}

func consumedCmpCalls(body *ast.BlockStmt, imports map[string]string, tNames map[string]bool) map[*ast.CallExpr]bool {
	consumed := make(map[*ast.CallExpr]bool)
	cmpVariables := make(map[string][]*ast.CallExpr)
	ast.Inspect(body, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.AssignStmt:
			collectCmpAssignments(value, cmpVariables, imports)
		case *ast.ValueSpec:
			for i, name := range value.Names {
				if i >= len(value.Values) {
					continue
				}
				call, ok := value.Values[i].(*ast.CallExpr)
				if ok && isCmpDiffCall(call, imports) {
					cmpVariables[name.Name] = append(cmpVariables[name.Name], call)
				}
			}
		case *ast.CallExpr:
			markCmpFailureArguments(value, cmpVariables, consumed, imports, tNames)
		}
		return true
	})
	return consumed
}

func collectCmpAssignments(stmt *ast.AssignStmt, variables map[string][]*ast.CallExpr, imports map[string]string) {
	for i, lhs := range stmt.Lhs {
		name, ok := lhs.(*ast.Ident)
		if !ok || i >= len(stmt.Rhs) {
			continue
		}
		call, ok := stmt.Rhs[i].(*ast.CallExpr)
		if ok && isCmpDiffCall(call, imports) {
			variables[name.Name] = append(variables[name.Name], call)
		}
	}
}

func markCmpFailureArguments(call *ast.CallExpr, variables map[string][]*ast.CallExpr, consumed map[*ast.CallExpr]bool, imports map[string]string, tNames map[string]bool) {
	if !testingTFailure(call, tNames) && !passesTestingT(call, tNames) {
		return
	}
	for _, arg := range call.Args {
		ast.Inspect(arg, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.CallExpr:
				if isCmpDiffCall(value, imports) {
					consumed[value] = true
				}
			case *ast.Ident:
				for _, cmpCall := range variables[value.Name] {
					consumed[cmpCall] = true
				}
			}
			return true
		})
	}
}

func isCmpDiffCall(call *ast.CallExpr, imports map[string]string) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Diff" {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	return isPackage(imports[pkg.Name], "cmp")
}
