package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// prConfig serves the user {me}, approving as {me}, Bitbucket pull request 42 of ws/repo with one inline thread, a listing of two open pull requests
// of which the first is a draft, and workspace ws with repositories repo and broken, whose listing fails. It writes
// a config with a Bitbucket profile for ws/*.
func prConfig(t *testing.T) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prPath = "/2.0/repositories/ws/repo/pullrequests/42"
		switch {
		case r.Header.Get("Authorization") != "Bearer good-bitbucket":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == prPath:
			_, _ = w.Write([]byte(`{
  "id": 42, "title": "Add parser", "summary": {"raw": "Adds the parser.\n\nSee PROJ-1."}, "state": "OPEN", "draft": false,
  "author": {"uuid": "{a}", "nickname": "author", "display_name": "Author Person"},
  "source": {"branch": {"name": "feature/parser"}, "commit": {"hash": "abc123def456"}},
  "destination": {"branch": {"name": "main"}, "repository": {"full_name": "ws/repo"}},
  "created_on": "2026-10-30T08:00:00+00:00", "updated_on": "2026-10-31T09:15:00+00:00",
  "links": {"html": {"href": "https://bitbucket.org/ws/repo/pull-requests/42"}},
  "reviewers": [{"uuid": "{ann}", "nickname": "ann", "display_name": "Ann"}, {"uuid": "{bob}", "nickname": "bob", "display_name": "Bob"}],
  "participants": [{"user": {"uuid": "{ann}", "nickname": "ann", "display_name": "Ann"}, "role": "REVIEWER", "approved": true, "state": "approved"}]
}`))
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
		case r.Method == http.MethodPost && r.URL.Path == prPath+"/approve":
			_, _ = w.Write([]byte(`{"user": {"uuid": "{me}"}, "role": "PARTICIPANT", "approved": true, "state": "approved"}`))
		case r.URL.Path == "/2.0/repositories/ws":
			_, _ = w.Write([]byte(`{"values": [{"slug": "broken"}, {"slug": "repo"}]}`))
		case r.URL.Path == "/2.0/repositories/ws/repo/pullrequests" && r.URL.Query().Get("q") == `state = "OPEN"`:
			_, _ = w.Write([]byte(`{"values": [
  {"id": 43, "title": "Draft idea", "state": "OPEN", "draft": true, "author": {"uuid": "{b}", "display_name": "Bob"},
   "destination": {"branch": {"name": "main"}, "repository": {"full_name": "ws/repo"}}, "updated_on": "2026-11-01T10:00:00+00:00"},
  {"id": 42, "title": "Add parser", "state": "OPEN", "author": {"uuid": "{a}", "display_name": "Author Person"},
   "destination": {"branch": {"name": "main"}, "repository": {"full_name": "ws/repo"}}, "updated_on": "2026-10-31T09:15:00+00:00"}
]}`))
		case r.URL.Path == "/2.0/repositories/ws/repo/pullrequests":
			_, _ = w.Write([]byte(`{"values": []}`))
		case r.URL.Path == prPath+"/comments":
			_, _ = w.Write([]byte(`{"values": [
  {"id": 1, "inline": {"path": "src/a.go", "to": 12, "start_to": 10}, "content": {"raw": "Rename this.\nIt's unclear."},
   "user": {"uuid": "{ann}", "display_name": "Ann"}, "created_on": "2026-10-31T10:00:00+00:00", "updated_on": "2026-10-31T10:00:00+00:00"},
  {"id": 2, "parent": {"id": 1}, "content": {"raw": "Done."}, "user": {"uuid": "{a}", "display_name": "Author Person"},
   "created_on": "2026-10-31T10:02:00+00:00", "updated_on": "2026-10-31T10:02:00+00:00"}
]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"type": "error", "error": {"message": "Resource not found"}}`))
		}
	}))
	t.Cleanup(server.Close)
	useConfig(t, `
[profiles.work]
provider = "bitbucket-cloud"
base_url = "`+server.URL+`/2.0"
match    = ["bitbucket.org/ws/*"]
token    = "env:ALE_PR_TEST_BITBUCKET"
`)
	t.Setenv("ALE_PR_TEST_BITBUCKET", "good-bitbucket")
}

func TestPRShowText(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "show", "42", "--repo", "bitbucket.org/ws/repo")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	want := `Add parser
https://bitbucket.org/ws/repo/pull-requests/42

State:      open
Author:     Author Person
Branches:   feature/parser -> main
Reviewers:  Ann (approved), Bob

Adds the parser.

See PROJ-1.

src/a.go:10-12 (new side), unresolved
  Ann, 2026-10-31T10:00:00Z:
    Rename this.
    It's unclear.
  Author Person, 2026-10-31T10:02:00Z:
    Done.
`
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
}

func TestPRShowJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "show", "42", "--repo", "bitbucket.org/ws/repo", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	keys := make([]string, 0, len(got))
	for key := range got {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if strings.Join(keys, " ") != "author created_at description draft head_commit id repo reviewers source_branch state target_branch threads title updated_at url" {
		t.Errorf("keys %v", keys)
	}
	thread := got["threads"].([]any)[0].(map[string]any)
	if thread["resolved"] != false || thread["outdated"] != nil || len(thread["comments"].([]any)) != 2 {
		t.Errorf("thread %v", thread)
	}
}

func TestPRShowDetectsOriginRemote(t *testing.T) {
	prConfig(t)
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@bitbucket.org:ws/repo.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Chdir(dir)

	code, stdout, stderr := runArgs("pr", "show", "42", "--json")
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"repo": "bitbucket.org/ws/repo"`) {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}
}

func TestPRShowErrors(t *testing.T) {
	prConfig(t)
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantMsg  string
	}{
		{"not a number", []string{"pr", "show", "abc", "--repo", "bitbucket.org/ws/repo"}, 2, `"abc" is not a pull request number`},
		{"bad --repo", []string{"pr", "show", "42", "--repo", "ws/repo"}, 2, "is not of the form host/owner/repo"},
		{"no matching profile", []string{"pr", "show", "42", "--repo", "bitbucket.org/other/repo"}, 2, "no profile matches"},
		{"unknown pull request", []string{"pr", "show", "7", "--repo", "bitbucket.org/ws/repo"}, 4, "Resource not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runArgs(tt.args...)
			if code != tt.wantCode || stdout != "" || !strings.Contains(stderr, tt.wantMsg) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestPRListText(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "list", "--repo", "bitbucket.org/ws/repo")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	want := `REPO                   ID  TITLE               AUTHOR         UPDATED
bitbucket.org/ws/repo  43  [draft] Draft idea  Bob            2026-11-01T10:00:00Z
bitbucket.org/ws/repo  42  Add parser          Author Person  2026-10-31T09:15:00Z
`
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
}

func TestPRListJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "list", "--repo", "bitbucket.org/ws/repo", "--limit", "1", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got struct {
		PullRequests []map[string]any `json:"pull_requests"`
		Errors       []any            `json:"errors"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if len(got.PullRequests) != 1 || got.PullRequests[0]["id"] != "43" || got.PullRequests[0]["draft"] != true ||
		got.Errors == nil || len(got.Errors) != 0 {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestPRListEmpty(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "list", "--repo", "bitbucket.org/ws/repo", "--reviewer", "{0000-0000}")
	if code != 0 || stderr != "" || stdout != "No open pull requests.\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRListErrors(t *testing.T) {
	prConfig(t)
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantMsg  string
	}{
		{"zero limit", []string{"pr", "list", "--repo", "bitbucket.org/ws/repo", "--limit", "0"}, 2, "--limit must be at least 1"},
		{"bad reviewer", []string{"pr", "list", "--repo", "bitbucket.org/ws/repo", "--reviewer", "bob"}, 2, "account UUID"},
		{"unapproved without reviewer", []string{"pr", "list", "--repo", "bitbucket.org/ws/repo", "--unapproved"}, 2, "--unapproved needs --reviewer"},
		{"positional argument", []string{"pr", "list", "42", "--repo", "bitbucket.org/ws/repo"}, 2, "unknown command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runArgs(tt.args...)
			if code != tt.wantCode || stdout != "" || !strings.Contains(stderr, tt.wantMsg) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestPRListAllRepos(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "list", "--all-repos", "--limit", "1")
	if code != 4 || !strings.Contains(stdout, "[draft] Draft idea") || strings.Contains(stdout, "Add parser") ||
		!strings.HasPrefix(stderr, "ale-pr: bitbucket.org/ws/broken: GET ") || !strings.HasSuffix(stderr, "Resource not found\n") ||
		strings.Count(stderr, "\n") != 1 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRListAllReposJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "list", "--all-repos", "--json")
	if code != 4 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got struct {
		PullRequests []map[string]any    `json:"pull_requests"`
		Errors       []map[string]string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if len(got.PullRequests) != 2 || len(got.Errors) != 1 || got.Errors[0]["scope"] != "bitbucket.org/ws/broken" || got.Errors[0]["code"] != "not_found" {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestPRListAllReposWithRepo(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "list", "--all-repos", "--repo", "bitbucket.org/ws/repo")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "--all-repos and --repo can't be combined") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRApprove(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "approve", "42", "--repo", "bitbucket.org/ws/repo")
	if code != 0 || stderr != "" || stdout != "Approved bitbucket.org/ws/repo#42.\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRApproveDryRun(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "approve", "42", "--repo", "bitbucket.org/ws/repo", "--dry-run")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "Would approve bitbucket.org/ws/repo#42 by sending:\n  POST http://") ||
		!strings.HasSuffix(stdout, "/2.0/repositories/ws/repo/pullrequests/42/approve\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRApproveJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "approve", "42", "--repo", "bitbucket.org/ws/repo", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if got["repo"] != "bitbucket.org/ws/repo" || got["id"] != "42" || got["result"] != "approved" || got["requests"] == nil {
		t.Errorf("stdout:\n%s", stdout)
	}
}
