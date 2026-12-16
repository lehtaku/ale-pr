// Package bitbucketcloud is the Bitbucket Cloud adapter.
package bitbucketcloud

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/lehtaku/ale-pr/internal/domain"
	"github.com/lehtaku/ale-pr/internal/transport"
)

// DefaultBaseURL is the Bitbucket Cloud REST API root.
const DefaultBaseURL = "https://api.bitbucket.org/2.0"

type client struct {
	http *transport.Client
}

// apiUser is an account object, as returned by GET /user.
type apiUser struct {
	UUID        string `json:"uuid"`
	Nickname    string `json:"nickname"`
	DisplayName string `json:"display_name"`
}

type apiLinks struct {
	HTML struct {
		Href string `json:"href"`
	} `json:"html"`
}

type apiEndpoint struct {
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Branch struct {
		Name string `json:"name"`
	} `json:"branch"`
	Commit struct {
		Hash string `json:"hash"`
	} `json:"commit"`
}

type apiParticipant struct {
	User     apiUser `json:"user"`
	Role     string  `json:"role"` // PARTICIPANT or REVIEWER
	Approved bool    `json:"approved"`
	State    *string `json:"state"` // approved, changes_requested or null
}

// apiPullRequest is a pull request. Listings include participants only when asked for with fields and never include
// reviewers.
type apiPullRequest struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Summary struct {
		Raw string `json:"raw"`
	} `json:"summary"`
	State        string           `json:"state"`
	Draft        bool             `json:"draft"`
	Author       apiUser          `json:"author"`
	Source       apiEndpoint      `json:"source"`
	Destination  apiEndpoint      `json:"destination"`
	CreatedOn    time.Time        `json:"created_on"`
	UpdatedOn    time.Time        `json:"updated_on"`
	Links        apiLinks         `json:"links"`
	Reviewers    []apiUser        `json:"reviewers"`
	Participants []apiParticipant `json:"participants"`
}

type apiInline struct {
	Path      string `json:"path"`
	From      *int   `json:"from"` // old side
	To        *int   `json:"to"`   // new side
	StartFrom *int   `json:"start_from"`
	StartTo   *int   `json:"start_to"`
}

type apiComment struct {
	ID        int64     `json:"id"`
	CreatedOn time.Time `json:"created_on"`
	UpdatedOn time.Time `json:"updated_on"`
	Content   struct {
		Raw string `json:"raw"`
	} `json:"content"`
	User    apiUser `json:"user"`
	Deleted bool    `json:"deleted"`
	Pending bool    `json:"pending"`
	Parent  *struct {
		ID int64 `json:"id"`
	} `json:"parent"`
	Inline     *apiInline `json:"inline"`
	Resolution *struct {
		Type string `json:"type"`
	} `json:"resolution"`
	Links apiLinks `json:"links"`
}

// apiActivity is an entry of a pull request's activity log. Update entries record the source commit at each change of
// the pull request, including its creation; entries of other kinds leave both fields nil.
type apiActivity struct {
	Update *struct {
		Date   time.Time   `json:"date"`
		Source apiEndpoint `json:"source"`
	} `json:"update"`
	ChangesRequested *struct {
		Date time.Time `json:"date"`
		User apiUser   `json:"user"`
	} `json:"changes_requested"`
}

func newClient(baseURL, token string) *client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	// API tokens work as bearer tokens, so no account email is needed.
	return &client{http: &transport.Client{BaseURL: baseURL, Authorization: transport.BearerAuth(token)}}
}

func (c *client) currentUser(ctx context.Context) (apiUser, error) {
	var user apiUser
	_, err := c.http.Do(ctx, http.MethodGet, "user", nil, &user)
	return user, err
}

func pullRequestsPath(workspace, slug string) string {
	return fmt.Sprintf("repositories/%s/%s/pullrequests", url.PathEscape(workspace), url.PathEscape(slug))
}

func pullRequestPath(workspace, slug, id string) string {
	return pullRequestsPath(workspace, slug) + "/" + url.PathEscape(id)
}

func (c *client) pullRequest(ctx context.Context, workspace, slug, id string) (apiPullRequest, error) {
	var pr apiPullRequest
	_, err := c.http.Do(ctx, http.MethodGet, pullRequestPath(workspace, slug, id), nil, &pr)
	return pr, err
}

// user returns the account with an Atlassian account ID or an account UUID.
func (c *client) user(ctx context.Context, id string) (apiUser, error) {
	var user apiUser
	_, err := c.http.Do(ctx, http.MethodGet, "users/"+url.PathEscape(id), nil, &user)
	return user, err
}

// reviewersRequest returns the request that replaces the pull request's reviewers with the accounts uuids.
func (c *client) reviewersRequest(workspace, slug, id string, uuids []string) domain.Request {
	reviewers := make([]map[string]string, 0, len(uuids))
	for _, uuid := range uuids {
		reviewers = append(reviewers, map[string]string{"uuid": uuid})
	}
	return c.http.NewRequest(http.MethodPut, pullRequestPath(workspace, slug, id), map[string]any{"reviewers": reviewers})
}

// approveRequests returns the requests that approve a pull request, after removing the user's change request when
// removeChangeRequest is set.
func (c *client) approveRequests(workspace, slug, id string, removeChangeRequest bool) []domain.Request {
	var requests []domain.Request
	if removeChangeRequest {
		requests = append(requests, c.http.NewRequest(http.MethodDelete, pullRequestPath(workspace, slug, id)+"/request-changes", nil))
	}
	return append(requests, c.http.NewRequest(http.MethodPost, pullRequestPath(workspace, slug, id)+"/approve", nil))
}

