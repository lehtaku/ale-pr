package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lehtaku/ale-pr/internal/domain"
)

func TestCurrentUser(t *testing.T) {
	tests := []struct {
		name, body, wantDisplay string
	}{
		{"with name", `{"id": 42, "login": "someone", "name": "Some One"}`, "Some One"},
		{"without name", `{"id": 42, "login": "someone", "name": null}`, "someone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/user" || r.Header.Get("Authorization") != "Bearer secret" ||
					r.Header.Get("Accept") != "application/vnd.github+json" {
					http.Error(w, "unexpected request", http.StatusTeapot)
					return
				}
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			user, err := New(server.URL, "secret").CurrentUser(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if user.ID != "42" || *user.Username != "someone" || user.DisplayName != tt.wantDisplay {
				t.Errorf("user %+v", user)
			}
		})
	}
}

const pullRequestJSON = `{
  "number": 7, "html_url": "https://github.com/o/r/pull/7", "title": "Fix race", "body": null,
  "state": "closed", "merged": true, "draft": false,
  "user": {"id": 1, "login": "author"},
  "head": {"ref": "fix/race", "sha": "0123456789abcdef0123456789abcdef01234567", "repo": null},
  "base": {"ref": "main", "sha": "fff", "repo": {"full_name": "o/r"}},
  "created_at": "2026-10-30T08:00:00Z", "updated_at": "2026-10-31T09:15:00Z",
  "requested_reviewers": [{"id": 2, "login": "ann"}, {"id": 5, "login": "eve"}]
}`

const reviewsPage2JSON = `[
  {"id": 102, "user": {"id": 3, "login": "bob"}, "body": "", "state": "APPROVED", "submitted_at": "2026-10-31T11:00:00Z"},
  {"id": 103, "user": {"id": 4, "login": "cid"}, "body": "", "state": "DISMISSED", "submitted_at": "2026-10-31T11:01:00Z"},
  {"id": 104, "user": null, "body": "", "state": "APPROVED", "submitted_at": "2026-10-31T11:02:00Z"},
  {"id": 105, "user": {"id": 2, "login": "ann"}, "body": "draft summary", "state": "PENDING"}
]`

const reviewsPage1JSON = `[
  {"id": 100, "user": {"id": 2, "login": "ann"}, "body": "", "state": "COMMENTED", "submitted_at": "2026-10-31T10:00:00Z"},
  {"id": 101, "user": {"id": 3, "login": "bob"}, "body": "Please fix the lock.", "state": "CHANGES_REQUESTED",
   "html_url": "https://github.com/o/r/pull/7#pullrequestreview-101", "submitted_at": "2026-10-31T10:05:00Z"}
]`

const issueCommentsJSON = `[
  {"id": 200, "user": {"id": 1, "login": "author"}, "body": "Ready for review.", "html_url": "https://github.com/o/r/pull/7#issuecomment-200",
   "created_at": "2026-10-31T09:00:00Z", "updated_at": "2026-10-31T09:30:00Z"},
  {"id": 201, "user": null, "body": "Old note.", "created_at": "2026-10-31T12:00:00Z", "updated_at": "2026-10-31T12:00:00Z"}
]`

const threadsPage1JSON = `{"data": {"repository": {"pullRequest": {"reviewThreads": {
  "pageInfo": {"hasNextPage": true, "endCursor": "T1"},
  "nodes": [
    {"id": "PRRT_a", "isResolved": true, "isOutdated": false, "path": "src/lock.go", "line": 20, "startLine": 18, "diffSide": "RIGHT",
     "comments": {"pageInfo": {"hasNextPage": false, "endCursor": "x"}, "nodes": [
       {"fullDatabaseId": "300", "state": "SUBMITTED", "author": {"login": "ann", "databaseId": 2}, "body": "Hold the lock.",
        "createdAt": "2026-10-31T10:01:00Z", "updatedAt": "2026-10-31T10:02:00Z", "url": "https://github.com/o/r/pull/7#discussion_r300"},
       {"fullDatabaseId": "301", "state": "SUBMITTED", "author": {"login": "author", "databaseId": 1}, "body": "Done.",
        "createdAt": "2026-10-31T10:20:00Z", "updatedAt": "2026-10-31T10:20:00Z", "url": "https://github.com/o/r/pull/7#discussion_r301"}
     ]}},
    {"id": "PRRT_b", "isResolved": false, "isOutdated": true, "path": "src/old.go", "line": null, "startLine": null, "diffSide": "LEFT",
     "comments": {"pageInfo": {"hasNextPage": true, "endCursor": "C1"}, "nodes": [
       {"fullDatabaseId": "310", "state": "SUBMITTED", "author": {"login": "bob", "databaseId": 3}, "body": "Why removed?",
        "createdAt": "2026-10-31T10:04:00Z", "updatedAt": "2026-10-31T10:04:00Z", "url": "https://github.com/o/r/pull/7#discussion_r310"}
     ]}}
  ]
}}}}}`

