package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/lehtaku/ale-pr/internal/config"
	"github.com/lehtaku/ale-pr/internal/domain"
	"github.com/lehtaku/ale-pr/internal/gitinfo"
	"github.com/lehtaku/ale-pr/internal/services"
)

func newPRCommand(flags *globalFlags) *cobra.Command {
	pr := &cobra.Command{Use: "pr", Short: "Work with pull requests"}
	pr.AddCommand(newPRApproveCommand(flags), newPRCommentCommand(flags), newPRListCommand(flags), newPRReviewersCommand(flags),
		newPRShowCommand(flags), newPRUnblockCommand(flags))
	return pr
}

func newPRListCommand(flags *globalFlags) *cobra.Command {
	var reviewer string
	var unapproved bool
	var limit int
	var allRepos bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List open pull requests, most recently updated first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			var list services.PullRequestList
			if allRepos {
				list, err = listAllRepos(cmd, cfg, flags, reviewer, unapproved, limit)
			} else {
				list, err = listRepo(cmd, cfg, flags, reviewer, unapproved, limit)
			}
			if err != nil {
				return err
			}

			if flags.json {
				err = writeJSON(cmd.OutOrStdout(), list)
			} else {
				err = writePullRequestList(cmd.OutOrStdout(), list.PullRequests)
				for _, item := range list.Errors {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "ale-pr: %s: %s\n", item.Scope, item.Message)
				}
			}
			if err != nil || len(list.Errors) == 0 {
				return err
			}
			return exitStatus(list.Errors[0].Code.ExitCode())
		},
	}
	cmd.Flags().StringVar(&reviewer, "reviewer", "", "only pull requests this user is asked to review or has reviewed: @me, a GitHub login or a Bitbucket account UUID")
	cmd.Flags().BoolVar(&unapproved, "unapproved", false, "with --reviewer, leave out pull requests the reviewer has approved")
	cmd.Flags().IntVar(&limit, "limit", 50, "the most pull requests to list")
	cmd.Flags().BoolVar(&allRepos, "all-repos", false, "every repository the profiles' match patterns cover (all profiles unless --profile)")
	return cmd
}

func listRepo(cmd *cobra.Command, cfg *config.Config, flags *globalFlags, reviewer string, unapproved bool, limit int) (services.PullRequestList, error) {
	repo, err := currentRepo(flags)
	if err != nil {
		return services.PullRequestList{}, err
	}
	return services.ListPullRequests(cmd.Context(), cfg, flags.profile, repo, reviewer, unapproved, limit)
}

func listAllRepos(cmd *cobra.Command, cfg *config.Config, flags *globalFlags, reviewer string, unapproved bool, limit int) (services.PullRequestList, error) {
	if flags.repo != "" {
		return services.PullRequestList{}, domain.Errorf(domain.CodeUsage, "--all-repos and --repo can't be combined")
	}
	profiles, err := selectedOrAll(cfg, flags.profile)
	if err != nil {
		return services.PullRequestList{}, err
	}
	return services.ListAllPullRequests(cmd.Context(), profiles, reviewer, unapproved, limit)
}

func newPRShowCommand(flags *globalFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Show a pull request with its reviewers and comment threads",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			repo, err := currentRepo(flags)
			if err != nil {
				return err
			}
			pr, err := services.ShowPullRequest(cmd.Context(), cfg, flags.profile, repo, args[0])
			if err != nil {
				return err
			}
			if flags.json {
				return writeJSON(cmd.OutOrStdout(), pr)
			}
			return writePullRequest(cmd.OutOrStdout(), pr)
		},
	}
}

