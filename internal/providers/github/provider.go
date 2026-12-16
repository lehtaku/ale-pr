package github

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/lehtaku/ale-pr/internal/domain"
)

// login and repoName keep users and repositories from adding qualifiers to search queries.
var (
	login    = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	repoName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// Provider implements providers.PrProvider for GitHub and GitHub Enterprise Server.
type Provider struct {
	client *client
}

// New returns a GitHub provider; an empty baseURL means DefaultBaseURL.
func New(baseURL, token string) *Provider {
	return &Provider{client: newClient(baseURL, token)}
}

// CurrentUser returns the user the token belongs to.
func (p *Provider) CurrentUser(ctx context.Context) (domain.User, error) {
	user, err := p.client.currentUser(ctx)
	if err != nil {
		return domain.User{}, err
	}
	return mapUser(user), nil
}

// PullRequest returns pull request id of owner/repo with its reviewers and comment threads.
func (p *Provider) PullRequest(ctx context.Context, owner, repo, id string) (domain.PullRequest, error) {
	number, err := strconv.Atoi(id)
	if err != nil {
		return domain.PullRequest{}, domain.Errorf(domain.CodeUsage, "%q is not a pull request number", id)
	}
	pr, err := p.client.pullRequest(ctx, owner, repo, number)
	if err != nil {
		return domain.PullRequest{}, err
	}
	reviews, err := p.client.reviews(ctx, owner, repo, number)
	if err != nil {
		return domain.PullRequest{}, err
	}
	comments, err := p.client.issueComments(ctx, owner, repo, number)
	if err != nil {
		return domain.PullRequest{}, err
	}
	threads, err := p.client.reviewThreads(ctx, owner, repo, number)
	if err != nil {
		return domain.PullRequest{}, err
	}
	return mapPullRequest(pr, reviews, comments, threads), nil
}

// ApprovalRequests plans approving pull request id of owner/repo as the token's user, pinned to the head commit it
// read.
func (p *Provider) ApprovalRequests(ctx context.Context, owner, repo, id string) (domain.ApproveResult, error) {
	number, err := strconv.Atoi(id)
	if err != nil {
		return domain.ApproveResult{}, domain.Errorf(domain.CodeUsage, "%q is not a pull request number", id)
	}
	me, err := p.client.currentUser(ctx)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	pr, err := p.client.pullRequest(ctx, owner, repo, number)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	if state := mapState(pr.State, pr.Merged); state != domain.PullRequestOpen {
		return domain.ApproveResult{}, domain.Errorf(domain.CodeUsage, "pull request %s is %s; only open pull requests can be approved", id, state)
	}
	reviews, err := p.client.reviews(ctx, owner, repo, number)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	result := domain.ApproveResult{Repo: webHost(pr.HTMLURL) + "/" + pr.Base.Repo.FullName, ID: strconv.Itoa(pr.Number), Requests: []domain.Request{}}
	if reviewStatusOf(reviews, me.ID) == domain.ReviewApproved {
		result.Result = domain.OutcomeAlreadyApproved
		return result, nil
	}
	result.Result = domain.OutcomeWouldApprove
	result.Requests = []domain.Request{p.client.approveRequest(owner, repo, number, pr.Head.SHA)}
	return result, nil
}

// UnblockRequests plans dismissing the token's user's latest changes-requested review on pull request id of
// owner/repo when rule B holds. The author has pushed when the head commit differs from the one the review was made on.
// Only review threads can be resolved, so conversation comments and review summaries aren't read.
func (p *Provider) UnblockRequests(ctx context.Context, owner, repo, id string) (domain.UnblockResult, error) {
	number, err := strconv.Atoi(id)
	if err != nil {
		return domain.UnblockResult{}, domain.Errorf(domain.CodeUsage, "%q is not a pull request number", id)
	}
	me, err := p.client.currentUser(ctx)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	pr, err := p.client.pullRequest(ctx, owner, repo, number)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	if state := mapState(pr.State, pr.Merged); state != domain.PullRequestOpen {
		return domain.UnblockResult{}, domain.Errorf(domain.CodeUsage, "pull request %s is %s; only open pull requests can be unblocked", id, state)
	}
	reviews, err := p.client.reviews(ctx, owner, repo, number)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	result := domain.UnblockResult{Repo: webHost(pr.HTMLURL) + "/" + pr.Base.Repo.FullName, ID: strconv.Itoa(pr.Number),
		Result: domain.OutcomeNotBlocked, Requests: []domain.Request{}}
	if reviewStatusOf(reviews, me.ID) != domain.ReviewChangesRequested {
		return result, nil
	}
	threads, err := p.client.reviewThreads(ctx, owner, repo, number)
	if err != nil {
		return domain.UnblockResult{}, err
	}

	review := latestChangeRequest(reviews, me.ID)
	var requestedAt *string
	if review.SubmittedAt != nil {
		at := domain.FormatTime(*review.SubmittedAt)
		requestedAt = &at
	}
	pushed := review.CommitID != "" && review.CommitID != pr.Head.SHA
	conditions := domain.CheckUnblock(mapThreads(nil, nil, threads), strconv.FormatInt(me.ID, 10), requestedAt, pushed)
	result.Conditions = &conditions
	if !conditions.Met() {
		result.Result = domain.OutcomeConditionsNotMet
		return result, nil
	}
	result.Result = domain.OutcomeWouldUnblock
	result.Requests = []domain.Request{p.client.dismissRequest(owner, repo, number, review.ID)}
	return result, nil
}

// ReviewerRequests plans requesting reviews from add and withdrawing the review requests of remove on pull request
// id of owner/repo: a POST for the additions, then a DELETE for the removals, or nothing when no request changes.
func (p *Provider) ReviewerRequests(ctx context.Context, owner, repo, id string, add, remove []string) (domain.ReviewersResult, error) {
	number, err := strconv.Atoi(id)
	if err != nil {
		return domain.ReviewersResult{}, domain.Errorf(domain.CodeUsage, "%q is not a pull request number", id)
	}
	pr, err := p.client.pullRequest(ctx, owner, repo, number)
	if err != nil {
		return domain.ReviewersResult{}, err
	}
	if state := mapState(pr.State, pr.Merged); state != domain.PullRequestOpen {
		return domain.ReviewersResult{}, domain.Errorf(domain.CodeUsage, "pull request %s is %s; only the reviewers of open pull requests can be changed", id, state)
	}
	addUsers, err := p.users(ctx, add)
	if err != nil {
		return domain.ReviewersResult{}, err
	}
	removeUsers, err := p.users(ctx, remove)
	if err != nil {
		return domain.ReviewersResult{}, err
	}
	current := make([]domain.User, 0, len(pr.RequestedReviewers))
	for _, u := range pr.RequestedReviewers {
		current = append(current, mapSimpleUser(&u))
	}
	added, removed, err := domain.ReviewerChange(current, addUsers, removeUsers, mapSimpleUser(pr.User))
	if err != nil {
		return domain.ReviewersResult{}, err
	}

	result := domain.ReviewersResult{Repo: webHost(pr.HTMLURL) + "/" + pr.Base.Repo.FullName, ID: strconv.Itoa(pr.Number),
		Result: domain.OutcomeUnchanged, Added: added, Removed: removed, Requests: []domain.Request{}}
	if len(added) > 0 {
		result.Requests = append(result.Requests, p.client.reviewRequestsRequest(http.MethodPost, owner, repo, number, logins(added)))
	}
	if len(removed) > 0 {
		result.Requests = append(result.Requests, p.client.reviewRequestsRequest(http.MethodDelete, owner, repo, number, logins(removed)))
	}
	if len(result.Requests) > 0 {
		result.Result = domain.OutcomeWouldUpdate
	}
	return result, nil
}

// users looks up each user: "@me" is the token's user, anything else a login.
func (p *Provider) users(ctx context.Context, ids []string) ([]domain.User, error) {
	users := make([]domain.User, 0, len(ids))
	for _, id := range ids {
		var user apiUser
		var err error
		switch {
		case id == "@me":
			user, err = p.client.currentUser(ctx)
		case login.MatchString(id):
			user, err = p.client.user(ctx, id)
			if domain.HasCode(err, domain.CodeNotFound) {
				return nil, domain.Errorf(domain.CodeNotFound, "GitHub user %q not found", id)
			}
		default:
			return nil, domain.Errorf(domain.CodeUsage, "a GitHub user is @me or a login, not %q", id)
		}
		if err != nil {
			return nil, err
		}
		users = append(users, mapUser(user))
	}
	return users, nil
}

func logins(users []domain.User) []string {
	result := make([]string, 0, len(users))
	for _, u := range users {
		result = append(result, *u.Username)
	}
	return result
}

// Send sends requests in order.
func (p *Provider) Send(ctx context.Context, requests []domain.Request) error {
	return p.client.http.Send(ctx, requests)
}

// CommentRequest plans posting comment on pull request id of owner/repo. An inline comment is pinned to the head
// commit it read; only review comments can be replied to.
func (p *Provider) CommentRequest(ctx context.Context, owner, repo, id string, comment domain.NewComment) (domain.Request, error) {
	number, err := strconv.Atoi(id)
	if err != nil {
		return domain.Request{}, domain.Errorf(domain.CodeUsage, "%q is not a pull request number", id)
	}
	pr, err := p.client.pullRequest(ctx, owner, repo, number)
	if err != nil {
		return domain.Request{}, err
	}
	if comment.Location != nil {
		apiFiles, err := p.client.files(ctx, owner, repo, number)
		if err != nil {
			return domain.Request{}, err
		}
		files := make([]domain.DiffFile, 0, len(apiFiles))
		for _, f := range apiFiles {
			files = append(files, domain.NewDiffFile(f.Filename, f.Patch))
		}
		if err := domain.CheckDiffLines(files, *comment.Location); err != nil {
			return domain.Request{}, err
		}
	}
	if comment.ReplyTo != "" {
		if err := p.checkReplyTarget(ctx, owner, repo, number, comment.ReplyTo); err != nil {
			return domain.Request{}, err
		}
	}
	return p.client.commentRequest(owner, repo, number, pr.Head.SHA, comment), nil
}

// checkReplyTarget checks that commentID is a review comment of pull request number.
func (p *Provider) checkReplyTarget(ctx context.Context, owner, repo string, number int, commentID string) error {
	target, err := p.client.reviewComment(ctx, owner, repo, commentID)
	if err != nil && !domain.HasCode(err, domain.CodeNotFound) {
		return err
	}
	if err != nil || !strings.HasSuffix(target.PullRequestURL, fmt.Sprintf("/pulls/%d", number)) {
		return domain.Errorf(domain.CodeNotFound, "comment %s is not an inline comment of pull request %d; on GitHub only inline comments can be replied to", commentID, number)
	}
	return nil
}

// PostComment sends a request from CommentRequest and returns the created comment.
func (p *Provider) PostComment(ctx context.Context, request domain.Request) (domain.Comment, error) {
	var created apiPullRequestComment
	if _, err := p.client.http.Do(ctx, request.Method, request.URL, request.Body, &created); err != nil {
		return domain.Comment{}, err
	}
	return mapComment(created.ID, created.User, created.Body, created.HTMLURL, created.CreatedAt, created.UpdatedAt), nil
}

// PullRequests returns at most limit open pull requests of owner/repo, most recently updated first. A reviewer
// ("@me" or a login) keeps those the user is asked to review, directly or through a team, or has reviewed; unapproved
// also drops those whose latest approving, changes-requested or dismissed review by the user is an approval.
func (p *Provider) PullRequests(ctx context.Context, owner, repo, reviewer string, unapproved bool, limit int) ([]domain.PullRequestSummary, error) {
	return p.search(ctx, fmt.Sprintf("repo:%s/%s", owner, repo), reviewer, unapproved, limit, nil)
}

// PullRequestsIn returns at most limit open pull requests across the owner's repositories whose names match
// repoPattern, most recently updated first. It runs one search over the owner's repositories and filters the results
// locally when repoPattern is a partial pattern such as "team-*", so it never reports per-repository errors.
func (p *Provider) PullRequestsIn(ctx context.Context, owner, repoPattern, reviewer string, unapproved bool, limit int) ([]domain.PullRequestSummary, []domain.ErrorItem, error) {
	if !login.MatchString(owner) {
		return nil, nil, domain.Errorf(domain.CodeConfigInvalid, "%q is not a GitHub owner", owner)
	}
	var prs []domain.PullRequestSummary
	var err error
	switch {
	case !domain.IsPattern(repoPattern):
		if !repoName.MatchString(repoPattern) {
			return nil, nil, domain.Errorf(domain.CodeConfigInvalid, "%q is not a GitHub repository name", repoPattern)
		}
		prs, err = p.search(ctx, fmt.Sprintf("repo:%s/%s", owner, repoPattern), reviewer, unapproved, limit, nil)
	case repoPattern == "*":
		prs, err = p.search(ctx, "user:"+owner, reviewer, unapproved, limit, nil)
	default:
		prs, err = p.search(ctx, "user:"+owner, reviewer, unapproved, limit, func(pr apiSearchPullRequest) bool {
			_, name, _ := strings.Cut(pr.Repository.NameWithOwner, "/")
			return domain.MatchName(repoPattern, name)
		})
	}
	return prs, []domain.ErrorItem{}, err
}

// search returns at most limit open pull requests within scope (a repo: or user: qualifier), most recently updated
// first, optionally only those a reviewer is involved in and, with unapproved, hasn't approved.
func (p *Provider) search(ctx context.Context, scope, reviewer string, unapproved bool, limit int, keep func(apiSearchPullRequest) bool) ([]domain.PullRequestSummary, error) {
	query := scope + " is:pr is:open sort:updated-desc"
	if reviewer != "" {
		if reviewer != "@me" && !login.MatchString(reviewer) {
			return nil, domain.Errorf(domain.CodeUsage, "a GitHub user is @me or a login, not %q", reviewer)
		}
		query += " review-involves:" + reviewer
	}
	var reviewsBy string
	if unapproved && reviewer != "" {
		reviewsBy = reviewer
		if reviewer == "@me" {
			me, err := p.client.currentUser(ctx)
			if err != nil {
				return nil, err
			}
			reviewsBy = me.Login
		}
		inScope := keep
		keep = func(pr apiSearchPullRequest) bool {
			return (inScope == nil || inScope(pr)) && latestReviewStatus(pr) != domain.ReviewApproved
		}
	}
	prs, err := p.client.searchPullRequests(ctx, query, reviewsBy, limit, keep)
	if err != nil {
		return nil, err
	}
	summaries := make([]domain.PullRequestSummary, 0, len(prs))
	for _, pr := range prs {
		summaries = append(summaries, mapSearchPullRequest(pr))
	}
	return summaries, nil
}