const threadsPage2JSON = `{"data": {"repository": {"pullRequest": {"reviewThreads": {
  "pageInfo": {"hasNextPage": false, "endCursor": "T2"},
  "nodes": [
    {"id": "PRRT_c", "isResolved": false, "isOutdated": false, "path": "src/x.go", "line": 3, "startLine": null, "diffSide": "RIGHT",
     "comments": {"pageInfo": {"hasNextPage": false, "endCursor": "y"}, "nodes": [
       {"fullDatabaseId": "320", "state": "PENDING", "author": {"login": "ann", "databaseId": 2}, "body": "draft",
        "createdAt": "2026-10-31T10:40:00Z", "updatedAt": "2026-10-31T10:40:00Z", "url": "https://github.com/o/r/pull/7#discussion_r320"}
     ]}}
  ]
}}}}}`

const threadCommentsJSON = `{"data": {"node": {"comments": {
  "pageInfo": {"hasNextPage": false, "endCursor": "C2"},
  "nodes": [
    {"fullDatabaseId": "311", "state": "SUBMITTED", "author": null, "body": "Because.",
     "createdAt": "2026-10-31T10:30:00Z", "updatedAt": "2026-10-31T10:30:00Z", "url": "https://github.com/o/r/pull/7#discussion_r311"}
  ]
}}}}`

