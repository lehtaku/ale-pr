package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/lehtaku/ale-pr/internal/domain"
)

// prConfig serves the user {me}, the users {a11} (Ann), {c1d} (Cid) and {a}, approving as {me}, changing reviewers, Bitbucket pull request 42 of ws/repo with one inline thread and
// a diff of src/a.go (new lines 10–13), comment 9 for any posted comment, a listing of two open pull requests of which
// the first is a draft, and workspace ws with repositories repo and broken, whose listing fails. It writes a config
// with a Bitbucket profile for ws/*.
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
  "reviewers": [{"uuid": "{a11}", "nickname": "ann", "display_name": "Ann"}, {"uuid": "{b0b}", "nickname": "bob", "display_name": "Bob"}],
  "participants": [{"user": {"uuid": "{a11}", "nickname": "ann", "display_name": "Ann"}, "role": "REVIEWER", "approved": true, "state": "approved"}]
}`))
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
		case r.URL.Path == "/2.0/users/{a11}":
			_, _ = w.Write([]byte(`{"uuid": "{a11}", "nickname": "ann", "display_name": "Ann"}`))
		case r.URL.Path == "/2.0/users/{c1d}":
			_, _ = w.Write([]byte(`{"uuid": "{c1d}", "nickname": "cid", "display_name": "Cid"}`))
		case r.URL.Path == "/2.0/users/{a}":
			_, _ = w.Write([]byte(`{"uuid": "{a}", "nickname": "author", "display_name": "Author Person"}`))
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
		case r.Method == http.MethodPost && r.URL.Path == prPath+"/comments":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 9, "content": {"raw": "Nice."}, "user": {"uuid": "{me}", "display_name": "Me"},
  "links": {"html": {"href": "https://bitbucket.org/ws/repo/pull-requests/42/_/diff#comment-9"}},
  "created_on": "2026-12-07T10:00:00+00:00", "updated_on": "2026-12-07T10:00:00+00:00"}`))
		case r.URL.Path == prPath+"/diff":
			_, _ = w.Write([]byte("diff --git a/src/a.go b/src/a.go\n--- a/src/a.go\n+++ b/src/a.go\n@@ -10,3 +10,4 @@\n"))
		case r.URL.Path == prPath+"/comments/1":
			_, _ = w.Write([]byte(`{"id": 1}`))
		case r.URL.Path == prPath+"/comments":
			_, _ = w.Write([]byte(`{"values": [
  {"id": 1, "inline": {"path": "src/a.go", "to": 12, "start_to": 10}, "content": {"raw": "Rename this.\nIt's unclear."},
   "user": {"uuid": "{a11}", "display_name": "Ann"}, "created_on": "2026-10-31T10:00:00+00:00", "updated_on": "2026-10-31T10:00:00+00:00"},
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

func TestPRUnblockNotBlocked(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "unblock", "42", "--repo", "bitbucket.org/ws/repo")
	if code != 0 || stderr != "" || stdout != "You haven't requested changes on bitbucket.org/ws/repo#42; nothing sent.\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	code, stdout, stderr = runArgs("pr", "unblock", "42", "--repo", "bitbucket.org/ws/repo", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if got["repo"] != "bitbucket.org/ws/repo" || got["id"] != "42" || got["result"] != "not_blocked" || got["conditions"] != nil ||
		got["requests"] == nil {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestWriteUnblockResult(t *testing.T) {
	at := "2026-12-16T10:14:56Z"
	notMet := &domain.UnblockConditions{
		ThreadsResolved:     domain.ThreadsCondition{UnresolvedThreadIDs: []string{"1", "5"}},
		CommitsAfterRequest: domain.CommitsCondition{RequestedAt: &at},
	}
	threadsOnly := &domain.UnblockConditions{
		ThreadsResolved:     domain.ThreadsCondition{UnresolvedThreadIDs: []string{"1"}},
		CommitsAfterRequest: domain.CommitsCondition{Met: true},
	}
	tests := []struct {
		result domain.UnblockResult
		want   string
	}{
		{domain.UnblockResult{Result: domain.OutcomeConditionsNotMet, Conditions: notMet},
			"Not unblocking r#1; nothing sent:\n  unresolved threads you started: 1, 5\n  no commits pushed since your change request (2026-12-16T10:14:56Z)\n"},
		{domain.UnblockResult{Result: domain.OutcomeConditionsNotMet, Conditions: threadsOnly},
			"Not unblocking r#1; nothing sent:\n  unresolved threads you started: 1\n"},
		{domain.UnblockResult{Result: domain.OutcomeWouldUnblock, Requests: []domain.Request{{Method: "DELETE", URL: "https://x/request-changes"}}},
			"Would unblock r#1 by sending:\n  DELETE https://x/request-changes\n"},
		{domain.UnblockResult{Result: domain.OutcomeUnblocked}, "Unblocked r#1.\n"},
	}
	for _, tt := range tests {
		tt.result.Repo, tt.result.ID = "r", "1"
		var b strings.Builder
		if err := writeUnblockResult(&b, tt.result); err != nil || b.String() != tt.want {
			t.Errorf("%s: %q, %v", tt.result.Result, b.String(), err)
		}
	}
}

func TestPRComment(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "comment", "42", "--repo", "bitbucket.org/ws/repo", "--body", "Nice.")
	if code != 0 || stderr != "" || stdout != "Posted comment 9: https://bitbucket.org/ws/repo/pull-requests/42/_/diff#comment-9\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRCommentJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "comment", "42", "--repo", "bitbucket.org/ws/repo", "--body", "Nice.", "--json")
	var got map[string]any
	if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &got) != nil || got["id"] != "9" || got["body"] != "Nice." {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRCommentDryRun(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runWithInput("From stdin.\n", "pr", "comment", "42", "--repo", "bitbucket.org/ws/repo",
		"--body-file", "-", "--file", "src/a.go", "--start-line", "11", "--line", "13", "--dry-run", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got struct {
		DryRun   bool `json:"dry_run"`
		Requests []struct {
			Method, URL string
			Body        json.RawMessage
		} `json:"requests"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if !got.DryRun || len(got.Requests) != 1 {
		t.Fatalf("stdout:\n%s", stdout)
	}
	var body bytes.Buffer
	_ = json.Compact(&body, got.Requests[0].Body)
	if got.Requests[0].Method != "POST" || !strings.HasSuffix(got.Requests[0].URL, "/pullrequests/42/comments") ||
		body.String() != `{"content":{"raw":"From stdin.\n"},"inline":{"path":"src/a.go","start_to":11,"to":13}}` {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestPRCommentDryRunText(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "comment", "42", "--repo", "bitbucket.org/ws/repo", "--body", "Yes.", "--reply-to", "1", "--dry-run")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "Would comment by sending:\n  POST http://") ||
		!strings.HasSuffix(stdout, `/pullrequests/42/comments {"content":{"raw":"Yes."},"parent":{"id":1}}`+"\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRCommentLineNotInDiff(t *testing.T) {
	prConfig(t)
	code, _, stderr := runArgs("pr", "comment", "42", "--repo", "bitbucket.org/ws/repo", "--body", "x", "--file", "src/a.go", "--line", "14", "--json")
	got := decodeError(t, stderr)
	if code != 5 || got.Error.Code != "line_not_in_diff" || got.Error.Message != "src/a.go:14 (new side) is not part of the diff" {
		t.Errorf("exit %d, stderr %s", code, stderr)
	}
	if ranges, _ := json.Marshal(got.Error.Details["commentable_ranges"]); string(ranges) != "[[10,13]]" {
		t.Errorf("details %v", got.Error.Details)
	}
}

func TestPRCommentUsageErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		message string
	}{
		{"no body", nil, "give exactly one of --body and --body-file"},
		{"two bodies", []string{"--body", "x", "--body-file", "-"}, "give exactly one of --body and --body-file"},
		{"blank body", []string{"--body", " \n"}, "the comment body is empty"},
		{"line without file", []string{"--body", "x", "--line", "3"}, "--line needs --file"},
		{"side without file", []string{"--body", "x", "--side", "old"}, "--side needs --file"},
		{"file without line", []string{"--body", "x", "--file", "a.go"}, "--file needs --line"},
		{"unknown side", []string{"--body", "x", "--file", "a.go", "--line", "3", "--side", "left"}, `--side must be new or old, not "left"`},
		{"start after line", []string{"--body", "x", "--file", "a.go", "--line", "3", "--start-line", "4"}, "--start-line must be between 1 and --line"},
		{"reply with file", []string{"--body", "x", "--file", "a.go", "--line", "3", "--reply-to", "1"}, "--reply-to can't be combined with --file"},
		{"bad reply ID", []string{"--body", "x", "--reply-to", "abc"}, `"abc" is not a comment ID`},
		{"empty reply ID", []string{"--body", "x", "--reply-to", ""}, "--reply-to is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prConfig(t)
			args := append([]string{"pr", "comment", "42", "--repo", "bitbucket.org/ws/repo"}, tt.args...)
			code, stdout, stderr := runArgs(args...)
			if code != 2 || stdout != "" || stderr != "ale-pr: "+tt.message+"\n" {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}

func TestPRReviewersList(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo")
	want := "NAME  STATUS\nAnn   approved\nBob   none\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRReviewersListJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got struct {
		Repo      string `json:"repo"`
		ID        string `json:"id"`
		Reviewers []struct {
			User   struct{ ID string } `json:"user"`
			Status string              `json:"status"`
		} `json:"reviewers"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if got.Repo != "bitbucket.org/ws/repo" || got.ID != "42" || len(got.Reviewers) != 2 ||
		got.Reviewers[0].User.ID != "{a11}" || got.Reviewers[0].Status != "approved" {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestPRReviewers(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo", "--add", "{c1d}", "--remove", "{a11},@me")
	want := "Updated the reviewers of bitbucket.org/ws/repo#42: added Cid; removed Ann.\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRReviewersDryRun(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo", "--remove", "{a11}", "--dry-run")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "Would update the reviewers of bitbucket.org/ws/repo#42 by sending:\n  PUT http://") ||
		!strings.HasSuffix(stdout, `/2.0/repositories/ws/repo/pullrequests/42 {"reviewers":[{"uuid":"{b0b}"}]}`+"\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRReviewersUnchanged(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo", "--remove", "{c1d}")
	if code != 0 || stderr != "" || stdout != "No reviewer changes for bitbucket.org/ws/repo#42; nothing sent.\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPRReviewersJSON(t *testing.T) {
	prConfig(t)
	code, stdout, stderr := runArgs("pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo", "--add", "{c1d}", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	added, _ := got["added"].([]any)
	if got["result"] != "updated" || len(added) != 1 || got["removed"] == nil || got["requests"] == nil {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestPRReviewersErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		code    int
		message string
	}{
		{"dry run without change", []string{"--dry-run"}, 2, "--dry-run needs --add or --remove"},
		{"empty user", []string{"--add", "{c1d},"}, 2, "--add and --remove don't take empty users"},
		{"no users", []string{"--add", ""}, 2, "--add and --remove don't take empty users"},
		{"add and remove", []string{"--add", "{c1d}", "--remove", "{c1d}"}, 2, "Cid is given to both --add and --remove"},
		{"author", []string{"--add", "{a}"}, 2, "Author Person is the pull request's author and can't review it"},
		{"unknown user", []string{"--add", "{dead}"}, 4, `Bitbucket user "{dead}" not found`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prConfig(t)
			args := append([]string{"pr", "reviewers", "42", "--repo", "bitbucket.org/ws/repo"}, tt.args...)
			code, stdout, stderr := runArgs(args...)
			if code != tt.code || stdout != "" || stderr != "ale-pr: "+tt.message+"\n" {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}
