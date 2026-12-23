// Package complexity enumerates Go source units and computes cyclomatic complexity.
package complexity

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// ErrNoMatchingFiles indicates that source selection matched no analyzable Go files.
var ErrNoMatchingFiles = errors.New("no analyzable Go files matched source patterns")

// ErrInvalidPattern indicates that a source or exclude glob is malformed.
var ErrInvalidPattern = errors.New("malformed pattern")

// Unit describes one analyzed function or package-level function variable.
type Unit struct {
	ID         string
	File       string
	Line       int
	Col        int
	EndLine    int
	EndCol     int
	Complexity int
}

// Options controls source selection and exclusions.
type Options struct {
	Sources  []string
	Patterns []string
	Exclude  []string
}

// Analyze parses Go source in fsys and returns the analyzed units.
func Analyze(fsys fs.FS, modulePath string, opts Options) ([]Unit, error) {
	if err := validatePatterns(opts); err != nil {
		return nil, err
	}
	units, matchedFiles, err := walkAnalyzableFiles(fsys, modulePath, opts)
	if err != nil {
		return nil, err
	}
	if matchedFiles == 0 {
		return nil, ErrNoMatchingFiles
	}

	sort.Slice(units, func(i, j int) bool {
		if units[i].File != units[j].File {
			return units[i].File < units[j].File
		}
		if units[i].Line != units[j].Line {
			return units[i].Line < units[j].Line
		}
		if units[i].Col != units[j].Col {
			return units[i].Col < units[j].Col
		}
		return units[i].ID < units[j].ID
	})
	return units, nil
}

func validatePatterns(opts Options) error {
	patterns := append(append([]string{}, opts.Sources...), opts.Patterns...)
	patterns = append(patterns, opts.Exclude...)
	for _, pattern := range patterns {
		normalized := normalizePattern(pattern)
		for _, segment := range strings.Split(normalized, "/") {
			if segment == "" || segment == "**" {
				continue
			}
			if _, err := path.Match(segment, ""); err != nil {
				return fmt.Errorf("%w %q: %w", ErrInvalidPattern, pattern, err)
			}
		}
	}
	return nil
}