// githubServer serves pull request 7 of o/r over REST and GraphQL, with two pages of reviews and review threads.
func githubServer(t *testing.T) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		const prPath = "/repos/o/r/pulls/7"
		switch {
		case r.Method == http.MethodGet && r.URL.Path == prPath:
			_, _ = w.Write([]byte(pullRequestJSON))
		case r.URL.Path == prPath+"/reviews" && r.URL.Query().Get("page") == "2":
			_, _ = w.Write([]byte(reviewsPage2JSON))
		case r.URL.Path == prPath+"/reviews" && r.URL.Query().Get("per_page") == "100":
			w.Header().Set("Link", `<`+server.URL+prPath+`/reviews?per_page=100&page=2>; rel="next", <`+server.URL+prPath+`/reviews?per_page=100&page=2>; rel="last"`)
			_, _ = w.Write([]byte(reviewsPage1JSON))
		case r.URL.Path == "/repos/o/r/issues/7/comments" && r.URL.Query().Get("per_page") == "100":
			_, _ = w.Write([]byte(issueCommentsJSON))
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			var req struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			vars := req.Variables
			switch {
			case strings.Contains(req.Query, "node(id: $id)") && vars["id"] == "PRRT_b" && vars["cursor"] == "C1":
				_, _ = w.Write([]byte(threadCommentsJSON))
			case strings.Contains(req.Query, "reviewThreads") && vars["owner"] == "o" && vars["repo"] == "r" && vars["number"] == float64(7):
				switch vars["cursor"] {
				case nil:
					_, _ = w.Write([]byte(threadsPage1JSON))
				case "T1":
					_, _ = w.Write([]byte(threadsPage2JSON))
				default:
					http.Error(w, "unexpected cursor", http.StatusTeapot)
				}
			default:
				http.Error(w, "unexpected query", http.StatusTeapot)
			}
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPullRequest(t *testing.T) {
	server := githubServer(t)
	pr, err := New(server.URL, "secret").PullRequest(context.Background(), "o", "r", "7")
	if err != nil {
		t.Fatal(err)
	}

	summary := pr.PullRequestSummary
	if summary.Repo != "github.com/o/r" || summary.ID != "7" || summary.State != domain.PullRequestMerged || summary.Draft ||
		summary.SourceBranch != "fix/race" || summary.TargetBranch != "main" || summary.HeadCommit != "0123456789abcdef0123456789abcdef01234567" ||
		summary.CreatedAt != "2026-10-30T08:00:00Z" || summary.UpdatedAt != "2026-10-31T09:15:00Z" ||
		summary.URL != "https://github.com/o/r/pull/7" || summary.Author.ID != "1" || summary.Author.DisplayName != "author" {
		t.Errorf("summary %+v", summary)
	}
	if pr.Description != "" {
		t.Errorf("description %q", pr.Description)
	}

	var reviewers []string
	for _, r := range pr.Reviewers {
		reviewers = append(reviewers, r.User.DisplayName+":"+string(r.Status))
	}
	if got := strings.Join(reviewers, " "); got != "ann:none eve:none bob:approved cid:none" {
		t.Errorf("reviewers %s", got)
	}

	var threadIDs []string
	for _, thread := range pr.Threads {
		threadIDs = append(threadIDs, thread.ID)
	}
	if got := strings.Join(threadIDs, " "); got != "200 300 310 101 201" {
		t.Fatalf("thread IDs %s", got)
	}
	conversation, resolved, outdated, summaryThread, ghostComment := pr.Threads[0], pr.Threads[1], pr.Threads[2], pr.Threads[3], pr.Threads[4]
	if conversation.Kind != domain.ThreadGeneral || conversation.Resolved != nil || conversation.Outdated != nil || conversation.Location != nil ||
		conversation.Comments[0].UpdatedAt != "2026-10-31T09:30:00Z" || *conversation.Comments[0].URL != "https://github.com/o/r/pull/7#issuecomment-200" {
		t.Errorf("conversation thread %+v", conversation)
	}
	if resolved.Kind != domain.ThreadInline || !*resolved.Resolved || *resolved.Outdated || resolved.Location.Path != "src/lock.go" ||
		resolved.Location.Side != domain.SideNew || *resolved.Location.Line != 20 || *resolved.Location.StartLine != 18 || commentIDs(resolved) != "300 301" {
		t.Errorf("resolved thread %+v, location %+v", resolved, resolved.Location)
	}
	if c := resolved.Comments[0]; c.Author.ID != "2" || *c.Author.Username != "ann" || c.Body != "Hold the lock." || c.UpdatedAt != "2026-10-31T10:02:00Z" ||
		*c.URL != "https://github.com/o/r/pull/7#discussion_r300" {
		t.Errorf("inline comment %+v", c)
	}
	if *outdated.Resolved || !*outdated.Outdated || outdated.Location.Side != domain.SideOld || outdated.Location.Line != nil ||
		outdated.Location.StartLine != nil || commentIDs(outdated) != "310 311" || outdated.Comments[1].Author.DisplayName != "ghost" {
		t.Errorf("outdated thread %+v, location %+v", outdated, outdated.Location)
	}
	if c := summaryThread.Comments[0]; summaryThread.Kind != domain.ThreadGeneral || summaryThread.Resolved != nil || c.Body != "Please fix the lock." ||
		c.CreatedAt != "2026-10-31T10:05:00Z" || c.UpdatedAt != c.CreatedAt || c.Author.DisplayName != "bob" {
		t.Errorf("review summary thread %+v", summaryThread)
	}
	if c := ghostComment.Comments[0]; c.Author.ID != "" || c.Author.Username != nil || c.Author.DisplayName != "ghost" || c.URL != nil {
		t.Errorf("comment of a deleted user %+v", c)
	}
}

func commentIDs(thread domain.Thread) string {
	ids := make([]string, 0, len(thread.Comments))
	for _, c := range thread.Comments {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, " ")
}

func TestPullRequestErrors(t *testing.T) {
	tests := []struct {
		name     string
		graphql  string
		wantCode domain.Code
		wantMsg  string
	}{
		{"GraphQL error", `{"data": null, "errors": [{"type": "FORBIDDEN", "message": "Resource not accessible by integration"}]}`,
			domain.CodeAPIError, "Resource not accessible by integration"},
		{"no pull request", `{"data": {"repository": {"pullRequest": null}}}`, domain.CodeNotFound, "pull request 7 not found in o/r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/o/r/pulls/7":
					_, _ = w.Write([]byte(pullRequestJSON))
				case "/repos/o/r/pulls/7/reviews", "/repos/o/r/issues/7/comments":
					_, _ = w.Write([]byte(`[]`))
				case "/graphql":
					_, _ = w.Write([]byte(tt.graphql))
				default:
					http.Error(w, "unexpected request", http.StatusTeapot)
				}
			}))
			defer server.Close()

			_, err := New(server.URL, "secret").PullRequest(context.Background(), "o", "r", "7")
			var domainErr *domain.Error
			if !errors.As(err, &domainErr) || domainErr.Code != tt.wantCode || !strings.Contains(domainErr.Message, tt.wantMsg) {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestGraphqlURL(t *testing.T) {
	for base, want := range map[string]string{
		"https://api.github.com":              "https://api.github.com/graphql",
		"https://github.example.com/api/v3":   "https://github.example.com/api/graphql",
		"https://github.example.com/api/v3/":  "https://github.example.com/api/graphql",
		"https://proxy.example.com/github/v3": "https://proxy.example.com/github/v3/graphql",
	} {
		if got := graphqlURL(base); got != want {
			t.Errorf("%s: %s, want %s", base, got, want)
		}
	}
}

func TestMapState(t *testing.T) {
	tests := []struct {
		state  string
		merged bool
		want   domain.PullRequestState
	}{
		{"open", false, domain.PullRequestOpen},
		{"closed", false, domain.PullRequestClosed},
		{"closed", true, domain.PullRequestMerged},
	}
	for _, tt := range tests {
		if got := mapState(tt.state, tt.merged); got != tt.want {
			t.Errorf("%s, merged %v: %s, want %s", tt.state, tt.merged, got, tt.want)
		}
	}
}

func searchNode(number int, state string, draft bool, updated string) string {
	return fmt.Sprintf(`{"number": %d, "url": "https://github.com/o/r/pull/%d", "title": "PR %d", "state": %q, "isDraft": %v,
  "headRefName": "feature/%d", "baseRefName": "main", "headRefOid": "sha%d", "createdAt": "2026-10-30T08:00:00Z", "updatedAt": %q,
  "author": {"login": "author", "databaseId": 1}, "repository": {"nameWithOwner": "o/r"}}`, number, number, number, state, draft, number, number, updated)
}

func TestPullRequests(t *testing.T) {
	tests := []struct {
		name, reviewer, wantQuery string
	}{
		{"all", "", "repo:o/r is:pr is:open sort:updated-desc"},
		{"@me", "@me", "repo:o/r is:pr is:open sort:updated-desc review-involves:@me"},
		{"login", "some-one", "repo:o/r is:pr is:open sort:updated-desc review-involves:some-one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Query     string         `json:"query"`
					Variables map[string]any `json:"variables"`
				}
				if r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&req) != nil ||
					!strings.Contains(req.Query, "search(query: $query, type: ISSUE") || req.Variables["query"] != tt.wantQuery ||
					req.Variables["withReviews"] != false || req.Variables["reviewer"] != nil {
					http.Error(w, "unexpected request", http.StatusTeapot)
					return
				}
				switch vars := req.Variables; {
				case vars["cursor"] == nil && vars["first"] == float64(3):
					_, _ = w.Write([]byte(`{"data": {"search": {"pageInfo": {"hasNextPage": true, "endCursor": "S1"}, "nodes": [` +
						searchNode(1, "OPEN", true, "2026-10-31T09:00:00Z") + `,` + searchNode(2, "OPEN", false, "2026-10-31T08:00:00Z") + `]}}}`))
				case vars["cursor"] == "S1" && vars["first"] == float64(1):
					_, _ = w.Write([]byte(`{"data": {"search": {"pageInfo": {"hasNextPage": true, "endCursor": "S2"}, "nodes": [` +
						searchNode(3, "OPEN", false, "2026-10-31T07:00:00Z") + `]}}}`))
				default:
					http.Error(w, "unexpected page", http.StatusTeapot)
				}
			}))
			defer server.Close()

			prs, err := New(server.URL, "secret").PullRequests(context.Background(), "o", "r", tt.reviewer, false, 3)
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
			if pr := prs[0]; pr.Repo != "github.com/o/r" || pr.State != domain.PullRequestOpen || !pr.Draft || pr.SourceBranch != "feature/1" ||
				pr.TargetBranch != "main" || pr.HeadCommit != "sha1" || pr.UpdatedAt != "2026-10-31T09:00:00Z" ||
				pr.Author.ID != "1" || pr.Author.DisplayName != "author" {
				t.Errorf("first pull request %+v", pr)
			}
		})
	}
}