// removeChangeRequestRequest returns the request that removes the user's change request.
func (c *client) removeChangeRequestRequest(workspace, slug, id string) domain.Request {
	return c.http.NewRequest(http.MethodDelete, pullRequestPath(workspace, slug, id)+"/request-changes", nil)
}

// activity returns the pull request's activity log. Its entries aren't strictly ordered by date.
func (c *client) activity(ctx context.Context, workspace, slug, id string) ([]apiActivity, error) {
	var entries []apiActivity
	err := transport.Pages(pullRequestPath(workspace, slug, id)+"/activity", func(path string) (string, error) {
		var page struct {
			Values []apiActivity `json:"values"`
			Next   string        `json:"next"`
		}
		if _, err := c.http.Do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return "", err
		}
		entries = append(entries, page.Values...)
		return page.Next, nil
	})
	return entries, err
}

// diff returns the pull request's diff in git format. Bitbucket redirects to the repository diff of the pull
// request's commits.
func (c *client) diff(ctx context.Context, workspace, slug, id string) (string, error) {
	return c.http.Text(ctx, pullRequestPath(workspace, slug, id)+"/diff")
}

func (c *client) comment(ctx context.Context, workspace, slug, id, commentID string) (apiComment, error) {
	var comment apiComment
	_, err := c.http.Do(ctx, http.MethodGet, pullRequestPath(workspace, slug, id)+"/comments/"+url.PathEscape(commentID), nil, &comment)
	return comment, err
}

// commentRequest returns the request that posts comment: inline.to and start_to anchor it on the new side,
// inline.from and start_from on the old side, and parent makes it a reply.
func (c *client) commentRequest(workspace, slug, id string, comment domain.NewComment) domain.Request {
	body := map[string]any{"content": map[string]string{"raw": comment.Body}}
	if loc := comment.Location; loc != nil {
		lineKey, startKey := "to", "start_to"
		if loc.Side == domain.SideOld {
			lineKey, startKey = "from", "start_from"
		}
		inline := map[string]any{"path": loc.Path, lineKey: *loc.Line}
		if loc.StartLine != nil {
			inline[startKey] = *loc.StartLine
		}
		body["inline"] = inline
	}
	if comment.ReplyTo != "" {
		parentID, _ := strconv.ParseInt(comment.ReplyTo, 10, 64)
		body["parent"] = map[string]int64{"id": parentID}
	}
	return c.http.NewRequest(http.MethodPost, pullRequestPath(workspace, slug, id)+"/comments", body)
}

// repositorySlugs returns the slug of every repository in the workspace that the token can read.
func (c *client) repositorySlugs(ctx context.Context, workspace string) ([]string, error) {
	var slugs []string
	path := fmt.Sprintf("repositories/%s?pagelen=100&fields=next,values.slug", url.PathEscape(workspace))
	err := transport.Pages(path, func(path string) (string, error) {
		var page struct {
			Values []struct {
				Slug string `json:"slug"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if _, err := c.http.Do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return "", err
		}
		for _, repo := range page.Values {
			slugs = append(slugs, repo.Slug)
		}
		return page.Next, nil
	})
	return slugs, err
}

// maxPageLen is the largest page size the pull request listing accepts.
const maxPageLen = 50

// openPullRequests returns at most limit open pull requests, most recently updated first; a non-empty reviewerUUID
// keeps those with that requested reviewer. The state is part of the query because a q parameter overrides state.
// A non-nil keep gets the participants, drops the pull requests it rejects, and the listing continues until limit are
// kept.
func (c *client) openPullRequests(ctx context.Context, workspace, slug, reviewerUUID string, limit int, keep func(apiPullRequest) bool) ([]apiPullRequest, error) {
	query := `state = "OPEN"`
	if reviewerUUID != "" {
		query += fmt.Sprintf(` AND reviewers.uuid = "%s"`, reviewerUUID)
	}
	params := url.Values{"q": {query}, "sort": {"-updated_on"}, "pagelen": {strconv.Itoa(min(limit, maxPageLen))}}
	if keep != nil {
		params.Set("pagelen", strconv.Itoa(maxPageLen))
		params.Set("fields", "+values.participants")
	}
	var prs []apiPullRequest
	err := transport.Pages(pullRequestsPath(workspace, slug)+"?"+params.Encode(), func(path string) (string, error) {
		var page struct {
			Values []apiPullRequest `json:"values"`
			Next   string           `json:"next"`
		}
		if _, err := c.http.Do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return "", err
		}
		for _, pr := range page.Values {
			if keep == nil || keep(pr) {
				prs = append(prs, pr)
			}
		}
		if len(prs) >= limit {
			return "", nil
		}
		return page.Next, nil
	})
	return prs[:min(len(prs), limit)], err
}

// comments returns every comment of a pull request, oldest first, including deleted ones and replies.
func (c *client) comments(ctx context.Context, workspace, slug, id string) ([]apiComment, error) {
	var comments []apiComment
	err := transport.Pages(pullRequestPath(workspace, slug, id)+"/comments?pagelen=100", func(path string) (string, error) {
		var page struct {
			Values []apiComment `json:"values"`
			Next   string       `json:"next"`
		}
		if _, err := c.http.Do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return "", err
		}
		comments = append(comments, page.Values...)
		return page.Next, nil
	})
	return comments, err
}
