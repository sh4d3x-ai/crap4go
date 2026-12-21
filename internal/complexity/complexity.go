// Package complexity enumerates Go source units and computes cyclomatic complexity.
package complexity

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Unit describes one analyzed function or package-level function variable.
type Unit struct {
	ID         string
	File       string
	Line       int
	EndLine    int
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
	var units []Unit
	err := fs.WalkDir(fsys, ".", func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk source tree: %w", walkErr)
		}
		if entry.IsDir() {
			if file != "." && excludedDirectory(file) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		if !sourceSelected(file, opts) {
			return nil
		}
		fileUnits, err := analyzeFile(fsys, file, modulePath)
		if err != nil {
			return err
		}
		units = append(units, fileUnits...)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(units, func(i, j int) bool {
		if units[i].File != units[j].File {
			return units[i].File < units[j].File
		}
		if units[i].Line != units[j].Line {
			return units[i].Line < units[j].Line
		}
		return units[i].ID < units[j].ID
	})
	return units, nil
}

func analyzeFile(fsys fs.FS, file, modulePath string) ([]Unit, error) {
	if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
		return nil, nil
	}
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	if isGenerated(data) {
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
				EndLine:    fset.Position(node.Body.Rbrace).Line,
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
				EndLine:    fset.Position(literal.Body.Rbrace).Line,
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
		if matchesPattern(file, excluded) {
			return false
		}
	}
	patterns := append(append([]string{}, opts.Sources...), opts.Patterns...)
	if len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		if matchesPattern(file, pattern) {
			return true
		}
	}
	return false
}

func matchesPattern(file, pattern string) bool {
	pattern = strings.TrimPrefix(strings.TrimSpace(pattern), "./")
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
	if matched, err := path.Match(pattern, file); err == nil && matched {
		return true
	}
	return file == pattern || strings.HasPrefix(file, pattern+"/")
}
