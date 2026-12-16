// Package providers defines the Git hosting interface and builds adapters by name.
package providers

import (
	"context"

	"github.com/lehtaku/ale-pr/internal/domain"
)

// PrProvider is a Git hosting platform. It gains methods as commands need them.
type PrProvider interface {
	CurrentUser(ctx context.Context) (domain.User, error)
	// PullRequest returns pull request id of owner/repo with its reviewers and comment threads.
	PullRequest(ctx context.Context, owner, repo, id string) (domain.PullRequest, error)
	// PullRequests returns at most limit open pull requests of owner/repo, most recently updated first. A non-empty
	// reviewer ("@me" or a platform user ID) keeps those the user is asked to review or has reviewed; unapproved also
	// drops those the reviewer has approved.
	PullRequests(ctx context.Context, owner, repo, reviewer string, unapproved bool, limit int) ([]domain.PullRequestSummary, error)
	// PullRequestsIn returns open pull requests, at most limit per repository, across the owner's repositories whose
	// names match repoPattern (see domain.MatchName). Failures in single repositories come back as error items.
	PullRequestsIn(ctx context.Context, owner, repoPattern, reviewer string, unapproved bool, limit int) ([]domain.PullRequestSummary, []domain.ErrorItem, error)
	// ApprovalRequests plans approving open pull request id of owner/repo as the token's user: would_approve with the
	// requests to send, or already_approved with none. It sends nothing.
	ApprovalRequests(ctx context.Context, owner, repo, id string) (domain.ApproveResult, error)
	// ReviewerRequests plans requesting reviews from add and withdrawing those of remove on open pull request id of
	// owner/repo. Users are "@me" or platform user IDs; it looks each one up and sends nothing. Users already
	// requested are left out of the additions and users not requested out of the removals.
	ReviewerRequests(ctx context.Context, owner, repo, id string, add, remove []string) (domain.ReviewersResult, error)
	// UnblockRequests plans clearing the token's user's change request on open pull request id of owner/repo when
	// rule B holds (see domain.CheckUnblock): would_unblock with the requests to send, conditions_not_met or
	// not_blocked with none. It sends nothing.
	UnblockRequests(ctx context.Context, owner, repo, id string) (domain.UnblockResult, error)
	// Send sends requests that a planning method returned, in order.
	Send(ctx context.Context, requests []domain.Request) error
	// CommentRequest plans posting comment on pull request id of owner/repo. It checks that the pull request exists,
	// that an inline comment's lines are in the diff and that a reply's comment is in the pull request; it sends
	// nothing.
	CommentRequest(ctx context.Context, owner, repo, id string, comment domain.NewComment) (domain.Request, error)
	// PostComment sends a request that CommentRequest returned and returns the created comment.
	PostComment(ctx context.Context, request domain.Request) (domain.Comment, error)
}
