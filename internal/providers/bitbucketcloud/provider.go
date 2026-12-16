package bitbucketcloud

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"sync"

	"github.com/lehtaku/ale-pr/internal/domain"
)

var (
	accountUUID = regexp.MustCompile(`^\{[0-9A-Fa-f-]+\}$`)
	accountID   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z:-]*$`)
)

// maxParallel caps the repository listings PullRequestsIn runs at once.
const maxParallel = 8

// Provider implements providers.PrProvider for Bitbucket Cloud.
type Provider struct {
	client *client
}

// New returns a Bitbucket Cloud provider; an empty baseURL means DefaultBaseURL.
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

// PullRequest returns pull request id of workspace/slug with its reviewers and comment threads.
func (p *Provider) PullRequest(ctx context.Context, workspace, slug, id string) (domain.PullRequest, error) {
	pr, err := p.client.pullRequest(ctx, workspace, slug, id)
	if err != nil {
		return domain.PullRequest{}, err
	}
	comments, err := p.client.comments(ctx, workspace, slug, id)
	if err != nil {
		return domain.PullRequest{}, err
	}
	return mapPullRequest(pr, comments), nil
}

// PullRequests returns at most limit open pull requests of workspace/slug, most recently updated first. A reviewer
// ("@me" or an account UUID) keeps those where the user is a requested reviewer; Bitbucket can't filter on
// participants, so pull requests the user reviewed without being requested are left out. Unapproved also drops those
// the reviewer has approved.
func (p *Provider) PullRequests(ctx context.Context, workspace, slug, reviewer string, unapproved bool, limit int) ([]domain.PullRequestSummary, error) {
	reviewerUUID, err := p.reviewerUUID(ctx, reviewer)
	if err != nil {
		return nil, err
	}
	return p.openPullRequests(ctx, workspace, slug, reviewerUUID, unapproved, limit)
}

// PullRequestsIn returns open pull requests, at most limit per repository, across the workspace's repositories whose
// slugs match repoPattern. It lists the workspace's repositories first, unless repoPattern names a single repository,
// and then queries maxParallel repositories at a time.
func (p *Provider) PullRequestsIn(ctx context.Context, workspace, repoPattern, reviewer string, unapproved bool, limit int) ([]domain.PullRequestSummary, []domain.ErrorItem, error) {
	reviewerUUID, err := p.reviewerUUID(ctx, reviewer)
	if err != nil {
		return nil, nil, err
	}
	slugs := []string{repoPattern}
	if domain.IsPattern(repoPattern) {
		all, err := p.client.repositorySlugs(ctx, workspace)
		if err != nil {
			return nil, nil, err
		}
		slugs = slices.DeleteFunc(all, func(slug string) bool { return !domain.MatchName(repoPattern, slug) })
	}

	results := make([][]domain.PullRequestSummary, len(slugs))
	errs := make([]error, len(slugs))
	running := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for i, slug := range slugs {
		wg.Go(func() {
			running <- struct{}{}
			defer func() { <-running }()
			results[i], errs[i] = p.openPullRequests(ctx, workspace, slug, reviewerUUID, unapproved, limit)
		})
	}
	wg.Wait()

	summaries := []domain.PullRequestSummary{}
	items := []domain.ErrorItem{}
	for i, slug := range slugs {
		if errs[i] != nil {
			items = append(items, domain.NewErrorItem(host+"/"+workspace+"/"+slug, errs[i]))
		}
		summaries = append(summaries, results[i]...)
	}
	return summaries, items, nil
}

func (p *Provider) openPullRequests(ctx context.Context, workspace, slug, reviewerUUID string, unapproved bool, limit int) ([]domain.PullRequestSummary, error) {
	var keep func(apiPullRequest) bool
	if unapproved {
		keep = func(pr apiPullRequest) bool {
			return reviewStatusOf(pr.Participants, reviewerUUID) != domain.ReviewApproved
		}
	}
	prs, err := p.client.openPullRequests(ctx, workspace, slug, reviewerUUID, limit, keep)
	if err != nil {
		return nil, err
	}
	summaries := make([]domain.PullRequestSummary, 0, len(prs))
	for _, pr := range prs {
		summaries = append(summaries, mapSummary(pr))
	}
	return summaries, nil
}

// ApprovalRequests plans approving pull request id of workspace/slug as the token's user. A change request of that
// user is removed first.
func (p *Provider) ApprovalRequests(ctx context.Context, workspace, slug, id string) (domain.ApproveResult, error) {
	me, err := p.client.currentUser(ctx)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	pr, err := p.client.pullRequest(ctx, workspace, slug, id)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	if state := mapState(pr.State); state != domain.PullRequestOpen {
		return domain.ApproveResult{}, domain.Errorf(domain.CodeUsage, "pull request %s is %s; only open pull requests can be approved", id, state)
	}
	result := domain.ApproveResult{Repo: host + "/" + pr.Destination.Repository.FullName, ID: strconv.Itoa(pr.ID), Requests: []domain.Request{}}
	status := reviewStatusOf(pr.Participants, me.UUID)
	if status == domain.ReviewApproved {
		result.Result = domain.OutcomeAlreadyApproved
		return result, nil
	}
	result.Result = domain.OutcomeWouldApprove
	result.Requests = p.client.approveRequests(workspace, slug, id, status == domain.ReviewChangesRequested)
	return result, nil
}

// ReviewerRequests plans requesting reviews from add and taking remove off the reviewers of pull request id of
// workspace/slug: one PUT with the whole new reviewer list, or nothing when no reviewer changes.
func (p *Provider) ReviewerRequests(ctx context.Context, workspace, slug, id string, add, remove []string) (domain.ReviewersResult, error) {
	pr, err := p.client.pullRequest(ctx, workspace, slug, id)
	if err != nil {
		return domain.ReviewersResult{}, err
	}
	if state := mapState(pr.State); state != domain.PullRequestOpen {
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
	current := make([]domain.User, 0, len(pr.Reviewers))
	for _, r := range pr.Reviewers {
		current = append(current, mapUser(r))
	}
	added, removed, err := domain.ReviewerChange(current, addUsers, removeUsers, mapUser(pr.Author))
	if err != nil {
		return domain.ReviewersResult{}, err
	}

	result := domain.ReviewersResult{Repo: host + "/" + pr.Destination.Repository.FullName, ID: strconv.Itoa(pr.ID),
		Result: domain.OutcomeUnchanged, Added: added, Removed: removed, Requests: []domain.Request{}}
	if len(added) == 0 && len(removed) == 0 {
		return result, nil
	}
	var uuids []string
	for _, u := range current {
		if !slices.ContainsFunc(removed, func(r domain.User) bool { return r.ID == u.ID }) {
			uuids = append(uuids, u.ID)
		}
	}
	for _, u := range added {
		uuids = append(uuids, u.ID)
	}
	result.Result = domain.OutcomeWouldUpdate
	result.Requests = []domain.Request{p.client.reviewersRequest(workspace, slug, id, uuids)}
	return result, nil
}

// UnblockRequests plans removing the token's user's change request on pull request id of workspace/slug when rule B
// holds. The author has pushed when the head commit differs from the one at the change request, taken from the
// activity log.
func (p *Provider) UnblockRequests(ctx context.Context, workspace, slug, id string) (domain.UnblockResult, error) {
	me, err := p.client.currentUser(ctx)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	pr, err := p.client.pullRequest(ctx, workspace, slug, id)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	if state := mapState(pr.State); state != domain.PullRequestOpen {
		return domain.UnblockResult{}, domain.Errorf(domain.CodeUsage, "pull request %s is %s; only open pull requests can be unblocked", id, state)
	}
	result := domain.UnblockResult{Repo: host + "/" + pr.Destination.Repository.FullName, ID: strconv.Itoa(pr.ID),
		Result: domain.OutcomeNotBlocked, Requests: []domain.Request{}}
	if reviewStatusOf(pr.Participants, me.UUID) != domain.ReviewChangesRequested {
		return result, nil
	}
	activity, err := p.client.activity(ctx, workspace, slug, id)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	comments, err := p.client.comments(ctx, workspace, slug, id)
	if err != nil {
		return domain.UnblockResult{}, err
	}

	requestedAt, pushed := commitsAfterRequest(activity, me.UUID, pr.Source.Commit.Hash)
	conditions := domain.CheckUnblock(mapThreads(comments), me.UUID, requestedAt, pushed)
	result.Conditions = &conditions
	if !conditions.Met() {
		result.Result = domain.OutcomeConditionsNotMet
		return result, nil
	}
	result.Result = domain.OutcomeWouldUnblock
	result.Requests = []domain.Request{p.client.removeChangeRequestRequest(workspace, slug, id)}
	return result, nil
}

// users looks up each user: "@me" is the token's user, anything else an account UUID or an Atlassian account ID.
func (p *Provider) users(ctx context.Context, ids []string) ([]domain.User, error) {
	users := make([]domain.User, 0, len(ids))
	for _, id := range ids {
		var user apiUser
		var err error
		switch {
		case id == "@me":
			user, err = p.client.currentUser(ctx)
		case accountUUID.MatchString(id) || accountID.MatchString(id):
			user, err = p.client.user(ctx, id)
			if domain.HasCode(err, domain.CodeNotFound) {
				return nil, domain.Errorf(domain.CodeNotFound, "Bitbucket user %q not found", id)
			}
		default:
			return nil, domain.Errorf(domain.CodeUsage, "a Bitbucket user is @me, an account UUID such as {0a1b2c3d-…} or an Atlassian account ID, not %q", id)
		}
		if err != nil {
			return nil, err
		}
		users = append(users, mapUser(user))
	}
	return users, nil
}

// Send sends requests in order.
func (p *Provider) Send(ctx context.Context, requests []domain.Request) error {
	return p.client.http.Send(ctx, requests)
}

// CommentRequest plans posting comment on pull request id of workspace/slug.
func (p *Provider) CommentRequest(ctx context.Context, workspace, slug, id string, comment domain.NewComment) (domain.Request, error) {
	if _, err := p.client.pullRequest(ctx, workspace, slug, id); err != nil {
		return domain.Request{}, err
	}
	if comment.Location != nil {
		diff, err := p.client.diff(ctx, workspace, slug, id)
		if err != nil {
			return domain.Request{}, err
		}
		if err := domain.CheckDiffLines(domain.ParseGitDiff(diff), *comment.Location); err != nil {
			return domain.Request{}, err
		}
	}
	if comment.ReplyTo != "" {
		if _, err := p.client.comment(ctx, workspace, slug, id, comment.ReplyTo); err != nil {
			if domain.HasCode(err, domain.CodeNotFound) {
				return domain.Request{}, domain.Errorf(domain.CodeNotFound, "comment %s not found in pull request %s", comment.ReplyTo, id)
			}
			return domain.Request{}, err
		}
	}
	return p.client.commentRequest(workspace, slug, id, comment), nil
}

// PostComment sends a request from CommentRequest and returns the created comment.
func (p *Provider) PostComment(ctx context.Context, request domain.Request) (domain.Comment, error) {
	var created apiComment
	if _, err := p.client.http.Do(ctx, request.Method, request.URL, request.Body, &created); err != nil {
		return domain.Comment{}, err
	}
	return mapComment(created), nil
}

// reviewerUUID resolves "@me" to the token's account UUID and checks that anything else is an account UUID; no
// reviewer gives "".
func (p *Provider) reviewerUUID(ctx context.Context, user string) (string, error) {
	if user == "" {
		return "", nil
	}
	if user == "@me" {
		me, err := p.client.currentUser(ctx)
		return me.UUID, err
	}
	if !accountUUID.MatchString(user) {
		return "", domain.Errorf(domain.CodeUsage, "a Bitbucket user is @me or an account UUID such as {0a1b2c3d-…}, not %q", user)
	}
	return user, nil
}
