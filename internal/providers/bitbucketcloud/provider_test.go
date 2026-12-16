package bitbucketcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lehtaku/ale-pr/internal/domain"
)

func TestCurrentUser(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/user" || r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		_, _ = w.Write([]byte(`{"uuid": "{1234}", "account_id": "5f00", "nickname": "nick", "display_name": "Some One"}`))
	}))
	defer server.Close()

	user, err := New(server.URL+"/2.0", "secret").CurrentUser(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "{1234}" || user.Username == nil || *user.Username != "nick" || user.DisplayName != "Some One" {
		t.Errorf("user %+v", user)
	}
}

const pullRequestJSON = `{
  "id": 42, "title": "Add parser", "summary": {"raw": "Adds the **parser**."},
  "state": "DECLINED", "draft": true,
  "author": {"uuid": "{a}", "nickname": "author", "display_name": "Author Person"},
  "source": {"branch": {"name": "feature/parser"}, "commit": {"hash": "abc123def456"}, "repository": {"full_name": "fork/repo"}},
  "destination": {"branch": {"name": "main"}, "commit": {"hash": "fff000fff000"}, "repository": {"full_name": "ws/repo"}},
  "created_on": "2026-10-30T08:00:00.123456+00:00", "updated_on": "2026-10-31T09:15:00.999999+02:00",
  "links": {"html": {"href": "https://bitbucket.org/ws/repo/pull-requests/42"}},
  "reviewers": [{"uuid": "{ann}", "nickname": "ann", "display_name": "Ann"}, {"uuid": "{bob}", "nickname": "bob", "display_name": "Bob"}],
  "participants": [
    {"user": {"uuid": "{ann}", "nickname": "ann", "display_name": "Ann"}, "role": "REVIEWER", "approved": true, "state": "approved"},
    {"user": {"uuid": "{bob}", "nickname": "bob", "display_name": "Bob"}, "role": "REVIEWER", "approved": false, "state": "changes_requested"},
    {"user": {"uuid": "{cid}", "display_name": "Cid"}, "role": "PARTICIPANT", "approved": false, "state": null},
    {"user": {"uuid": "{dee}", "display_name": "Dee"}, "role": "PARTICIPANT", "approved": true, "state": "approved"}
  ]
}`

const commentsPage2JSON = `{"values": [
  {"id": 4, "parent": {"id": 3}, "content": {"raw": "Thanks."}, "user": {"uuid": "{ann}", "display_name": "Ann"},
   "created_on": "2026-10-31T10:03:00+00:00", "updated_on": "2026-10-31T10:03:00+00:00"},
  {"id": 5, "deleted": true, "inline": {"path": "src/b.go", "from": 7, "to": null}, "content": {"raw": ""},
   "user": {"uuid": "{bob}", "display_name": "Bob"}, "created_on": "2026-10-31T10:04:00+00:00", "updated_on": "2026-10-31T10:04:00+00:00"},
  {"id": 6, "parent": {"id": 5}, "content": {"raw": "Why removed?"}, "user": {"uuid": "{ann}", "display_name": "Ann"},
   "created_on": "2026-10-31T10:05:00+00:00", "updated_on": "2026-10-31T10:05:00+00:00"},
  {"id": 7, "pending": true, "content": {"raw": "draft"}, "user": {"uuid": "{ann}", "display_name": "Ann"},
   "created_on": "2026-10-31T10:06:00+00:00", "updated_on": "2026-10-31T10:06:00+00:00"},
  {"id": 8, "deleted": true, "content": {"raw": ""}, "user": {"uuid": "{ann}", "display_name": "Ann"},
   "created_on": "2026-10-31T10:07:00+00:00", "updated_on": "2026-10-31T10:07:00+00:00"}
]}`

func commentsPage1JSON(next string) string {
	return `{"next": "` + next + `", "values": [
  {"id": 1, "inline": {"path": "src/a.go", "from": null, "to": 12, "start_from": null, "start_to": 10},
   "resolution": {"type": "comment_resolution"}, "content": {"raw": "Rename this."},
   "user": {"uuid": "{ann}", "nickname": "ann", "display_name": "Ann"},
   "links": {"html": {"href": "https://bitbucket.org/ws/repo/pull-requests/42/_/diff#comment-1"}},
   "created_on": "2026-10-31T10:00:00+00:00", "updated_on": "2026-10-31T10:30:00+00:00"},
  {"id": 2, "content": {"raw": "Looks off."}, "user": {"uuid": "{bob}", "display_name": "Bob"},
   "created_on": "2026-10-31T10:01:00+00:00", "updated_on": "2026-10-31T10:01:00+00:00"},
  {"id": 3, "parent": {"id": 1}, "content": {"raw": "Done."}, "user": {"uuid": "{a}", "display_name": "Author Person"},
   "created_on": "2026-10-31T10:02:00+00:00", "updated_on": "2026-10-31T10:02:00+00:00"}
]}`
}