func newPRApproveCommand(flags *globalFlags) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "approve <id>",
		Short: "Approve a pull request as yourself, replacing your change request if you made one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			repo, err := currentRepo(flags)
			if err != nil {
				return err
			}
			result, err := services.ApprovePullRequest(cmd.Context(), cfg, flags.profile, repo, args[0], dryRun)
			if err != nil {
				return err
			}
			if flags.json {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			return writeApproveResult(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the requests that would be sent and send nothing")
	return cmd
}

func newPRUnblockCommand(flags *globalFlags) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "unblock <id>",
		Short: "Clear your change request once your threads are resolved and new commits were pushed",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			repo, err := currentRepo(flags)
			if err != nil {
				return err
			}
			result, err := services.UnblockPullRequest(cmd.Context(), cfg, flags.profile, repo, args[0], dryRun)
			if err != nil {
				return err
			}
			if flags.json {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			return writeUnblockResult(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the requests that would be sent and send nothing")
	return cmd
}

func newPRReviewersCommand(flags *globalFlags) *cobra.Command {
	var add, remove []string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "reviewers <id>",
		Short: "List a pull request's reviewers, or request or withdraw reviews",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			changing := cmd.Flags().Changed("add") || cmd.Flags().Changed("remove")
			if dryRun && !changing {
				return domain.Errorf(domain.CodeUsage, "--dry-run needs --add or --remove")
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			repo, err := currentRepo(flags)
			if err != nil {
				return err
			}
			if !changing {
				list, err := services.ListReviewers(cmd.Context(), cfg, flags.profile, repo, args[0])
				if err != nil {
					return err
				}
				if flags.json {
					return writeJSON(cmd.OutOrStdout(), list)
				}
				return writeReviewerList(cmd.OutOrStdout(), list.Reviewers)
			}
			result, err := services.ChangeReviewers(cmd.Context(), cfg, flags.profile, repo, args[0], add, remove, dryRun)
			if err != nil {
				return err
			}
			if flags.json {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			return writeReviewersResult(cmd.OutOrStdout(), result)
		},
	}
	users := "@me, a GitHub login, or a Bitbucket account UUID or Atlassian account ID; repeat or separate with commas"
	cmd.Flags().StringSliceVar(&add, "add", nil, "request reviews from these users: "+users)
	cmd.Flags().StringSliceVar(&remove, "remove", nil, "withdraw the review requests of these users: "+users)
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the requests that would be sent and send nothing")
	return cmd
}

type commentFlags struct {
	body, bodyFile, file, side, replyTo string
	line, startLine                     int
	dryRun                              bool
}

func newPRCommentCommand(flags *globalFlags) *cobra.Command {
	var cf commentFlags
	cmd := &cobra.Command{
		Use:   "comment <id>",
		Short: "Comment on a pull request, on lines of its diff, or in reply to a comment",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			comment, err := newComment(cmd, cf)
			if err != nil {
				return err
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			repo, err := currentRepo(flags)
			if err != nil {
				return err
			}
			created, requests, err := services.CommentOnPullRequest(cmd.Context(), cfg, flags.profile, repo, args[0], comment, cf.dryRun)
			if err != nil {
				return err
			}
			switch {
			case cf.dryRun && flags.json:
				return writeJSON(cmd.OutOrStdout(), domain.DryRun{DryRun: true, Requests: requests})
			case cf.dryRun:
				return writeRequests(cmd.OutOrStdout(), "Would comment by sending:", requests)
			case flags.json:
				return writeJSON(cmd.OutOrStdout(), created)
			}
			return writeComment(cmd.OutOrStdout(), created)
		},
	}
	fs := cmd.Flags()
	fs.StringVar(&cf.body, "body", "", "the comment text, in Markdown")
	fs.StringVar(&cf.bodyFile, "body-file", "", "read the comment text from this file; - reads stdin")
	fs.StringVar(&cf.file, "file", "", "comment on this file's lines of the diff (needs --line)")
	fs.IntVar(&cf.line, "line", 0, "with --file, the line to comment on, or the last line of a range")
	fs.StringVar(&cf.side, "side", string(domain.SideNew), "with --file, the side of the diff --line refers to: new or old")
	fs.IntVar(&cf.startLine, "start-line", 0, "with --file, the first line of a range that ends at --line")
	fs.StringVar(&cf.replyTo, "reply-to", "", "reply in the thread of this comment ID")
	fs.BoolVar(&cf.dryRun, "dry-run", false, "print the request that would be sent and send nothing")
	return cmd
}

// newComment builds the comment from the flags, reading the text from --body or --body-file.
func newComment(cmd *cobra.Command, cf commentFlags) (domain.NewComment, error) {
	fs := cmd.Flags()
	if fs.Changed("body") == fs.Changed("body-file") {
		return domain.NewComment{}, domain.Errorf(domain.CodeUsage, "give exactly one of --body and --body-file")
	}
	if fs.Changed("reply-to") && cf.replyTo == "" {
		return domain.NewComment{}, domain.Errorf(domain.CodeUsage, "--reply-to is empty")
	}
	comment := domain.NewComment{Body: cf.body, ReplyTo: cf.replyTo}
	if fs.Changed("body-file") {
		body, err := readBodyFile(cmd.InOrStdin(), cf.bodyFile)
		if err != nil {
			return domain.NewComment{}, err
		}
		comment.Body = body
	}

	if !fs.Changed("file") {
		for _, name := range []string{"line", "side", "start-line"} {
			if fs.Changed(name) {
				return domain.NewComment{}, domain.Errorf(domain.CodeUsage, "--%s needs --file", name)
			}
		}
		return comment, nil
	}
	if !fs.Changed("line") {
		return domain.NewComment{}, domain.Errorf(domain.CodeUsage, "--file needs --line")
	}
	comment.Location = &domain.Location{Path: cf.file, Side: domain.Side(cf.side), Line: &cf.line}
	if fs.Changed("start-line") {
		comment.Location.StartLine = &cf.startLine
	}
	return comment, nil
}

// readBodyFile reads path, or stdin when path is "-".
func readBodyFile(stdin io.Reader, path string) (string, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", domain.Errorf(domain.CodeUsage, "reading --body-file: %v", err)
	}
	return string(data), nil
}

// currentRepo returns --repo, or host/owner/repo of the current directory's origin remote.
func currentRepo(flags *globalFlags) (string, error) {
	if flags.repo != "" {
		return gitinfo.ParseRepo(flags.repo)
	}
	return gitinfo.OriginRepo(".")
}

func writeApproveResult(w io.Writer, result domain.ApproveResult) error {
	target := result.Repo + "#" + result.ID
	switch result.Result {
	case domain.OutcomeAlreadyApproved:
		_, err := fmt.Fprintf(w, "Already approved %s; nothing sent.\n", target)
		return err
	case domain.OutcomeWouldApprove:
		return writeRequests(w, fmt.Sprintf("Would approve %s by sending:", target), result.Requests)
	}
	_, err := fmt.Fprintf(w, "Approved %s.\n", target)
	return err
}

func writeUnblockResult(w io.Writer, result domain.UnblockResult) error {
	target := result.Repo + "#" + result.ID
	switch result.Result {
	case domain.OutcomeNotBlocked:
		_, err := fmt.Fprintf(w, "You haven't requested changes on %s; nothing sent.\n", target)
		return err
	case domain.OutcomeWouldUnblock:
		return writeRequests(w, fmt.Sprintf("Would unblock %s by sending:", target), result.Requests)
	case domain.OutcomeConditionsNotMet:
		var b strings.Builder
		fmt.Fprintf(&b, "Not unblocking %s; nothing sent:\n", target)
		if threads := result.Conditions.ThreadsResolved; !threads.Met {
			fmt.Fprintf(&b, "  unresolved threads you started: %s\n", strings.Join(threads.UnresolvedThreadIDs, ", "))
		}
		if commits := result.Conditions.CommitsAfterRequest; !commits.Met {
			since := "your change request"
			if commits.RequestedAt != nil {
				since += " (" + *commits.RequestedAt + ")"
			}
			fmt.Fprintf(&b, "  no commits pushed since %s\n", since)
		}
		_, err := io.WriteString(w, b.String())
		return err
	}
	_, err := fmt.Fprintf(w, "Unblocked %s.\n", target)
	return err
}

func writeReviewerList(w io.Writer, reviewers []domain.Reviewer) error {
	if len(reviewers) == 0 {
		_, err := io.WriteString(w, "No reviewers.\n")
		return err
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "NAME\tSTATUS")
	for _, r := range reviewers {
		_, _ = fmt.Fprintf(table, "%s\t%s\n", r.User.DisplayName, strings.ReplaceAll(string(r.Status), "_", " "))
	}
	return table.Flush()
}

func writeReviewersResult(w io.Writer, result domain.ReviewersResult) error {
	target := result.Repo + "#" + result.ID
	switch result.Result {
	case domain.OutcomeUnchanged:
		_, err := fmt.Fprintf(w, "No reviewer changes for %s; nothing sent.\n", target)
		return err
	case domain.OutcomeWouldUpdate:
		return writeRequests(w, fmt.Sprintf("Would update the reviewers of %s by sending:", target), result.Requests)
	}
	var changes []string
	if len(result.Added) > 0 {
		changes = append(changes, "added "+displayNames(result.Added))
	}
	if len(result.Removed) > 0 {
		changes = append(changes, "removed "+displayNames(result.Removed))
	}
	_, err := fmt.Fprintf(w, "Updated the reviewers of %s: %s.\n", target, strings.Join(changes, "; "))
	return err
}

func displayNames(users []domain.User) string {
	names := make([]string, 0, len(users))
	for _, u := range users {
		names = append(names, u.DisplayName)
	}
	return strings.Join(names, ", ")
}

// writeRequests prints heading, then each request with its JSON body on one line.
func writeRequests(w io.Writer, heading string, requests []domain.Request) error {
	var b strings.Builder
	b.WriteString(heading + "\n")
	for _, r := range requests {
		fmt.Fprintf(&b, "  %s %s", r.Method, r.URL)
		if r.Body != nil {
			body, err := json.Marshal(r.Body)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " %s", body)
		}
		b.WriteString("\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeComment(w io.Writer, comment domain.Comment) error {
	if comment.URL == nil {
		_, err := fmt.Fprintf(w, "Posted comment %s.\n", comment.ID)
		return err
	}
	_, err := fmt.Fprintf(w, "Posted comment %s: %s\n", comment.ID, *comment.URL)
	return err
}

func writePullRequestList(w io.Writer, prs []domain.PullRequestSummary) error {
	if len(prs) == 0 {
		_, err := io.WriteString(w, "No open pull requests.\n")
		return err
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "REPO\tID\tTITLE\tAUTHOR\tUPDATED")
	for _, pr := range prs {
		title := pr.Title
		if pr.Draft {
			title = "[draft] " + title
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", pr.Repo, pr.ID, title, pr.Author.DisplayName, pr.UpdatedAt)
	}
	return table.Flush()
}

func writePullRequest(w io.Writer, pr domain.PullRequest) error {
	var b strings.Builder
	state := string(pr.State)
	if pr.Draft {
		state += " (draft)"
	}
	fmt.Fprintf(&b, "%s\n%s\n\n", pr.Title, pr.URL)
	fmt.Fprintf(&b, "State:      %s\n", state)
	fmt.Fprintf(&b, "Author:     %s\n", pr.Author.DisplayName)
	fmt.Fprintf(&b, "Branches:   %s -> %s\n", pr.SourceBranch, pr.TargetBranch)
	fmt.Fprintf(&b, "Reviewers:  %s\n", reviewerList(pr.Reviewers))
	if pr.Description != "" {
		fmt.Fprintf(&b, "\n%s\n", strings.TrimRight(pr.Description, "\n"))
	}
	for _, thread := range pr.Threads {
		fmt.Fprintf(&b, "\n%s\n", threadHeading(thread))
		for _, comment := range thread.Comments {
			fmt.Fprintf(&b, "  %s, %s:\n%s\n", comment.Author.DisplayName, comment.CreatedAt, indent(comment.Body, "    "))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func reviewerList(reviewers []domain.Reviewer) string {
	if len(reviewers) == 0 {
		return "none"
	}
	names := make([]string, 0, len(reviewers))
	for _, r := range reviewers {
		switch r.Status {
		case domain.ReviewApproved:
			names = append(names, r.User.DisplayName+" (approved)")
		case domain.ReviewChangesRequested:
			names = append(names, r.User.DisplayName+" (changes requested)")
		default:
			names = append(names, r.User.DisplayName)
		}
	}
	return strings.Join(names, ", ")
}

// threadHeading is e.g. "src/app.go:118-120 (new side), unresolved" or "General comment".
func threadHeading(thread domain.Thread) string {
	heading := "General comment"
	if loc := thread.Location; loc != nil {
		heading = loc.Path
		if loc.Line != nil {
			if loc.StartLine != nil && *loc.StartLine != *loc.Line {
				heading += fmt.Sprintf(":%d-%d", *loc.StartLine, *loc.Line)
			} else {
				heading += fmt.Sprintf(":%d", *loc.Line)
			}
		}
		heading += fmt.Sprintf(" (%s side)", loc.Side)
	}
	if thread.Resolved != nil {
		if *thread.Resolved {
			heading += ", resolved"
		} else {
			heading += ", unresolved"
		}
	}
	if thread.Outdated != nil && *thread.Outdated {
		heading += ", outdated"
	}
	return heading
}

func indent(text, prefix string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}
