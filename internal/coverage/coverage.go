// Package coverage parses Go coverage profiles and attributes blocks to source units.
package coverage

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Block describes one statement block in a Go coverage profile.
type Block struct {
	File                string
	StartLine, StartCol int
	EndLine, EndCol     int
	NumStmts, Count     int
}

// LineRange describes an inclusive line range.
type LineRange struct {
	Start int
	End   int
}

// ChangedLineCoverage summarizes statement coverage for changed source lines.
func ChangedLineCoverage(blocks []Block, changed map[string][]LineRange) (covered, total int, percent float64) {
	for _, block := range blocks {
		ranges, ok := changed[block.File]
		if !ok {
			continue
		}
		overlaps := false
		for _, lineRange := range ranges {
			if block.StartLine <= lineRange.End && block.EndLine >= lineRange.Start {
				overlaps = true
				break
			}
		}
		if !overlaps {
			continue
		}
		total += block.NumStmts
		if block.Count > 0 {
			covered += block.NumStmts
		}
	}
	if total == 0 {
		return 0, 0, 100
	}
	return covered, total, float64(covered) * 100 / float64(total)
}

// UnitRange describes an analyzed source unit for coverage attribution.
type UnitRange struct {
	ID        string
	File      string
	Line      int
	EndLine   int
	StartLine int
	StartCol  int
	EndCol    int
}

// StatementStats summarizes attributed statements for a unit.
type StatementStats struct {
	Covered int
	Total   int
	Cov     float64
}

// TotalStatementCoverage summarizes statement coverage across ParseProfile's
// merged, module-relative blocks. It therefore omits non-module files and
// merges duplicate blocks, unlike cmd/checkcoverage which sums raw profile lines.
func TotalStatementCoverage(blocks []Block) (covered, total int, percent float64) {
	for _, block := range blocks {
		total += block.NumStmts
		if block.Count > 0 {
			covered += block.NumStmts
		}
	}
	if total == 0 {
		return covered, total, 0
	}
	return covered, total, float64(covered) * 100 / float64(total)
}

type blockKey struct {
	file      string
	startLine int
	startCol  int
	endLine   int
	endCol    int
	numStmts  int
}

// ParseProfile reads a Go coverage profile and returns module-relative blocks.
func ParseProfile(r io.Reader, modulePath string) ([]Block, error) {
	if r == nil {
		return nil, fmt.Errorf("parse coverage profile: nil reader")
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("read coverage profile: %w", err)
		}
		return nil, fmt.Errorf("parse coverage profile line 1: missing mode header")
	}
	if _, err := parseMode(scanner.Text()); err != nil {
		return nil, fmt.Errorf("parse coverage profile line 1: %w", err)
	}
	modulePath = strings.TrimSuffix(strings.TrimSpace(modulePath), "/")
	merged, err := readProfileBlocks(scanner, modulePath)
	if err != nil {
		return nil, err
	}
	return sortedBlocks(merged), nil
}

func readProfileBlocks(scanner *bufio.Scanner, modulePath string) (map[blockKey]Block, error) {
	merged := make(map[blockKey]Block)
	lineNumber := 1
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			return nil, fmt.Errorf("parse coverage profile line %d: empty block line", lineNumber)
		}
		block, err := parseBlock(line)
		if err != nil {
			return nil, fmt.Errorf("parse coverage profile line %d: %w", lineNumber, err)
		}
		relative, ok := moduleRelative(block.File, modulePath)
		if !ok {
			continue
		}
		block.File = relative
		mergeBlock(merged, block)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read coverage profile line %d: %w", lineNumber+1, err)
	}
	return merged, nil
}

func sortedBlocks(merged map[blockKey]Block) []Block {
	blocks := make([]Block, 0, len(merged))
	for _, block := range merged {
		blocks = append(blocks, block)
	}
	sort.Slice(blocks, func(i, j int) bool {
		if blocks[i].File != blocks[j].File {
			return blocks[i].File < blocks[j].File
		}
		if blocks[i].StartLine != blocks[j].StartLine {
			return blocks[i].StartLine < blocks[j].StartLine
		}
		if blocks[i].StartCol != blocks[j].StartCol {
			return blocks[i].StartCol < blocks[j].StartCol
		}
		if blocks[i].EndLine != blocks[j].EndLine {
			return blocks[i].EndLine < blocks[j].EndLine
		}
		if blocks[i].EndCol != blocks[j].EndCol {
			return blocks[i].EndCol < blocks[j].EndCol
		}
		if blocks[i].NumStmts != blocks[j].NumStmts {
			return blocks[i].NumStmts < blocks[j].NumStmts
		}
		return blocks[i].Count < blocks[j].Count
	})
	return blocks
}

func parseMode(line string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) != 2 || fields[0] != "mode:" {
		return "", fmt.Errorf("invalid mode header")
	}
	switch fields[1] {
	case "set", "count", "atomic":
		return fields[1], nil
	default:
		return "", fmt.Errorf("unsupported coverage mode %q", fields[1])
	}
}

