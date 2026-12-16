package domain

import "time"

// User is a person on a platform (spec §4.2).
type User struct {
	ID          string  `json:"id"`
	Username    *string `json:"username"`
	DisplayName string  `json:"display_name"`
}

// ReviewStatus is a reviewer's current verdict.
type ReviewStatus string

const (
	ReviewApproved         ReviewStatus = "approved"
	ReviewChangesRequested ReviewStatus = "changes_requested"
	ReviewNone             ReviewStatus = "none"
)

// Reviewer is a requested reviewer, or anyone who approved or requested changes.
type Reviewer struct {
	User   User         `json:"user"`
	Status ReviewStatus `json:"status"`
}

// Comment is one comment in a thread; Body is Markdown.
type Comment struct {
	ID        string  `json:"id"`
	Author    User    `json:"author"`
	Body      string  `json:"body"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
	URL       *string `json:"url"`
}

type ThreadKind string

const (
	ThreadInline  ThreadKind = "inline"
	ThreadGeneral ThreadKind = "general"
)

// Thread is a comment with its replies, oldest first. Resolved and Outdated are nil when the platform has no value.
type Thread struct {
	ID       string     `json:"id"`
	Kind     ThreadKind `json:"kind"`
	Resolved *bool      `json:"resolved"`
	Outdated *bool      `json:"outdated"`
	Location *Location  `json:"location"`
	Comments []Comment  `json:"comments"`
}

// Side is the version of a file a location refers to: new is the PR's source, old its target.
type Side string

const (
	SideNew Side = "new"
	SideOld Side = "old"
)

// Location is where an inline thread is anchored; Line is the last line of the range.
type Location struct {
	Path      string `json:"path"`
	Side      Side   `json:"side"`
	Line      *int   `json:"line"`
	StartLine *int   `json:"start_line"`
}

type PullRequestState string

const (
	PullRequestOpen   PullRequestState = "open"
	PullRequestMerged PullRequestState = "merged"
	PullRequestClosed PullRequestState = "closed"
)

// PullRequestSummary is a pull request without its description, reviewers and threads.
type PullRequestSummary struct {
	Repo         string           `json:"repo"` // host/owner/repo with the platform's own host
	ID           string           `json:"id"`
	URL          string           `json:"url"`
	Title        string           `json:"title"`
	State        PullRequestState `json:"state"`
	Draft        bool             `json:"draft"`
	Author       User             `json:"author"`
	SourceBranch string           `json:"source_branch"`
	TargetBranch string           `json:"target_branch"`
	HeadCommit   string           `json:"head_commit"`
	CreatedAt    string           `json:"created_at"`
	UpdatedAt    string           `json:"updated_at"`
}

// PullRequest is a pull request with its reviewers and comment threads.
type PullRequest struct {
	PullRequestSummary
	Description string     `json:"description"`
	Reviewers   []Reviewer `json:"reviewers"`
	Threads     []Thread   `json:"threads"`
}

// Request is an HTTP request a write command sends, or would send in a dry run.
type Request struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Body   any    `json:"body"`
}

// DryRun lists the requests a write command would send.
type DryRun struct {
	DryRun   bool      `json:"dry_run"`
	Requests []Request `json:"requests"`
}

// NewComment is a comment to post: inline when Location is set, a reply to comment ReplyTo when that is set,
// otherwise general. Body is Markdown.
type NewComment struct {
	Body     string
	Location *Location
	ReplyTo  string
}

// ApproveOutcome is what pr approve did.
type ApproveOutcome string

const (
	OutcomeApproved        ApproveOutcome = "approved"
	OutcomeWouldApprove    ApproveOutcome = "would_approve"
	OutcomeAlreadyApproved ApproveOutcome = "already_approved"
)

// ApproveResult is the result of pr approve. Requests is filled only for would_approve.
type ApproveResult struct {
	Repo     string         `json:"repo"`
	ID       string         `json:"id"`
	Result   ApproveOutcome `json:"result"`
	Requests []Request      `json:"requests"`
}

// ReviewersOutcome is what pr reviewers did when changing reviewers.
type ReviewersOutcome string

const (
	OutcomeUpdated     ReviewersOutcome = "updated"
	OutcomeWouldUpdate ReviewersOutcome = "would_update"
	OutcomeUnchanged   ReviewersOutcome = "unchanged"
)

// ReviewersResult is the result of changing reviewers with pr reviewers. Added and Removed hold only the users the
// change affects; Requests is filled only for would_update.
type ReviewersResult struct {
	Repo     string           `json:"repo"`
	ID       string           `json:"id"`
	Result   ReviewersOutcome `json:"result"`
	Added    []User           `json:"added"`
	Removed  []User           `json:"removed"`
	Requests []Request        `json:"requests"`
}

// UnblockOutcome is what pr unblock did.
type UnblockOutcome string

const (
	OutcomeUnblocked        UnblockOutcome = "unblocked"
	OutcomeWouldUnblock     UnblockOutcome = "would_unblock"
	OutcomeConditionsNotMet UnblockOutcome = "conditions_not_met"
	OutcomeNotBlocked       UnblockOutcome = "not_blocked"
)

// ThreadsCondition is rule B's first condition: every resolvable thread I started is resolved.
type ThreadsCondition struct {
	Met                 bool     `json:"met"`
	UnresolvedThreadIDs []string `json:"unresolved_thread_ids"`
}

// CommitsCondition is rule B's second condition: the author pushed since my latest change request, made at
// RequestedAt (nil when the platform doesn't report it).
type CommitsCondition struct {
	Met         bool    `json:"met"`
	RequestedAt *string `json:"requested_at"`
}

// UnblockConditions are the conditions of rule B (spec §5.6).
type UnblockConditions struct {
	ThreadsResolved     ThreadsCondition `json:"threads_resolved"`
	CommitsAfterRequest CommitsCondition `json:"commits_after_request"`
}

// Met reports whether both conditions hold.
func (c UnblockConditions) Met() bool {
	return c.ThreadsResolved.Met && c.CommitsAfterRequest.Met
}

// UnblockResult is the result of pr unblock. Conditions is nil for not_blocked; Requests is filled only for
// would_unblock.
type UnblockResult struct {
	Repo       string             `json:"repo"`
	ID         string             `json:"id"`
	Result     UnblockOutcome     `json:"result"`
	Conditions *UnblockConditions `json:"conditions"`
	Requests   []Request          `json:"requests"`
}

// FormatTime formats t as a UTC RFC 3339 timestamp with second precision.
func FormatTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}