func TestPullRequestsRejectsReviewer(t *testing.T) {
	_, err := New("http://127.0.0.1:1", "secret").PullRequests(context.Background(), "o", "r", "x repo:other/repo", false, 50)
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeUsage || !strings.Contains(domainErr.Message, "@me or a login") {
		t.Errorf("error %v", err)
	}
}

func withReview(node, state string) string {
	return strings.TrimSuffix(node, "}") + `, "reviews": {"nodes": [{"state": "` + state + `"}]}}`
}

func TestPullRequestsUnapproved(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			_, _ = w.Write([]byte(`{"id": 7, "login": "me"}`))
			return
		}
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if r.URL.Path != "/graphql" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			!strings.Contains(req.Query, "reviews(author: $reviewer") ||
			req.Variables["query"] != "repo:o/r is:pr is:open sort:updated-desc review-involves:@me" ||
			req.Variables["reviewer"] != "me" || req.Variables["withReviews"] != true || req.Variables["first"] != float64(100) {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		switch req.Variables["cursor"] {
		case nil:
			_, _ = w.Write([]byte(`{"data": {"search": {"pageInfo": {"hasNextPage": true, "endCursor": "S1"}, "nodes": [` +
				withReview(searchNode(1, "OPEN", false, "2026-10-31T09:00:00Z"), "APPROVED") + `,` +
				withReview(searchNode(2, "OPEN", false, "2026-10-31T08:00:00Z"), "CHANGES_REQUESTED") + `]}}}`))
		case "S1":
			_, _ = w.Write([]byte(`{"data": {"search": {"pageInfo": {"hasNextPage": false, "endCursor": "S2"}, "nodes": [` +
				withReview(searchNode(3, "OPEN", false, "2026-10-31T07:00:00Z"), "DISMISSED") + `,` +
				searchNode(4, "OPEN", false, "2026-10-31T06:00:00Z") + `]}}}`))
		default:
			http.Error(w, "unexpected page", http.StatusTeapot)
		}
	}))
	defer server.Close()

	prs, err := New(server.URL, "secret").PullRequests(context.Background(), "o", "r", "@me", true, 3)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, pr := range prs {
		ids = append(ids, pr.ID)
	}
	if got := strings.Join(ids, " "); got != "2 3 4" {
		t.Fatalf("ids %s", got)
	}
}

func TestMapSearchPullRequestState(t *testing.T) {
	for state, want := range map[string]domain.PullRequestState{
		"OPEN": domain.PullRequestOpen, "CLOSED": domain.PullRequestClosed, "MERGED": domain.PullRequestMerged,
	} {
		if got := mapSearchPullRequest(apiSearchPullRequest{State: state}).State; got != want {
			t.Errorf("%s: %s, want %s", state, got, want)
		}
	}
}