func parseBlock(line string) (Block, error) {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return Block{}, fmt.Errorf("malformed block line")
	}
	location := fields[0]
	locationColon := strings.LastIndex(location, ":")
	if locationColon <= 0 {
		return Block{}, fmt.Errorf("malformed block location")
	}
	file := location[:locationColon]
	positionRange := location[locationColon+1:]
	comma := strings.Index(positionRange, ",")
	if comma <= 0 {
		return Block{}, fmt.Errorf("malformed block range")
	}
	startLine, startCol, err := parsePosition(positionRange[:comma])
	if err != nil {
		return Block{}, err
	}
	endLine, endCol, err := parsePosition(positionRange[comma+1:])
	if err != nil {
		return Block{}, err
	}
	if endLine < startLine || (endLine == startLine && endCol < startCol) {
		return Block{}, fmt.Errorf(
			"inverted block range: end %d.%d precedes start %d.%d",
			endLine, endCol, startLine, startCol,
		)
	}
	numStmts, err := strconv.Atoi(fields[1])
	if err != nil || numStmts < 0 {
		return Block{}, fmt.Errorf("invalid numStmts %q", fields[1])
	}
	count, err := strconv.Atoi(fields[2])
	if err != nil || count < 0 {
		return Block{}, fmt.Errorf("invalid count")
	}
	return Block{
		File: file, StartLine: startLine, StartCol: startCol,
		EndLine: endLine, EndCol: endCol, NumStmts: numStmts, Count: count,
	}, nil
}

func parsePosition(position string) (int, int, error) {
	dot := strings.LastIndex(position, ".")
	if dot <= 0 {
		return 0, 0, fmt.Errorf("malformed position %q", position)
	}
	line, err := strconv.Atoi(position[:dot])
	if err != nil || line < 1 {
		return 0, 0, fmt.Errorf("invalid line in position %q", position)
	}
	col, err := strconv.Atoi(position[dot+1:])
	if err != nil || col < 1 {
		return 0, 0, fmt.Errorf("invalid column in position %q", position)
	}
	return line, col, nil
}

func moduleRelative(file, modulePath string) (string, bool) {
	file = strings.TrimPrefix(file, "./")
	if modulePath == "" {
		return "", false
	}
	prefix := modulePath + "/"
	if !strings.HasPrefix(file, prefix) {
		return "", false
	}
	relative := strings.TrimPrefix(file, prefix)
	if relative == "" || strings.HasPrefix(relative, "/") {
		return "", false
	}
	return relative, true
}

func mergeBlock(merged map[blockKey]Block, block Block) {
	key := blockKey{
		file: block.File, startLine: block.StartLine, startCol: block.StartCol,
		endLine: block.EndLine, endCol: block.EndCol, numStmts: block.NumStmts,
	}
	existing, ok := merged[key]
	if !ok {
		merged[key] = block
		return
	}
	if existing.Count == 0 && block.Count > 0 {
		existing.Count = block.Count
	}
	merged[key] = existing
}

// Attribute assigns attributed blocks to the innermost unit source range.
func Attribute(units []UnitRange, blocks []Block) map[string]StatementStats {
	stats := make(map[string]StatementStats)
	for _, block := range blocks {
		unit := innermostUnit(units, block)
		if unit == nil {
			continue
		}
		key := unitKey(unit)
		value := stats[key]
		value.Total += block.NumStmts
		if block.Count > 0 {
			value.Covered += block.NumStmts
		}
		stats[key] = value
	}
	for id, value := range stats {
		if value.Total == 0 {
			value.Cov = 1
		} else {
			value.Cov = float64(value.Covered) / float64(value.Total)
		}
		stats[id] = value
	}
	return stats
}

func innermostUnit(units []UnitRange, block Block) *UnitRange {
	var best *UnitRange
	bestLineSpan := 0
	bestColumnSpan := 0
	for i := range units {
		unit := &units[i]
		if unit.File != block.File {
			continue
		}
		start, end := unitRange(unit)
		if block.StartLine < start || block.EndLine > end {
			continue
		}
		if unit.StartCol > 0 && unit.EndCol > 0 && !blockWithinUnit(block, unit) {
			continue
		}
		lineSpan := end - start
		columnSpan := 0
		if lineSpan == 0 && unit.StartCol > 0 && unit.EndCol > 0 {
			columnSpan = unit.EndCol - unit.StartCol
		}
		if best == nil ||
			lineSpan < bestLineSpan ||
			(lineSpan == bestLineSpan && columnSpan < bestColumnSpan) {
			best = unit
			bestLineSpan = lineSpan
			bestColumnSpan = columnSpan
		}
	}
	return best
}

func blockWithinUnit(block Block, unit *UnitRange) bool {
	start, _ := unitRange(unit)
	if block.StartLine == start && block.StartCol < unit.StartCol {
		return false
	}
	if block.EndLine == unit.EndLine && block.EndCol > unit.EndCol {
		return false
	}
	return true
}

func unitKey(unit *UnitRange) string {
	if unit.StartCol > 0 {
		return fmt.Sprintf("%s:%d:%d", unit.File, unit.Line, unit.StartCol)
	}
	return fmt.Sprintf("%s:%d", unit.File, unit.Line)
}

func unitRange(unit *UnitRange) (int, int) {
	start := unit.Line
	if unit.StartLine != 0 {
		start = unit.StartLine
	}
	return start, unit.EndLine
}
