package services

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/lehtaku/ale-pr/internal/config"
	"github.com/lehtaku/ale-pr/internal/credentials"
	"github.com/lehtaku/ale-pr/internal/domain"
	"github.com/lehtaku/ale-pr/internal/providers"
)

// ShowPullRequest returns pull request id of repo (host/owner/repo), using the named profile or the one matching repo.
func ShowPullRequest(ctx context.Context, cfg *config.Config, profileName, repo, id string) (domain.PullRequest, error) {
	number, err := pullRequestNumber(id)
	if err != nil {
		return domain.PullRequest{}, err
	}
	provider, err := providerFor(cfg, profileName, repo)
	if err != nil {
		return domain.PullRequest{}, err
	}
	segments := strings.Split(repo, "/")
	return provider.PullRequest(ctx, segments[1], segments[2], number)
}

// ApprovePullRequest approves pull request id of repo (host/owner/repo) as the token's user; with dryRun it only
// reports the requests it would send. A pull request the user has already approved is left as it is.
func ApprovePullRequest(ctx context.Context, cfg *config.Config, profileName, repo, id string, dryRun bool) (domain.ApproveResult, error) {
	number, err := pullRequestNumber(id)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	provider, err := providerFor(cfg, profileName, repo)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	segments := strings.Split(repo, "/")
	result, err := provider.ApprovalRequests(ctx, segments[1], segments[2], number)
	if err != nil || result.Result != domain.OutcomeWouldApprove || dryRun {
		return result, err
	}
	if err := provider.Send(ctx, result.Requests); err != nil {
		return domain.ApproveResult{}, err
	}
	result.Result = domain.OutcomeApproved
	result.Requests = []domain.Request{}
	return result, nil
}

// UnblockPullRequest clears the token's user's change request on pull request id of repo (host/owner/repo) when rule B
// holds; with dryRun it only reports the requests it would send.
func UnblockPullRequest(ctx context.Context, cfg *config.Config, profileName, repo, id string, dryRun bool) (domain.UnblockResult, error) {
	number, err := pullRequestNumber(id)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	provider, err := providerFor(cfg, profileName, repo)
	if err != nil {
		return domain.UnblockResult{}, err
	}
	segments := strings.Split(repo, "/")
	result, err := provider.UnblockRequests(ctx, segments[1], segments[2], number)
	if err != nil || result.Result != domain.OutcomeWouldUnblock || dryRun {
		return result, err
	}
	if err := provider.Send(ctx, result.Requests); err != nil {
		return domain.UnblockResult{}, err
	}
	result.Result = domain.OutcomeUnblocked
	result.Requests = []domain.Request{}
	return result, nil
}

// ReviewerList is the result of ListReviewers.
type ReviewerList struct {
	Repo      string            `json:"repo"`
	ID        string            `json:"id"`
	Reviewers []domain.Reviewer `json:"reviewers"`
}

// ListReviewers returns the reviewers of pull request id of repo (host/owner/repo), as ShowPullRequest maps them.
func ListReviewers(ctx context.Context, cfg *config.Config, profileName, repo, id string) (ReviewerList, error) {
	pr, err := ShowPullRequest(ctx, cfg, profileName, repo, id)
	if err != nil {
		return ReviewerList{}, err
	}
	return ReviewerList{Repo: pr.Repo, ID: pr.ID, Reviewers: pr.Reviewers}, nil
}