func TestPullRequest(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		const prPath = "/2.0/repositories/ws/repo/pullrequests/42"
		switch {
		case r.URL.Path == prPath:
			_, _ = w.Write([]byte(pullRequestJSON))
		case r.URL.Path == prPath+"/comments" && r.URL.Query().Get("page") == "2":
			_, _ = w.Write([]byte(commentsPage2JSON))
		case r.URL.Path == prPath+"/comments" && r.URL.Query().Get("pagelen") == "100":
			_, _ = w.Write([]byte(commentsPage1JSON(server.URL + prPath + "/comments?pagelen=100&page=2")))
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	defer server.Close()

	pr, err := New(server.URL+"/2.0", "secret").PullRequest(context.Background(), "ws", "repo", "42")
	if err != nil {
		t.Fatal(err)
	}

	summary := pr.PullRequestSummary
	if summary.Repo != "bitbucket.org/ws/repo" || summary.ID != "42" || summary.State != domain.PullRequestClosed || !summary.Draft ||
		summary.SourceBranch != "feature/parser" || summary.TargetBranch != "main" || summary.HeadCommit != "abc123def456" ||
		summary.CreatedAt != "2026-10-30T08:00:00Z" || summary.UpdatedAt != "2026-10-31T07:15:00Z" ||
		summary.URL != "https://bitbucket.org/ws/repo/pull-requests/42" || *summary.Author.Username != "author" {
		t.Errorf("summary %+v", summary)
	}
	if pr.Description != "Adds the **parser**." {
		t.Errorf("description %q", pr.Description)
	}

	var reviewers []string
	for _, r := range pr.Reviewers {
		reviewers = append(reviewers, r.User.DisplayName+":"+string(r.Status))
	}
	if got := strings.Join(reviewers, " "); got != "Ann:approved Bob:changes_requested Dee:approved" {
		t.Errorf("reviewers %s", got)
	}

	if len(pr.Threads) != 3 {
		t.Fatalf("threads %+v", pr.Threads)
	}
	first, general, removed := pr.Threads[0], pr.Threads[1], pr.Threads[2]
	if first.ID != "1" || first.Kind != domain.ThreadInline || !*first.Resolved || first.Outdated != nil ||
		first.Location.Path != "src/a.go" || first.Location.Side != domain.SideNew || *first.Location.Line != 12 || *first.Location.StartLine != 10 || commentIDs(first) != "1 3 4" {
		t.Errorf("inline thread %+v, location %+v", first, first.Location)
	}
	if c := first.Comments[0]; c.Body != "Rename this." || c.URL == nil || c.CreatedAt != "2026-10-31T10:00:00Z" || c.UpdatedAt != "2026-10-31T10:30:00Z" {
		t.Errorf("first comment %+v", c)
	}
	if general.ID != "2" || general.Kind != domain.ThreadGeneral || general.Resolved == nil || *general.Resolved || general.Location != nil ||
		commentIDs(general) != "2" || general.Comments[0].URL != nil {
		t.Errorf("general thread %+v", general)
	}
	if removed.ID != "5" || *removed.Resolved || removed.Location.Side != domain.SideOld || *removed.Location.Line != 7 ||
		removed.Location.StartLine != nil || commentIDs(removed) != "6" {
		t.Errorf("thread of a deleted comment %+v, location %+v", removed, removed.Location)
	}
}

func commentIDs(thread domain.Thread) string {
	ids := make([]string, 0, len(thread.Comments))
	for _, c := range thread.Comments {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, " ")
}

func TestMapState(t *testing.T) {
	for state, want := range map[string]domain.PullRequestState{
		"OPEN": domain.PullRequestOpen, "MERGED": domain.PullRequestMerged,
		"DECLINED": domain.PullRequestClosed, "SUPERSEDED": domain.PullRequestClosed,
	} {
		if got := mapState(state); got != want {
			t.Errorf("%s: %s, want %s", state, got, want)
		}
	}
}

func listedPullRequestJSON(id int, updated string) string {
	return fmt.Sprintf(`{"id": %d, "title": "PR %d", "state": "OPEN", "draft": false,
  "author": {"uuid": "{a}", "nickname": "author", "display_name": "Author Person"},
  "source": {"branch": {"name": "feature/%d"}, "commit": {"hash": "abc%d"}},
  "destination": {"branch": {"name": "main"}, "repository": {"full_name": "ws/repo"}},
  "created_on": "2026-10-30T08:00:00+00:00", "updated_on": "%s",
  "links": {"html": {"href": "https://bitbucket.org/ws/repo/pull-requests/%d"}}}`, id, id, id, id, updated, id)
}

func TestPullRequests(t *testing.T) {
	tests := []struct {
		name, reviewer, wantQuery string
	}{
		{"all", "", `state = "OPEN"`},
		{"@me", "@me", `state = "OPEN" AND reviewers.uuid = "{me}"`},
		{"account UUID", "{0a1b-2c3d}", `state = "OPEN" AND reviewers.uuid = "{0a1b-2c3d}"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				const listPath = "/2.0/repositories/ws/repo/pullrequests"
				query := r.URL.Query()
				switch {
				case r.URL.Path == "/2.0/user":
					_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
				case r.URL.Path != listPath || query.Get("q") != tt.wantQuery || query.Get("sort") != "-updated_on" ||
					query.Get("pagelen") != "3" || query.Has("state"):
					http.Error(w, "unexpected request", http.StatusTeapot)
				case query.Get("page") == "2":
					_, _ = w.Write([]byte(`{"values": [` + listedPullRequestJSON(3, "2026-10-31T07:00:00+00:00") + `,` +
						listedPullRequestJSON(4, "2026-10-31T06:00:00+00:00") + `]}`))
				default:
					next := server.URL + listPath + "?" + query.Encode() + "&page=2"
					_, _ = w.Write([]byte(`{"next": "` + next + `", "values": [` + listedPullRequestJSON(1, "2026-10-31T09:00:00+00:00") + `,` +
						listedPullRequestJSON(2, "2026-10-31T08:00:00+00:00") + `]}`))
				}
			}))
			defer server.Close()

			prs, err := New(server.URL+"/2.0", "secret").PullRequests(context.Background(), "ws", "repo", tt.reviewer, false, 3)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, pr := range prs {
				ids = append(ids, pr.ID)
			}
			if got := strings.Join(ids, " "); got != "1 2 3" {
				t.Fatalf("ids %s", got)
			}
			if pr := prs[0]; pr.Repo != "bitbucket.org/ws/repo" || pr.State != domain.PullRequestOpen || pr.SourceBranch != "feature/1" ||
				pr.HeadCommit != "abc1" || pr.UpdatedAt != "2026-10-31T09:00:00Z" || pr.Author.DisplayName != "Author Person" {
				t.Errorf("first pull request %+v", pr)
			}
		})
	}
}

func TestPullRequestsRejectsReviewer(t *testing.T) {
	_, err := New("http://127.0.0.1:1", "secret").PullRequests(context.Background(), "ws", "repo", `x" OR state = "MERGED`, false, 50)
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeUsage || !strings.Contains(domainErr.Message, "account UUID") {
		t.Errorf("error %v", err)
	}
}

func withParticipants(pr, participants string) string {
	return strings.TrimSuffix(pr, "}") + `, "participants": [` + participants + `]}`
}

func TestPullRequestsUnapproved(t *testing.T) {
	const (
		meApproved = `{"user": {"uuid": "{me}"}, "role": "REVIEWER", "approved": true, "state": "approved"}`
		meNone     = `{"user": {"uuid": "{me}"}, "role": "REVIEWER", "approved": false, "state": null}`
		meChanges  = `{"user": {"uuid": "{me}"}, "role": "REVIEWER", "approved": false, "state": "changes_requested"}`
		other      = `{"user": {"uuid": "{other}"}, "role": "REVIEWER", "approved": true, "state": "approved"}`
	)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const listPath = "/2.0/repositories/ws/repo/pullrequests"
		query := r.URL.Query()
		switch {
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
		case r.URL.Path != listPath || query.Get("q") != `state = "OPEN" AND reviewers.uuid = "{me}"` ||
			query.Get("fields") != "+values.participants" || query.Get("pagelen") != "50":
			http.Error(w, "unexpected request", http.StatusTeapot)
		case query.Get("page") == "2":
			_, _ = w.Write([]byte(`{"values": [` +
				withParticipants(listedPullRequestJSON(3, "2026-10-31T07:00:00+00:00"), meChanges) + `,` +
				withParticipants(listedPullRequestJSON(4, "2026-10-31T06:00:00+00:00"), meNone) + `]}`))
		default:
			next := server.URL + listPath + "?" + query.Encode() + "&page=2"
			_, _ = w.Write([]byte(`{"next": "` + next + `", "values": [` +
				withParticipants(listedPullRequestJSON(1, "2026-10-31T09:00:00+00:00"), meApproved) + `,` +
				withParticipants(listedPullRequestJSON(2, "2026-10-31T08:00:00+00:00"), meNone+`,`+other) + `]}`))
		}
	}))
	defer server.Close()

	prs, err := New(server.URL+"/2.0", "secret").PullRequests(context.Background(), "ws", "repo", "@me", true, 2)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, pr := range prs {
		ids = append(ids, pr.ID)
	}
	if got := strings.Join(ids, " "); got != "2 3" {
		t.Fatalf("ids %s", got)
	}
}

func TestPullRequestsIn(t *testing.T) {
	var listed []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case path == "/2.0/repositories/ws" && r.URL.Query().Get("fields") == "next,values.slug":
			_, _ = w.Write([]byte(`{"values": [{"slug": "api"}, {"slug": "Team-A"}, {"slug": "team-b"}, {"slug": "team-c"}]}`))
		case strings.HasSuffix(path, "/pullrequests"):
			mu.Lock()
			listed = append(listed, path)
			mu.Unlock()
			switch path {
			case "/2.0/repositories/ws/Team-A/pullrequests":
				_, _ = w.Write([]byte(`{"values": [` + listedPullRequestJSON(1, "2026-10-31T09:00:00+00:00") + `]}`))
			case "/2.0/repositories/ws/team-b/pullrequests":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"type": "error", "error": {"message": "Access denied"}}`))
			default:
				_, _ = w.Write([]byte(`{"values": []}`))
			}
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	defer server.Close()

	prs, items, err := New(server.URL+"/2.0", "secret").PullRequestsIn(context.Background(), "ws", "team-*", "", false, 50)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(listed)
	if got := strings.Join(listed, " "); got != "/2.0/repositories/ws/Team-A/pullrequests /2.0/repositories/ws/team-b/pullrequests /2.0/repositories/ws/team-c/pullrequests" {
		t.Errorf("listed %s", got)
	}
	if len(prs) != 1 || prs[0].ID != "1" {
		t.Errorf("pull requests %+v", prs)
	}
	if len(items) != 1 || items[0].Scope != "bitbucket.org/ws/team-b" || items[0].Code != domain.CodePermissionDenied {
		t.Errorf("error items %+v", items)
	}
}