func TestPullRequestsIn(t *testing.T) {
	tests := []struct {
		name, pattern, wantQuery string
		wantIDs                  string
	}{
		{"one repository", "r", "repo:o/r is:pr is:open sort:updated-desc", "1 2"},
		{"every repository", "*", "user:o is:pr is:open sort:updated-desc", "1 2"},
		{"partial pattern", "team-*", "user:o is:pr is:open sort:updated-desc", "3 4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Variables map[string]any `json:"variables"`
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || req.Variables["query"] != tt.wantQuery {
					http.Error(w, "unexpected request", http.StatusTeapot)
					return
				}
				node := func(number int, repo string) string {
					return strings.Replace(searchNode(number, "OPEN", false, "2026-10-31T09:00:00Z"), `"o/r"`, `"o/`+repo+`"`, 1)
				}
				switch req.Variables["cursor"] {
				case nil:
					_, _ = w.Write([]byte(`{"data": {"search": {"pageInfo": {"hasNextPage": true, "endCursor": "S1"}, "nodes": [` +
						node(1, "api") + `,` + node(2, "web") + `]}}}`))
				case "S1":
					_, _ = w.Write([]byte(`{"data": {"search": {"pageInfo": {"hasNextPage": true, "endCursor": "S2"}, "nodes": [` +
						node(3, "Team-A") + `,` + node(4, "team-b") + `,` + node(5, "team-c") + `]}}}`))
				default:
					http.Error(w, "unexpected page", http.StatusTeapot)
				}
			}))
			defer server.Close()

			prs, items, err := New(server.URL, "secret").PullRequestsIn(context.Background(), "o", tt.pattern, "", false, 2)
			if err != nil || len(items) != 0 {
				t.Fatalf("items %+v, error %v", items, err)
			}
			var ids []string
			for _, pr := range prs {
				ids = append(ids, pr.ID)
			}
			if got := strings.Join(ids, " "); got != tt.wantIDs {
				t.Errorf("ids %s, want %s", got, tt.wantIDs)
			}
		})
	}
}

func TestPullRequestsInRejectsNames(t *testing.T) {
	for _, tt := range []struct{ owner, pattern string }{{"o is:closed", "*"}, {"o", "r is:closed"}} {
		_, _, err := New("http://127.0.0.1:1", "secret").PullRequestsIn(context.Background(), tt.owner, tt.pattern, "", false, 50)
		var domainErr *domain.Error
		if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeConfigInvalid {
			t.Errorf("%s/%s: error %v", tt.owner, tt.pattern, err)
		}
	}
}

func TestApprovalRequests(t *testing.T) {
	tests := []struct {
		name, state, reviews string
		merged               bool
		want                 domain.ApproveOutcome
	}{
		{"approval dismissed", "open", `[{"id": 1, "user": {"id": 7}, "state": "APPROVED"}, {"id": 2, "user": {"id": 7}, "state": "DISMISSED"},
  {"id": 3, "user": {"id": 8}, "state": "APPROVED"}]`, false, domain.OutcomeWouldApprove},
		{"changes requested", "open", `[{"id": 1, "user": {"id": 7}, "state": "CHANGES_REQUESTED"}, {"id": 2, "user": {"id": 7}, "state": "COMMENTED"}]`,
			false, domain.OutcomeWouldApprove},
		{"already approved", "open", `[{"id": 1, "user": {"id": 7}, "state": "CHANGES_REQUESTED"}, {"id": 2, "user": {"id": 7}, "state": "APPROVED"},
  {"id": 3, "user": {"id": 7}, "state": "COMMENTED"}]`, false, domain.OutcomeAlreadyApproved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := githubApprovalServer(t, tt.state, tt.merged, tt.reviews)
			result, err := New(server.URL, "secret").ApprovalRequests(context.Background(), "o", "r", "5")
			if err != nil {
				t.Fatal(err)
			}
			if result.Repo != "github.com/o/r" || result.ID != "5" || result.Result != tt.want {
				t.Fatalf("result %+v", result)
			}
			if tt.want == domain.OutcomeAlreadyApproved {
				if len(result.Requests) != 0 {
					t.Errorf("requests %+v", result.Requests)
				}
				return
			}
			body, _ := json.Marshal(result.Requests[0].Body)
			if len(result.Requests) != 1 || result.Requests[0].Method != http.MethodPost ||
				result.Requests[0].URL != server.URL+"/repos/o/r/pulls/5/reviews" || string(body) != `{"commit_id":"sha5","event":"APPROVE"}` {
				t.Errorf("requests %+v, body %s", result.Requests, body)
			}
		})
	}
}

func TestApprovalRequestsRejectsClosed(t *testing.T) {
	for _, merged := range []bool{false, true} {
		server := githubApprovalServer(t, "closed", merged, `[]`)
		_, err := New(server.URL, "secret").ApprovalRequests(context.Background(), "o", "r", "5")
		var domainErr *domain.Error
		if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeUsage || !strings.Contains(domainErr.Message, "only open pull requests") {
			t.Errorf("merged %v: error %v", merged, err)
		}
	}
}