// ChangeReviewers requests reviews from add and withdraws those of remove on pull request id of repo
// (host/owner/repo); with dryRun it only reports the requests it would send.
func ChangeReviewers(ctx context.Context, cfg *config.Config, profileName, repo, id string, add, remove []string, dryRun bool) (domain.ReviewersResult, error) {
	number, err := pullRequestNumber(id)
	if err != nil {
		return domain.ReviewersResult{}, err
	}
	if len(add)+len(remove) == 0 || slices.Contains(add, "") || slices.Contains(remove, "") {
		return domain.ReviewersResult{}, domain.Errorf(domain.CodeUsage, "--add and --remove don't take empty users")
	}
	provider, err := providerFor(cfg, profileName, repo)
	if err != nil {
		return domain.ReviewersResult{}, err
	}
	segments := strings.Split(repo, "/")
	result, err := provider.ReviewerRequests(ctx, segments[1], segments[2], number, add, remove)
	if err != nil || result.Result != domain.OutcomeWouldUpdate || dryRun {
		return result, err
	}
	if err := provider.Send(ctx, result.Requests); err != nil {
		return domain.ReviewersResult{}, err
	}
	result.Result = domain.OutcomeUpdated
	result.Requests = []domain.Request{}
	return result, nil
}

// CommentOnPullRequest posts comment on pull request id of repo (host/owner/repo) and returns the created comment;
// with dryRun it only returns the request it would send.
func CommentOnPullRequest(ctx context.Context, cfg *config.Config, profileName, repo, id string, comment domain.NewComment, dryRun bool) (domain.Comment, []domain.Request, error) {
	number, err := pullRequestNumber(id)
	if err != nil {
		return domain.Comment{}, nil, err
	}
	comment, err = checkComment(comment)
	if err != nil {
		return domain.Comment{}, nil, err
	}
	provider, err := providerFor(cfg, profileName, repo)
	if err != nil {
		return domain.Comment{}, nil, err
	}
	segments := strings.Split(repo, "/")
	request, err := provider.CommentRequest(ctx, segments[1], segments[2], number, comment)
	if err != nil {
		return domain.Comment{}, nil, err
	}
	if dryRun {
		return domain.Comment{}, []domain.Request{request}, nil
	}
	created, err := provider.PostComment(ctx, request)
	return created, nil, err
}

// checkComment checks the body and target of comment and returns it with its reply ID normalized and a one-line
// range reduced to its line.
func checkComment(comment domain.NewComment) (domain.NewComment, error) {
	if strings.TrimSpace(comment.Body) == "" {
		return comment, domain.Errorf(domain.CodeUsage, "the comment body is empty")
	}
	if comment.ReplyTo != "" {
		if comment.Location != nil {
			return comment, domain.Errorf(domain.CodeUsage, "--reply-to can't be combined with --file")
		}
		id, err := strconv.ParseInt(comment.ReplyTo, 10, 64)
		if err != nil || id < 1 {
			return comment, domain.Errorf(domain.CodeUsage, "%q is not a comment ID", comment.ReplyTo)
		}
		comment.ReplyTo = strconv.FormatInt(id, 10)
	}
	loc := comment.Location
	if loc == nil {
		return comment, nil
	}
	if loc.Path == "" {
		return comment, domain.Errorf(domain.CodeUsage, "--file is empty")
	}
	if loc.Side != domain.SideNew && loc.Side != domain.SideOld {
		return comment, domain.Errorf(domain.CodeUsage, "--side must be new or old, not %q", loc.Side)
	}
	if loc.Line == nil || *loc.Line < 1 {
		return comment, domain.Errorf(domain.CodeUsage, "--line must be at least 1")
	}
	if loc.StartLine != nil {
		if *loc.StartLine < 1 || *loc.StartLine > *loc.Line {
			return comment, domain.Errorf(domain.CodeUsage, "--start-line must be between 1 and --line")
		}
		if *loc.StartLine == *loc.Line {
			single := *loc
			single.StartLine = nil
			comment.Location = &single
		}
	}
	return comment, nil
}

// pullRequestNumber checks that id is a positive number and returns it without leading zeros or signs.
func pullRequestNumber(id string) (string, error) {
	number, err := strconv.Atoi(id)
	if err != nil || number < 1 {
		return "", domain.Errorf(domain.CodeUsage, "%q is not a pull request number", id)
	}
	return strconv.Itoa(number), nil
}

// PullRequestList is the result of ListPullRequests; Errors lists failures that didn't stop the listing.
type PullRequestList struct {
	PullRequests []domain.PullRequestSummary `json:"pull_requests"`
	Errors       []domain.ErrorItem          `json:"errors"`
}