func TestPullRequestsInSingleRepository(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2.0/repositories/ws/api/pullrequests" {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		_, _ = w.Write([]byte(`{"values": [` + listedPullRequestJSON(7, "2026-10-31T09:00:00+00:00") + `]}`))
	}))
	defer server.Close()

	prs, items, err := New(server.URL+"/2.0", "secret").PullRequestsIn(context.Background(), "ws", "api", "", false, 50)
	if err != nil || len(items) != 0 || len(prs) != 1 || prs[0].ID != "7" {
		t.Errorf("pull requests %+v, items %+v, error %v", prs, items, err)
	}
}

func TestPullRequestsInListingFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"type": "error", "error": {"message": "Workspace not found"}}`))
	}))
	defer server.Close()

	_, _, err := New(server.URL+"/2.0", "secret").PullRequestsIn(context.Background(), "nope", "*", "", false, 50)
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeNotFound {
		t.Errorf("error %v", err)
	}
}

func TestApprovalRequests(t *testing.T) {
	tests := []struct {
		name, state, participant string
		want                     domain.ApproveOutcome
		wantRequests             []string
	}{
		{"not reviewed", "OPEN", "", domain.OutcomeWouldApprove, []string{"POST /approve"}},
		{"changes requested", "OPEN", `{"user": {"uuid": "{me}"}, "role": "REVIEWER", "approved": false, "state": "changes_requested"}`,
			domain.OutcomeWouldApprove, []string{"DELETE /request-changes", "POST /approve"}},
		{"already approved", "OPEN", `{"user": {"uuid": "{me}"}, "role": "REVIEWER", "approved": true, "state": "approved"}`,
			domain.OutcomeAlreadyApproved, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := approvalServer(t, tt.state, tt.participant)
			result, err := New(server.URL+"/2.0", "secret").ApprovalRequests(context.Background(), "ws", "repo", "42")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range result.Requests {
				if r.Body != nil {
					t.Errorf("body %v", r.Body)
				}
				got = append(got, r.Method+" "+strings.TrimPrefix(r.URL, server.URL+"/2.0/repositories/ws/repo/pullrequests/42"))
			}
			if result.Repo != "bitbucket.org/ws/repo" || result.ID != "42" || result.Result != tt.want || !slices.Equal(got, tt.wantRequests) {
				t.Errorf("result %+v, requests %v", result, got)
			}
		})
	}
}

func TestApprovalRequestsRejectsMerged(t *testing.T) {
	server := approvalServer(t, "MERGED", "")
	_, err := New(server.URL+"/2.0", "secret").ApprovalRequests(context.Background(), "ws", "repo", "42")
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeUsage || !strings.Contains(domainErr.Message, "is merged") {
		t.Errorf("error %v", err)
	}
}

// approvalServer serves the user {me} and pull request ws/repo#42 in state with an optional participant.
func approvalServer(t *testing.T, state, participant string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			http.Error(w, "unexpected write", http.StatusTeapot)
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
		case r.URL.Path == "/2.0/repositories/ws/repo/pullrequests/42":
			_, _ = fmt.Fprintf(w, `{"id": 42, "state": %q, "destination": {"repository": {"full_name": "ws/repo"}},
  "participants": [%s]}`, state, participant)
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// commentServer serves pull request ws/repo#42 with a diff of src/a.go (new lines 10–17, old lines 10–16) and
// comment 7, and answers a posted comment with comment 9.
func commentServer(t *testing.T) *httptest.Server {
	t.Helper()
	const prPath = "/2.0/repositories/ws/repo/pullrequests/42"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == prPath:
			_, _ = w.Write([]byte(`{"id": 42, "state": "OPEN", "destination": {"repository": {"full_name": "ws/repo"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == prPath+"/diff":
			_, _ = w.Write([]byte("diff --git a/src/a.go b/src/a.go\n--- a/src/a.go\n+++ b/src/a.go\n@@ -10,7 +10,8 @@\n"))
		case r.Method == http.MethodGet && r.URL.Path == prPath+"/comments/7":
			_, _ = w.Write([]byte(`{"id": 7}`))
		case r.Method == http.MethodPost && r.URL.Path == prPath+"/comments":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 9, "content": {"raw": "Nice."}, "user": {"uuid": "{me}", "nickname": "me", "display_name": "Me"},
  "links": {"html": {"href": "https://bitbucket.org/ws/repo/pull-requests/42/_/diff#comment-9"}},
  "created_on": "2026-12-07T10:00:00+00:00", "updated_on": "2026-12-07T10:00:00+00:00"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"type": "error", "error": {"message": "Resource not found"}}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCommentRequest(t *testing.T) {
	line := func(n int) *int { return &n }
	tests := []struct {
		name    string
		comment domain.NewComment
		want    string
	}{
		{"general", domain.NewComment{Body: "Nice."}, `{"content":{"raw":"Nice."}}`},
		{"inline new side", domain.NewComment{Body: "Nice.", Location: &domain.Location{Path: "src/a.go", Side: domain.SideNew, Line: line(12)}},
			`{"content":{"raw":"Nice."},"inline":{"path":"src/a.go","to":12}}`},
		{"inline old range", domain.NewComment{Body: "Nice.", Location: &domain.Location{Path: "src/a.go", Side: domain.SideOld, Line: line(16), StartLine: line(10)}},
			`{"content":{"raw":"Nice."},"inline":{"from":16,"path":"src/a.go","start_from":10}}`},
		{"reply", domain.NewComment{Body: "Nice.", ReplyTo: "7"}, `{"content":{"raw":"Nice."},"parent":{"id":7}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := commentServer(t)
			request, err := New(server.URL+"/2.0", "secret").CommentRequest(context.Background(), "ws", "repo", "42", tt.comment)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(request.Body)
			if request.Method != http.MethodPost || request.URL != server.URL+"/2.0/repositories/ws/repo/pullrequests/42/comments" || string(body) != tt.want {
				t.Errorf("request %s %s %s", request.Method, request.URL, body)
			}
		})
	}
}

func TestCommentRequestChecks(t *testing.T) {
	line := 17
	tests := []struct {
		name    string
		id      string
		comment domain.NewComment
		want    domain.Code
	}{
		{"line not in diff", "42", domain.NewComment{Body: "x", Location: &domain.Location{Path: "src/a.go", Side: domain.SideOld, Line: &line}}, domain.CodeLineNotInDiff},
		{"file not in diff", "42", domain.NewComment{Body: "x", Location: &domain.Location{Path: "src/b.go", Side: domain.SideNew, Line: &line}}, domain.CodeFileNotInDiff},
		{"reply to missing comment", "42", domain.NewComment{Body: "x", ReplyTo: "8"}, domain.CodeNotFound},
		{"missing pull request", "43", domain.NewComment{Body: "x"}, domain.CodeNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := commentServer(t)
			_, err := New(server.URL+"/2.0", "secret").CommentRequest(context.Background(), "ws", "repo", tt.id, tt.comment)
			if !domain.HasCode(err, tt.want) {
				t.Errorf("error %v, want code %s", err, tt.want)
			}
		})
	}
}

func TestPostComment(t *testing.T) {
	server := commentServer(t)
	provider := New(server.URL+"/2.0", "secret")
	request, err := provider.CommentRequest(context.Background(), "ws", "repo", "42", domain.NewComment{Body: "Nice."})
	if err != nil {
		t.Fatal(err)
	}
	comment, err := provider.PostComment(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if comment.ID != "9" || comment.Body != "Nice." || comment.Author.DisplayName != "Me" || comment.URL == nil ||
		*comment.URL != "https://bitbucket.org/ws/repo/pull-requests/42/_/diff#comment-9" || comment.CreatedAt != "2026-12-07T10:00:00Z" {
		t.Errorf("comment %+v", comment)
	}
}

// reviewersServer serves the user {me}, the users {c1d} (also as account ID 5f00cid) and {b0b}, and pull request
// ws/repo#42 in state by author {a} with the reviewers {ann} and {b0b}.
func reviewersServer(t *testing.T, state string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			http.Error(w, "unexpected write", http.StatusTeapot)
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
		case r.URL.Path == "/2.0/users/5f00cid" || r.URL.Path == "/2.0/users/{c1d}":
			_, _ = w.Write([]byte(`{"uuid": "{c1d}", "nickname": "cid", "display_name": "Cid"}`))
		case r.URL.Path == "/2.0/users/{b0b}":
			_, _ = w.Write([]byte(`{"uuid": "{b0b}", "nickname": "bob", "display_name": "Bob"}`))
		case r.URL.Path == "/2.0/users/{a}":
			_, _ = w.Write([]byte(`{"uuid": "{a}", "nickname": "author", "display_name": "Author Person"}`))
		case r.URL.Path == "/2.0/repositories/ws/repo/pullrequests/42":
			_, _ = fmt.Fprintf(w, `{"id": 42, "state": %q, "destination": {"repository": {"full_name": "ws/repo"}},
  "author": {"uuid": "{a}", "display_name": "Author Person"},
  "reviewers": [{"uuid": "{ann}", "display_name": "Ann"}, {"uuid": "{b0b}", "display_name": "Bob"}]}`, state)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"type": "error", "error": {"message": "Resource not found"}}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestReviewerRequests(t *testing.T) {
	tests := []struct {
		name                string
		add, remove         []string
		want                domain.ReviewersOutcome
		wantAdded, wantGone []string
		wantBody            string
	}{
		{"add and remove", []string{"5f00cid", "@me"}, []string{"{b0b}"}, domain.OutcomeWouldUpdate, []string{"{c1d}", "{me}"}, []string{"{b0b}"},
			`{"reviewers":[{"uuid":"{ann}"},{"uuid":"{c1d}"},{"uuid":"{me}"}]}`},
		{"remove only", nil, []string{"{b0b}"}, domain.OutcomeWouldUpdate, nil, []string{"{b0b}"}, `{"reviewers":[{"uuid":"{ann}"}]}`},
		{"nothing to change", []string{"{b0b}"}, []string{"{c1d}"}, domain.OutcomeUnchanged, nil, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := reviewersServer(t, "OPEN")
			result, err := New(server.URL+"/2.0", "secret").ReviewerRequests(context.Background(), "ws", "repo", "42", tt.add, tt.remove)
			if err != nil {
				t.Fatal(err)
			}
			if result.Repo != "bitbucket.org/ws/repo" || result.ID != "42" || result.Result != tt.want ||
				!slices.Equal(userIDs(result.Added), tt.wantAdded) || !slices.Equal(userIDs(result.Removed), tt.wantGone) {
				t.Fatalf("result %+v", result)
			}
			if tt.wantBody == "" {
				if len(result.Requests) != 0 {
					t.Errorf("requests %+v", result.Requests)
				}
				return
			}
			body, _ := json.Marshal(result.Requests[0].Body)
			if len(result.Requests) != 1 || result.Requests[0].Method != http.MethodPut ||
				result.Requests[0].URL != server.URL+"/2.0/repositories/ws/repo/pullrequests/42" || string(body) != tt.wantBody {
				t.Errorf("requests %+v, body %s", result.Requests, body)
			}
		})
	}
}

func TestReviewerRequestsErrors(t *testing.T) {
	tests := []struct {
		name, state string
		add         []string
		code        domain.Code
		message     string
	}{
		{"unknown user", "OPEN", []string{"5f00none"}, domain.CodeNotFound, `Bitbucket user "5f00none" not found`},
		{"name", "OPEN", []string{"Some One"}, domain.CodeUsage, `a Bitbucket user is @me, an account UUID such as {0a1b2c3d-…} or an Atlassian account ID, not "Some One"`},
		{"author", "OPEN", []string{"{a}"}, domain.CodeUsage, "Author Person is the pull request's author and can't review it"},
		{"merged", "MERGED", []string{"{c1d}"}, domain.CodeUsage, "pull request 42 is merged; only the reviewers of open pull requests can be changed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := reviewersServer(t, tt.state)
			_, err := New(server.URL+"/2.0", "secret").ReviewerRequests(context.Background(), "ws", "repo", "42", tt.add, nil)
			var domainErr *domain.Error
			if !errors.As(err, &domainErr) || domainErr.Code != tt.code || domainErr.Message != tt.message {
				t.Errorf("error %v", err)
			}
		})
	}
}

func userIDs(users []domain.User) []string {
	var ids []string
	for _, u := range users {
		ids = append(ids, u.ID)
	}
	return ids
}

func TestUnblockRequests(t *testing.T) {
	const changesRequested = `{"user": {"uuid": "{me}"}, "role": "REVIEWER", "approved": false, "state": "changes_requested"}`
	const myThread = `{"id": 1, "inline": {"path": "a.go", "to": 3}, "content": {"raw": "Fix."}, "user": {"uuid": "{me}"}%s},
  {"id": 2, "parent": {"id": 1}, "content": {"raw": "Done."}, "user": {"uuid": "{a}"}},
  {"id": 3, "content": {"raw": "General."}, "user": {"uuid": "{a}"}}`
	const resolved = `, "resolution": {"type": "comment_resolution"}`
	tests := []struct {
		name, participant, head, comments string
		want                              domain.UnblockOutcome
		wantUnresolved                    []string
		wantPushed                        bool
	}{
		{"not blocked", "", "new000000000", "", domain.OutcomeNotBlocked, nil, false},
		{"met", changesRequested, "new000000000", fmt.Sprintf(myThread, resolved), domain.OutcomeWouldUnblock, []string{}, true},
		{"thread unresolved", changesRequested, "new000000000", fmt.Sprintf(myThread, ""), domain.OutcomeConditionsNotMet, []string{"1"}, true},
		{"nothing pushed", changesRequested, "old000000000", fmt.Sprintf(myThread, resolved), domain.OutcomeConditionsNotMet, []string{}, false},
		{"full hash", changesRequested, "old000000000ffff", "", domain.OutcomeConditionsNotMet, []string{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := unblockServer(t, "OPEN", tt.participant, tt.head, tt.comments)
			result, err := New(server.URL+"/2.0", "secret").UnblockRequests(context.Background(), "ws", "repo", "42")
			if err != nil {
				t.Fatal(err)
			}
			if result.Repo != "bitbucket.org/ws/repo" || result.ID != "42" || result.Result != tt.want {
				t.Fatalf("result %+v", result)
			}
			if tt.want == domain.OutcomeNotBlocked {
				if result.Conditions != nil || len(result.Requests) != 0 {
					t.Errorf("result %+v", result)
				}
				return
			}
			c := result.Conditions
			if !slices.Equal(c.ThreadsResolved.UnresolvedThreadIDs, tt.wantUnresolved) || c.CommitsAfterRequest.Met != tt.wantPushed ||
				c.CommitsAfterRequest.RequestedAt == nil || *c.CommitsAfterRequest.RequestedAt != "2026-12-16T10:14:56Z" {
				t.Errorf("conditions %+v", c)
			}
			var got []string
			for _, r := range result.Requests {
				got = append(got, r.Method+" "+strings.TrimPrefix(r.URL, server.URL+"/2.0/repositories/ws/repo/pullrequests/42"))
			}
			if want := map[bool][]string{true: {"DELETE /request-changes"}}[tt.want == domain.OutcomeWouldUnblock]; !slices.Equal(got, want) {
				t.Errorf("requests %v", got)
			}
		})
	}
}

func TestUnblockRequestsRejectsMerged(t *testing.T) {
	server := unblockServer(t, "MERGED", "", "new000000000", "")
	_, err := New(server.URL+"/2.0", "secret").UnblockRequests(context.Background(), "ws", "repo", "42")
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeUsage || !strings.Contains(domainErr.Message, "only open pull requests can be unblocked") {
		t.Errorf("error %v", err)
	}
}

func TestCommitsAfterRequest(t *testing.T) {
	var activity []apiActivity
	if err := json.Unmarshal([]byte(`[
  {"changes_requested": {"date": "2026-12-10T10:00:00+00:00", "user": {"uuid": "{me}"}}},
  {"update": {"date": "2026-12-12T10:00:00+00:00", "source": {"commit": {"hash": "bbb"}}}},
  {"comment": {"id": 1}},
  {"update": {"date": "2026-12-01T10:00:00+00:00", "source": {"commit": {"hash": "aaa"}}}},
  {"changes_requested": {"date": "2026-12-13T10:00:00+00:00", "user": {"uuid": "{other}"}}}
]`), &activity); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, uuid, head string
		entries          []apiActivity
		wantAt           string // "" for nil
		wantPushed       bool
	}{
		{"pushed", "{me}", "bbb", activity, "2026-12-10T10:00:00Z", true},
		{"same head", "{me}", "aaa", activity, "2026-12-10T10:00:00Z", false},
		{"no change request", "{nobody}", "bbb", activity, "", false},
		{"no update entry", "{me}", "bbb", activity[:1], "2026-12-10T10:00:00Z", false},
	}
	for _, tt := range tests {
		at, pushed := commitsAfterRequest(tt.entries, tt.uuid, tt.head)
		gotAt := ""
		if at != nil {
			gotAt = *at
		}
		if gotAt != tt.wantAt || pushed != tt.wantPushed {
			t.Errorf("%s: requested at %q, pushed %v", tt.name, gotAt, pushed)
		}
	}
}

// unblockServer serves the user {me}, pull request ws/repo#42 in state at head with an optional participant, an
// activity log in two pages where {me} requested changes at head old000000000, and comments.
func unblockServer(t *testing.T, state, participant, head, comments string) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prPath = "/2.0/repositories/ws/repo/pullrequests/42"
		switch {
		case r.Method != http.MethodGet:
			http.Error(w, "unexpected write", http.StatusTeapot)
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid": "{me}", "nickname": "me", "display_name": "Me"}`))
		case r.URL.Path == prPath:
			_, _ = fmt.Fprintf(w, `{"id": 42, "state": %q, "source": {"commit": {"hash": %q}},
  "destination": {"repository": {"full_name": "ws/repo"}}, "participants": [%s]}`, state, head, participant)
		case r.URL.Path == prPath+"/activity" && r.URL.Query().Get("page") == "2":
			_, _ = w.Write([]byte(`{"values": [
  {"update": {"date": "2026-12-15T12:00:00+00:00", "source": {"commit": {"hash": "old000000000"}}}},
  {"update": {"date": "2026-12-08T10:32:42+00:00", "source": {"commit": {"hash": "first0000000"}}}}
]}`))
		case r.URL.Path == prPath+"/activity":
			_, _ = fmt.Fprintf(w, `{"next": %q, "values": [
  {"update": {"date": "2026-12-16T11:00:00+00:00", "source": {"commit": {"hash": "new000000000"}}}},
  {"changes_requested": {"date": "2026-12-16T10:14:56.373265+00:00", "user": {"uuid": "{me}"}}}
]}`, server.URL+prPath+"/activity?page=2")
		case r.URL.Path == prPath+"/comments":
			_, _ = fmt.Fprintf(w, `{"values": [%s]}`, comments)
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server
}