// githubApprovalServer serves the user 7 and pull request o/r#5 in state with reviews.
func githubApprovalServer(t *testing.T, state string, merged bool, reviews string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			http.Error(w, "unexpected write", http.StatusTeapot)
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"id": 7, "login": "me"}`))
		case r.URL.Path == "/repos/o/r/pulls/5":
			_, _ = fmt.Fprintf(w, `{"number": 5, "html_url": "https://github.com/o/r/pull/5", "state": %q, "merged": %v,
  "head": {"ref": "feature", "sha": "sha5"}, "base": {"ref": "main", "repo": {"full_name": "o/r"}}}`, state, merged)
		case r.URL.Path == "/repos/o/r/pulls/5/reviews":
			_, _ = w.Write([]byte(reviews))
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// githubCommentServer serves pull request o/r#5 at head sha5 with a second page of files holding a.go (new lines
// 10–17, old lines 10–16), review comment 70 of pull request 5 and 71 of pull request 6, and answers a posted
// comment with comment 90.
func githubCommentServer(t *testing.T) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/5":
			_, _ = w.Write([]byte(`{"number": 5, "html_url": "https://github.com/o/r/pull/5", "state": "open",
  "head": {"ref": "feature", "sha": "sha5"}, "base": {"ref": "main", "repo": {"full_name": "o/r"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/5/files" && r.URL.Query().Get("page") == "":
			w.Header().Set("Link", `<`+server.URL+`/repos/o/r/pulls/5/files?per_page=100&page=2>; rel="next"`)
			_, _ = w.Write([]byte(`[{"filename": "image.png"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/5/files":
			_, _ = w.Write([]byte(`[{"filename": "a.go", "patch": "@@ -10,7 +10,8 @@ func a() {\n context\n+added"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/comments/70":
			_, _ = w.Write([]byte(`{"id": 70, "pull_request_url": "https://api.github.com/repos/o/r/pulls/5"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/comments/71":
			_, _ = w.Write([]byte(`{"id": 71, "pull_request_url": "https://api.github.com/repos/o/r/pulls/56"}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 90, "user": {"id": 7, "login": "me"}, "body": "Nice.", "html_url": "https://github.com/o/r/pull/5#discussion_r90",
  "created_at": "2026-12-07T10:00:00Z", "updated_at": "2026-12-07T10:00:00Z"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message": "Not Found"}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCommentRequest(t *testing.T) {
	line := func(n int) *int { return &n }
	tests := []struct {
		name     string
		comment  domain.NewComment
		wantPath string
		wantBody string
	}{
		{"general", domain.NewComment{Body: "Nice."}, "/repos/o/r/issues/5/comments", `{"body":"Nice."}`},
		{"inline new side", domain.NewComment{Body: "Nice.", Location: &domain.Location{Path: "a.go", Side: domain.SideNew, Line: line(17)}},
			"/repos/o/r/pulls/5/comments", `{"body":"Nice.","commit_id":"sha5","line":17,"path":"a.go","side":"RIGHT"}`},
		{"inline old range", domain.NewComment{Body: "Nice.", Location: &domain.Location{Path: "a.go", Side: domain.SideOld, Line: line(16), StartLine: line(10)}},
			"/repos/o/r/pulls/5/comments", `{"body":"Nice.","commit_id":"sha5","line":16,"path":"a.go","side":"LEFT","start_line":10,"start_side":"LEFT"}`},
		{"reply", domain.NewComment{Body: "Nice.", ReplyTo: "70"}, "/repos/o/r/pulls/5/comments/70/replies", `{"body":"Nice."}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := githubCommentServer(t)
			request, err := New(server.URL, "secret").CommentRequest(context.Background(), "o", "r", "5", tt.comment)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(request.Body)
			if request.Method != http.MethodPost || request.URL != server.URL+tt.wantPath || string(body) != tt.wantBody {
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
		{"line not in diff", "5", domain.NewComment{Body: "x", Location: &domain.Location{Path: "a.go", Side: domain.SideOld, Line: &line}}, domain.CodeLineNotInDiff},
		{"binary file", "5", domain.NewComment{Body: "x", Location: &domain.Location{Path: "image.png", Side: domain.SideNew, Line: &line}}, domain.CodeLineNotInDiff},
		{"file not in diff", "5", domain.NewComment{Body: "x", Location: &domain.Location{Path: "b.go", Side: domain.SideNew, Line: &line}}, domain.CodeFileNotInDiff},
		{"reply to a comment of another pull request", "5", domain.NewComment{Body: "x", ReplyTo: "71"}, domain.CodeNotFound},
		{"reply to a conversation comment", "5", domain.NewComment{Body: "x", ReplyTo: "72"}, domain.CodeNotFound},
		{"missing pull request", "6", domain.NewComment{Body: "x"}, domain.CodeNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := githubCommentServer(t)
			_, err := New(server.URL, "secret").CommentRequest(context.Background(), "o", "r", tt.id, tt.comment)
			if !domain.HasCode(err, tt.want) {
				t.Errorf("error %v, want code %s", err, tt.want)
			}
		})
	}
}

func TestPostComment(t *testing.T) {
	server := githubCommentServer(t)
	provider := New(server.URL, "secret")
	request, err := provider.CommentRequest(context.Background(), "o", "r", "5", domain.NewComment{Body: "Nice.", ReplyTo: "70"})
	if err != nil {
		t.Fatal(err)
	}
	comment, err := provider.PostComment(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if comment.ID != "90" || comment.Body != "Nice." || comment.Author.DisplayName != "me" || comment.URL == nil ||
		*comment.URL != "https://github.com/o/r/pull/5#discussion_r90" || comment.CreatedAt != "2026-12-07T10:00:00Z" {
		t.Errorf("comment %+v", comment)
	}
}

// githubReviewersServer serves the user 7 (me), the users bob (3), cid (4) and author (1), and pull request o/r#5 in
// state by author with the requested reviewers ann (2) and bob.
func githubReviewersServer(t *testing.T, state string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			http.Error(w, "unexpected write", http.StatusTeapot)
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"id": 7, "login": "me"}`))
		case r.URL.Path == "/users/bob":
			_, _ = w.Write([]byte(`{"id": 3, "login": "bob", "name": "Bob B"}`))
		case r.URL.Path == "/users/cid":
			_, _ = w.Write([]byte(`{"id": 4, "login": "cid", "name": null}`))
		case r.URL.Path == "/users/author":
			_, _ = w.Write([]byte(`{"id": 1, "login": "author"}`))
		case r.URL.Path == "/repos/o/r/pulls/5":
			_, _ = fmt.Fprintf(w, `{"number": 5, "html_url": "https://github.com/o/r/pull/5", "state": %q, "merged": false,
  "user": {"id": 1, "login": "author"}, "base": {"ref": "main", "repo": {"full_name": "o/r"}},
  "requested_reviewers": [{"id": 2, "login": "ann"}, {"id": 3, "login": "bob"}]}`, state)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message": "Not Found"}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestReviewerRequests(t *testing.T) {
	tests := []struct {
		name         string
		add, remove  []string
		want         domain.ReviewersOutcome
		wantRequests []string
	}{
		{"add and remove", []string{"cid", "@me"}, []string{"bob"}, domain.OutcomeWouldUpdate,
			[]string{`POST {"reviewers":["cid","me"]}`, `DELETE {"reviewers":["bob"]}`}},
		{"add only", []string{"cid", "bob"}, nil, domain.OutcomeWouldUpdate, []string{`POST {"reviewers":["cid"]}`}},
		{"remove only", nil, []string{"bob", "cid"}, domain.OutcomeWouldUpdate, []string{`DELETE {"reviewers":["bob"]}`}},
		{"nothing to change", []string{"bob"}, []string{"cid"}, domain.OutcomeUnchanged, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := githubReviewersServer(t, "open")
			result, err := New(server.URL, "secret").ReviewerRequests(context.Background(), "o", "r", "5", tt.add, tt.remove)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range result.Requests {
				if r.URL != server.URL+"/repos/o/r/pulls/5/requested_reviewers" {
					t.Errorf("URL %s", r.URL)
				}
				body, _ := json.Marshal(r.Body)
				got = append(got, r.Method+" "+string(body))
			}
			if result.Repo != "github.com/o/r" || result.ID != "5" || result.Result != tt.want || !slices.Equal(got, tt.wantRequests) {
				t.Errorf("result %+v, requests %v", result, got)
			}
		})
	}
}

func TestReviewerRequestsUsers(t *testing.T) {
	server := githubReviewersServer(t, "open")
	result, err := New(server.URL, "secret").ReviewerRequests(context.Background(), "o", "r", "5", []string{"cid"}, []string{"bob"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Added) != 1 || result.Added[0].ID != "4" || result.Added[0].DisplayName != "cid" ||
		len(result.Removed) != 1 || result.Removed[0].ID != "3" || result.Removed[0].DisplayName != "Bob B" {
		t.Errorf("added %+v, removed %+v", result.Added, result.Removed)
	}
}

func TestReviewerRequestsErrors(t *testing.T) {
	tests := []struct {
		name, state string
		add         []string
		code        domain.Code
		message     string
	}{
		{"unknown user", "open", []string{"nobody"}, domain.CodeNotFound, `GitHub user "nobody" not found`},
		{"not a login", "open", []string{"Some One"}, domain.CodeUsage, `a GitHub user is @me or a login, not "Some One"`},
		{"author", "open", []string{"author"}, domain.CodeUsage, "author is the pull request's author and can't review it"},
		{"closed", "closed", []string{"cid"}, domain.CodeUsage, "pull request 5 is closed; only the reviewers of open pull requests can be changed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := githubReviewersServer(t, tt.state)
			_, err := New(server.URL, "secret").ReviewerRequests(context.Background(), "o", "r", "5", tt.add, nil)
			var domainErr *domain.Error
			if !errors.As(err, &domainErr) || domainErr.Code != tt.code || domainErr.Message != tt.message {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestUnblockRequests(t *testing.T) {
	const blocked = `[{"id": 1, "user": {"id": 7}, "state": "CHANGES_REQUESTED", "commit_id": "sha1", "submitted_at": "2026-12-01T10:00:00Z"},
  {"id": 2, "user": {"id": 7}, "state": "CHANGES_REQUESTED", "commit_id": "%s", "submitted_at": "2026-12-02T10:00:00.5Z"},
  {"id": 3, "user": {"id": 7}, "state": "COMMENTED", "commit_id": "sha5", "submitted_at": "2026-12-03T10:00:00Z"}]`
	tests := []struct {
		name, reviews  string
		myThreadDone   bool
		want           domain.UnblockOutcome
		wantUnresolved []string
		wantPushed     bool
	}{
		{"not blocked", `[{"id": 1, "user": {"id": 7}, "state": "CHANGES_REQUESTED"}, {"id": 2, "user": {"id": 7}, "state": "DISMISSED"}]`,
			true, domain.OutcomeNotBlocked, nil, false},
		{"met", fmt.Sprintf(blocked, "sha2"), true, domain.OutcomeWouldUnblock, []string{}, true},
		{"thread unresolved", fmt.Sprintf(blocked, "sha2"), false, domain.OutcomeConditionsNotMet, []string{"400"}, true},
		{"nothing pushed", fmt.Sprintf(blocked, "sha5"), true, domain.OutcomeConditionsNotMet, []string{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := githubUnblockServer(t, "open", tt.reviews, tt.myThreadDone)
			result, err := New(server.URL, "secret").UnblockRequests(context.Background(), "o", "r", "5")
			if err != nil {
				t.Fatal(err)
			}
			if result.Repo != "github.com/o/r" || result.ID != "5" || result.Result != tt.want {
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
				c.CommitsAfterRequest.RequestedAt == nil || *c.CommitsAfterRequest.RequestedAt != "2026-12-02T10:00:00Z" {
				t.Errorf("conditions %+v", c)
			}
			if tt.want != domain.OutcomeWouldUnblock {
				if len(result.Requests) != 0 {
					t.Errorf("requests %+v", result.Requests)
				}
				return
			}
			body, _ := json.Marshal(result.Requests[0].Body)
			if len(result.Requests) != 1 || result.Requests[0].Method != http.MethodPut ||
				result.Requests[0].URL != server.URL+"/repos/o/r/pulls/5/reviews/2/dismissals" ||
				string(body) != `{"message":"Unblocked by ale-pr: my review threads are resolved and new commits were pushed"}` {
				t.Errorf("requests %+v, body %s", result.Requests, body)
			}
		})
	}
}

func TestUnblockRequestsRejectsClosed(t *testing.T) {
	server := githubUnblockServer(t, "closed", `[]`, true)
	_, err := New(server.URL, "secret").UnblockRequests(context.Background(), "o", "r", "5")
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) || domainErr.Code != domain.CodeUsage || !strings.Contains(domainErr.Message, "only open pull requests can be unblocked") {
		t.Errorf("error %v", err)
	}
}

// githubUnblockServer serves the user 7, pull request o/r#5 in state at head sha5 with reviews, and two review threads:
// thread 400 started by user 7 (resolved when myThreadDone) and an unresolved thread 410 started by user 2.
func githubUnblockServer(t *testing.T, state, reviews string, myThreadDone bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"id": 7, "login": "me"}`))
		case r.URL.Path == "/repos/o/r/pulls/5":
			_, _ = fmt.Fprintf(w, `{"number": 5, "html_url": "https://github.com/o/r/pull/5", "state": %q,
  "head": {"ref": "feature", "sha": "sha5"}, "base": {"ref": "main", "repo": {"full_name": "o/r"}}}`, state)
		case r.URL.Path == "/repos/o/r/pulls/5/reviews":
			_, _ = w.Write([]byte(reviews))
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			_, _ = fmt.Fprintf(w, `{"data": {"repository": {"pullRequest": {"reviewThreads": {
  "pageInfo": {"hasNextPage": false},
  "nodes": [
    {"id": "PRRT_a", "isResolved": %v, "path": "a.go", "line": 3, "diffSide": "RIGHT", "comments": {"pageInfo": {"hasNextPage": false}, "nodes": [
      {"fullDatabaseId": "400", "state": "SUBMITTED", "author": {"login": "me", "databaseId": 7}, "createdAt": "2026-12-02T09:00:00Z"},
      {"fullDatabaseId": "401", "state": "SUBMITTED", "author": {"login": "ann", "databaseId": 2}, "createdAt": "2026-12-02T11:00:00Z"}]}},
    {"id": "PRRT_b", "isResolved": false, "path": "a.go", "line": 5, "diffSide": "RIGHT", "comments": {"pageInfo": {"hasNextPage": false}, "nodes": [
      {"fullDatabaseId": "410", "state": "SUBMITTED", "author": {"login": "ann", "databaseId": 2}, "createdAt": "2026-12-02T09:30:00Z"}]}}
  ]
}}}}}`, myThreadDone)
		default:
			http.Error(w, "unexpected request", http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server
}