// ListPullRequests returns at most limit open pull requests of repo (host/owner/repo), most recently updated first,
// optionally only those a reviewer is involved in and, with unapproved, hasn't approved.
func ListPullRequests(ctx context.Context, cfg *config.Config, profileName, repo, reviewer string, unapproved bool, limit int) (PullRequestList, error) {
	if err := checkListOptions(reviewer, unapproved, limit); err != nil {
		return PullRequestList{}, err
	}
	provider, err := providerFor(cfg, profileName, repo)
	if err != nil {
		return PullRequestList{}, err
	}
	segments := strings.Split(repo, "/")
	prs, err := provider.PullRequests(ctx, segments[1], segments[2], reviewer, unapproved, limit)
	if err != nil {
		return PullRequestList{}, err
	}
	return PullRequestList{PullRequests: prs, Errors: []domain.ErrorItem{}}, nil
}

// ListAllPullRequests returns at most limit open pull requests, most recently updated first, across every repository
// the profiles' match patterns cover, optionally only those a reviewer is involved in and, with unapproved, hasn't
// approved. A failing profile, pattern or repository is listed in Errors and doesn't stop the others.
func ListAllPullRequests(ctx context.Context, profiles []*config.Profile, reviewer string, unapproved bool, limit int) (PullRequestList, error) {
	if err := checkListOptions(reviewer, unapproved, limit); err != nil {
		return PullRequestList{}, err
	}
	list := PullRequestList{PullRequests: []domain.PullRequestSummary{}, Errors: []domain.ErrorItem{}}
	seen := map[string]bool{}
	for _, profile := range profiles {
		token, err := credentials.Resolve(profile.Token)
		if err != nil {
			list.Errors = append(list.Errors, domain.NewErrorItem(profile.Name, err))
			continue
		}
		provider, err := providers.New(profile.Provider, profile.BaseURL, token)
		if err != nil {
			list.Errors = append(list.Errors, domain.NewErrorItem(profile.Name, err))
			continue
		}
		for _, pattern := range profile.Match {
			segments := strings.Split(pattern, "/")
			if domain.IsPattern(segments[1]) {
				list.Errors = append(list.Errors, domain.NewErrorItem(pattern,
					domain.Errorf(domain.CodeUsage, "--all-repos can't list repositories of an owner pattern: %s", pattern)))
				continue
			}
			prs, items, err := provider.PullRequestsIn(ctx, segments[1], segments[2], reviewer, unapproved, limit)
			if err != nil {
				list.Errors = append(list.Errors, domain.NewErrorItem(pattern, err))
				continue
			}
			list.Errors = append(list.Errors, items...)
			for _, pr := range prs {
				if key := pr.Repo + "#" + pr.ID; !seen[key] {
					seen[key] = true
					list.PullRequests = append(list.PullRequests, pr)
				}
			}
		}
	}
	slices.SortStableFunc(list.PullRequests, func(a, b domain.PullRequestSummary) int {
		return strings.Compare(b.UpdatedAt, a.UpdatedAt)
	})
	list.PullRequests = list.PullRequests[:min(len(list.PullRequests), limit)]
	return list, nil
}

func checkListOptions(reviewer string, unapproved bool, limit int) error {
	if limit < 1 {
		return domain.Errorf(domain.CodeUsage, "--limit must be at least 1")
	}
	if unapproved && reviewer == "" {
		return domain.Errorf(domain.CodeUsage, "--unapproved needs --reviewer")
	}
	return nil
}

func providerFor(cfg *config.Config, profileName, repo string) (providers.PrProvider, error) {
	profile, err := cfg.Select(profileName, repo)
	if err != nil {
		return nil, err
	}
	token, err := credentials.Resolve(profile.Token)
	if err != nil {
		return nil, err
	}
	return providers.New(profile.Provider, profile.BaseURL, token)
}
