package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// LineRange is an inclusive range of line numbers, encoded as [first, last].
type LineRange [2]int

// DiffFile is a file of a pull request diff with the line ranges its hunks cover on each side: their removed or
// added lines and the context lines around them.
type DiffFile struct {
	Path string
	Old  []LineRange
	New  []LineRange
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// NewDiffFile returns the file at path with the hunks of its unified diff patch.
func NewDiffFile(path, patch string) DiffFile {
	file := DiffFile{Path: path}
	for line := range strings.Lines(patch) {
		file.addHunk(line)
	}
	return file
}

// ParseGitDiff splits a git diff into its files. A file's path is its new path; a deleted file keeps its old one.
func ParseGitDiff(diff string) []DiffFile {
	var files []DiffFile
	inHeader := false
	for line := range strings.Lines(diff) {
		line = strings.TrimRight(line, "\r\n")
		if names, ok := strings.CutPrefix(line, "diff --git "); ok {
			files = append(files, DiffFile{Path: headerPath(names)})
			inHeader = true
			continue
		}
		if len(files) == 0 {
			continue
		}
		file := &files[len(files)-1]
		if file.addHunk(line) {
			inHeader = false
			continue
		}
		// Hunk lines can look like headers ("+++ x" adds the line "++ x"), so only header lines name the file.
		if !inHeader {
			continue
		}
		if path, ok := strings.CutPrefix(line, "rename to "); ok {
			file.Path = unquotePath(path)
		} else if path, ok := strings.CutPrefix(line, "+++ "); ok && path != "/dev/null" {
			file.Path = strings.TrimPrefix(unquotePath(path), "b/")
		}
	}
	return files
}

// addHunk adds the ranges of a hunk header line ("@@ -a,b +c,d @@") and reports whether line was one.
func (f *DiffFile) addHunk(line string) bool {
	m := hunkHeader.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	if r, ok := lineSpan(m[1], m[2]); ok {
		f.Old = append(f.Old, r)
	}
	if r, ok := lineSpan(m[3], m[4]); ok {
		f.New = append(f.New, r)
	}
	return true
}

// lineSpan is the range of count lines from start; an omitted count is 1, and a count of 0 gives no range.
func lineSpan(start, count string) (LineRange, bool) {
	first, _ := strconv.Atoi(start)
	n := 1
	if count != "" {
		n, _ = strconv.Atoi(count)
	}
	return LineRange{first, first + n - 1}, n > 0
}

// headerPath reads the path from "a/<path> b/<path>", the form a file that keeps its name has; other forms give "".
func headerPath(names string) string {
	if len(names)%2 == 0 {
		return ""
	}
	path := strings.TrimPrefix(names[:len(names)/2], "a/")
	if names != "a/"+path+" b/"+path {
		return ""
	}
	return path
}

// unquotePath removes the tab git adds after names with spaces, and the C-style quotes of unusual names.
func unquotePath(path string) string {
	path = strings.TrimSuffix(path, "\t")
	if unquoted, err := strconv.Unquote(path); err == nil {
		return unquoted
	}
	return path
}

// CheckDiffLines checks that an inline comment at loc can be placed: the file is in the diff and the lines from
// loc.StartLine (or loc.Line) to loc.Line lie inside one hunk on loc.Side.
func CheckDiffLines(files []DiffFile, loc Location) error {
	i := slices.IndexFunc(files, func(f DiffFile) bool { return f.Path == loc.Path })
	if i < 0 {
		return &Error{Code: CodeFileNotInDiff, Message: fmt.Sprintf("%s is not part of the diff", loc.Path),
			Details: map[string]any{"path": loc.Path}}
	}
	ranges := files[i].New
	if loc.Side == SideOld {
		ranges = files[i].Old
	}
	first, last := *loc.Line, *loc.Line
	lines := strconv.Itoa(last)
	if loc.StartLine != nil {
		first = *loc.StartLine
		lines = fmt.Sprintf("%d-%d", first, last)
	}
	for _, r := range ranges {
		if r[0] <= first && last <= r[1] {
			return nil
		}
	}
	return &Error{
		Code:    CodeLineNotInDiff,
		Message: fmt.Sprintf("%s:%s (%s side) is not part of the diff", loc.Path, lines, loc.Side),
		Details: map[string]any{"path": loc.Path, "side": loc.Side, "line": last, "start_line": loc.StartLine,
			"commentable_ranges": append([]LineRange{}, ranges...)},
	}
}
