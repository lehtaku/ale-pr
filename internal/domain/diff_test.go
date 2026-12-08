package domain

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

const gitDiff = `diff --git a/src/app.go b/src/app.go
index 1111111..2222222 100644
--- a/src/app.go
+++ b/src/app.go
@@ -10,7 +10,8 @@ func main() {
 context
-removed
+++ an added line that looks like a header
+added
@@ -40 +41,0 @@
-only removed
diff --git a/old.txt b/old.txt
deleted file mode 100644
--- a/old.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-a
-b
diff --git a/new file.md b/new file.md
new file mode 100644
--- /dev/null
+++ b/new file.md` + "\t" + `
@@ -0,0 +1,3 @@
+a
+b
+c
diff --git a/from.go b/to.go
similarity index 100%
rename from from.go
rename to to.go
diff --git "a/caf\303\251.txt" "b/caf\303\251.txt"
--- "a/caf\303\251.txt"
+++ "b/caf\303\251.txt"
@@ -5 +5 @@
-x
+y
diff --git a/image.png b/image.png
Binary files a/image.png and b/image.png differ
`

func TestParseGitDiff(t *testing.T) {
	var got []string
	for _, f := range ParseGitDiff(gitDiff) {
		got = append(got, fmt.Sprintf("%s old%v new%v", f.Path, f.Old, f.New))
	}
	want := []string{
		"src/app.go old[[10 16] [40 40]] new[[10 17]]",
		"old.txt old[[1 2]] new[]",
		"new file.md old[] new[[1 3]]",
		"to.go old[] new[]",
		"café.txt old[[5 5]] new[[5 5]]",
		"image.png old[] new[]",
	}
	if !slices.Equal(got, want) {
		t.Errorf("files\n%v\nwant\n%v", got, want)
	}
}

func TestNewDiffFile(t *testing.T) {
	f := NewDiffFile("a.go", "@@ -1,3 +1,4 @@ package a\n a\n+b\n c\n d\n@@ -20,2 +21,2 @@\n-x\n+y\n e\n")
	if fmt.Sprint(f.Old, f.New) != "[[1 3] [20 21]] [[1 4] [21 22]]" {
		t.Errorf("old %v, new %v", f.Old, f.New)
	}
	if f := NewDiffFile("bin", ""); f.Old != nil || f.New != nil {
		t.Errorf("no patch: %+v", f)
	}
}

func TestCheckDiffLines(t *testing.T) {
	files := []DiffFile{{Path: "a.go", Old: []LineRange{{5, 9}}, New: []LineRange{{10, 20}, {40, 45}}}}
	line := func(n int) *int { return &n }
	tests := []struct {
		name string
		loc  Location
		want Code // "" means no error
	}{
		{"line in hunk", Location{Path: "a.go", Side: SideNew, Line: line(10)}, ""},
		{"range in hunk", Location{Path: "a.go", Side: SideNew, Line: line(20), StartLine: line(12)}, ""},
		{"old side", Location{Path: "a.go", Side: SideOld, Line: line(9), StartLine: line(5)}, ""},
		{"between hunks", Location{Path: "a.go", Side: SideNew, Line: line(30)}, CodeLineNotInDiff},
		{"range over two hunks", Location{Path: "a.go", Side: SideNew, Line: line(41), StartLine: line(19)}, CodeLineNotInDiff},
		{"new-side line on old side", Location{Path: "a.go", Side: SideOld, Line: line(10)}, CodeLineNotInDiff},
		{"file not in diff", Location{Path: "b.go", Side: SideNew, Line: line(1)}, CodeFileNotInDiff},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckDiffLines(files, tt.loc)
			if tt.want == "" {
				if err != nil {
					t.Errorf("error %v", err)
				}
				return
			}
			if !HasCode(err, tt.want) {
				t.Errorf("error %v, want code %s", err, tt.want)
			}
		})
	}
}

func TestCheckDiffLinesDetails(t *testing.T) {
	files := []DiffFile{{Path: "a.go", New: []LineRange{{10, 20}, {40, 45}}}}
	line, start := 120, 118
	err := CheckDiffLines(files, Location{Path: "a.go", Side: SideNew, Line: &line, StartLine: &start})
	var domainErr *Error
	if !errors.As(err, &domainErr) {
		t.Fatalf("error %v", err)
	}
	if domainErr.Message != "a.go:118-120 (new side) is not part of the diff" {
		t.Errorf("message %q", domainErr.Message)
	}
	d := domainErr.Details
	if d["path"] != "a.go" || d["side"] != SideNew || d["line"] != 120 || *d["start_line"].(*int) != 118 ||
		fmt.Sprint(d["commentable_ranges"]) != "[[10 20] [40 45]]" {
		t.Errorf("details %v", d)
	}
}