func normalizePattern(pattern string) string {
	pattern = strings.TrimSpace(strings.ReplaceAll(pattern, `\`, "/"))
	pattern = strings.TrimPrefix(pattern, "./")
	pattern = strings.TrimRight(pattern, "/")
	if pattern == "" || pattern == "." {
		return "..."
	}
	return pattern
}

func walkAnalyzableFiles(fsys fs.FS, modulePath string, opts Options) ([]Unit, int, error) {
	var units []Unit
	matchedFiles := 0
	err := fs.WalkDir(fsys, ".", func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk source tree: %w", walkErr)
		}
		if entry.IsDir() {
			return skipSourceDirectory(fsys, file)
		}
		if !isAnalyzableSourceFile(file) || !sourceSelected(file, opts) {
			return nil
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		if isGenerated(data) {
			return nil
		}
		matchedFiles++
		fileUnits, err := analyzeFileData(file, data, modulePath)
		if err != nil {
			return err
		}
		units = append(units, fileUnits...)
		return nil
	})
	return units, matchedFiles, err
}

func skipSourceDirectory(fsys fs.FS, file string) error {
	if file == "." {
		return nil
	}
	if excludedDirectory(file) {
		return fs.SkipDir
	}
	if _, err := fs.Stat(fsys, path.Join(file, "go.mod")); err == nil {
		return fs.SkipDir
	}
	return nil
}

func isAnalyzableSourceFile(file string) bool {
	return strings.HasSuffix(file, ".go") && !strings.HasSuffix(file, "_test.go")
}

func analyzeFileData(file string, data []byte, modulePath string) ([]Unit, error) {
	if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
		return nil, nil
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, data, parser.AllErrors)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}

	var units []Unit
	moduleDir := path.Dir(file)
	if moduleDir == "." {
		moduleDir = ""
	}
	importPath := modulePath
	if moduleDir != "" {
		importPath = strings.TrimSuffix(modulePath, "/") + "/" + moduleDir
	}

	for _, decl := range parsed.Decls {
		switch node := decl.(type) {
		case *ast.FuncDecl:
			if node.Body == nil {
				continue
			}
			id := importPath + "." + node.Name.Name
			if node.Recv != nil && len(node.Recv.List) > 0 {
				id = importPath + "." + receiverIdentity(node.Recv.List[0].Type) + "." + node.Name.Name
			}
			units = append(units, Unit{
				ID:         id,
				File:       file,
				Line:       fset.Position(node.Pos()).Line,
				Col:        fset.Position(node.Pos()).Column,
				EndLine:    fset.Position(node.Body.End()).Line,
				EndCol:     fset.Position(node.Body.End()).Column,
				Complexity: 1 + countDecisions(node.Body),
			})
		case *ast.GenDecl:
			if node.Tok != token.VAR {
				continue
			}
			units = append(units, packageVarUnits(node, fset, file)...)
		}
	}
	return units, nil
}

func packageVarUnits(decl *ast.GenDecl, fset *token.FileSet, file string) []Unit {
	var units []Unit
	for _, spec := range decl.Specs {
		valueSpec, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range valueSpec.Names {
			if i >= len(valueSpec.Values) {
				continue
			}
			literal, ok := valueSpec.Values[i].(*ast.FuncLit)
			if !ok {
				continue
			}
			units = append(units, Unit{
				ID:         name.Name,
				File:       file,
				Line:       fset.Position(literal.Pos()).Line,
				Col:        fset.Position(literal.Pos()).Column,
				EndLine:    fset.Position(literal.Body.End()).Line,
				EndCol:     fset.Position(literal.Body.End()).Column,
				Complexity: 1 + countDecisions(literal.Body),
			})
		}
	}
	return units
}

func countDecisions(body ast.Node) int {
	count := 0
	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.IfStmt:
			count++
		case *ast.ForStmt:
			count++
		case *ast.RangeStmt:
			count++
		case *ast.CaseClause:
			if len(node.List) > 0 {
				count++
			}
		case *ast.CommClause:
			if node.Comm != nil {
				count++
			}
		case *ast.BinaryExpr:
			if node.Op == token.LAND || node.Op == token.LOR {
				count++
			}
		}
		return true
	})
	return count
}

func receiverIdentity(expr ast.Expr) string {
	switch receiver := expr.(type) {
	case *ast.StarExpr:
		return "(*" + receiverBase(receiver.X) + ")"
	case *ast.IndexExpr:
		return "(" + receiverBase(receiver.X) + ")"
	case *ast.IndexListExpr:
		return "(" + receiverBase(receiver.X) + ")"
	default:
		return "(" + receiverBase(receiver) + ")"
	}
}

func receiverBase(expr ast.Expr) string {
	switch value := expr.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.ParenExpr:
		return receiverBase(value.X)
	case *ast.StarExpr:
		return receiverBase(value.X)
	case *ast.IndexExpr:
		return receiverBase(value.X)
	case *ast.IndexListExpr:
		return receiverBase(value.X)
	case *ast.SelectorExpr:
		return receiverBase(value.Sel)
	default:
		return "?"
	}
}

func isGenerated(data []byte) bool {
	inHeader := true
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "package ") {
			return false
		}
		if inHeader && strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
			return true
		}
	}
	return false
}

func excludedDirectory(file string) bool {
	for _, segment := range strings.Split(strings.Trim(file, "/"), "/") {
		if segment == "vendor" || segment == "testdata" {
			return true
		}
		if strings.HasPrefix(segment, ".") || strings.HasPrefix(segment, "_") {
			return true
		}
	}
	return false
}

func sourceSelected(file string, opts Options) bool {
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

// MatchPattern reports whether file matches the configured ** glob pattern.
func MatchPattern(file, pattern string) bool {
	return matchesPattern(file, pattern)
}

func matchesPattern(file, pattern string) bool {
	file = strings.TrimPrefix(strings.TrimSpace(file), "./")
	pattern = normalizePattern(pattern)
	if pattern == "" {
		return false
	}
	if pattern == "." {
		return path.Dir(file) == "."
	}
	if pattern == "..." {
		return true
	}
	if strings.HasSuffix(pattern, "/...") {
		prefix := strings.TrimSuffix(pattern, "/...")
		return file == prefix || strings.HasPrefix(file, prefix+"/")
	}
	if strings.HasPrefix(pattern, "!...") {
		return false
	}
	if matchesDoublestar(file, pattern) {
		return true
	}
	return file == pattern || strings.HasPrefix(file, pattern+"/")
}

func matchesDoublestar(file, pattern string) bool {
	fileSegments := strings.Split(strings.Trim(file, "/"), "/")
	patternSegments := strings.Split(strings.Trim(pattern, "/"), "/")
	memo := make([][]int8, len(patternSegments)+1)
	for i := range memo {
		memo[i] = make([]int8, len(fileSegments)+1)
	}
	return matchSegments(fileSegments, patternSegments, 0, 0, memo)
}

func matchSegments(files, patterns []string, fileIndex, patternIndex int, memo [][]int8) bool {
	if patternIndex == len(patterns) {
		return fileIndex == len(files)
	}
	if memo[patternIndex][fileIndex] != 0 {
		return memo[patternIndex][fileIndex] == 1
	}
	matched := false
	if patterns[patternIndex] == "**" {
		matched = matchSegments(files, patterns, fileIndex, patternIndex+1, memo)
		if !matched && fileIndex < len(files) {
			matched = matchSegments(files, patterns, fileIndex+1, patternIndex, memo)
		}
	} else if fileIndex < len(files) {
		segmentMatched, err := path.Match(patterns[patternIndex], files[fileIndex])
		matched = err == nil && segmentMatched &&
			matchSegments(files, patterns, fileIndex+1, patternIndex+1, memo)
	}
	if matched {
		memo[patternIndex][fileIndex] = 1
	} else {
		memo[patternIndex][fileIndex] = -1
	}
	return matched
}
