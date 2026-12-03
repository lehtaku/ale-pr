package cli

import (
	"encoding/json"
	"fmt"
	"io"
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
	pr.AddCommand(newPRApproveCommand(flags), newPRListCommand(flags), newPRShowCommand(flags))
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
		var b strings.Builder
		fmt.Fprintf(&b, "Would approve %s by sending:\n", target)
		for _, r := range result.Requests {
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
	_, err := fmt.Fprintf(w, "Approved %s.\n", target)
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
