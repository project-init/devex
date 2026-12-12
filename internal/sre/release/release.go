package release

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/go-github/v74/github"
	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/ui"
	"github.com/project-init/gommon/pkg/githubclient"
)

// pullRequestSuffix matches the squash-merge subject ending GitHub adds, such as " (#123)".
var pullRequestSuffix = regexp.MustCompile(`\(#(\d+)\)\s*$`)

// releaseBaseBranch is the branch whose fetched tip is tagged and listed.
const releaseBaseBranch = "main"

const (
	releaseTitleMaxRunes = 72
	shortSHALen          = 7
)

// pullRequestSummary is a minimal PR record for release preview output.
type pullRequestSummary struct {
	Number int
	Title  string
	Author string
	URL    string
}

// releaseCommit is one first-parent commit between the previous tag and origin/main.
type releaseCommit struct {
	SHA     string
	Author  string
	Subject string
	Number  int
}

// releaseLine is one preview row. Ref is "#N" for a pull request and a short SHA otherwise.
type releaseLine struct {
	Ref      string     `json:"ref"`
	Author   string     `json:"author"`
	Title    string     `json:"title"`
	Kind     changeKind `json:"kind"`
	Breaking bool       `json:"breaking"`
}

// newReleaseLine classifies title once for the preview, the bump suggestion, and JSON.
func newReleaseLine(ref, author, title string) releaseLine {
	kind, breaking := classify(title)
	return releaseLine{Ref: ref, Author: author, Title: title, Kind: kind, Breaking: breaking}
}

type graphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type graphQLPullRequests struct {
	Data struct {
		Repository map[string]*graphQLPullRequest `json:"repository"`
	} `json:"data"`
	Errors []graphQLError `json:"errors"`
}

// graphQLError is one entry from a GraphQL errors array. Path elements are strings or indexes.
type graphQLError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Path    []any  `json:"path"`
}

type graphQLPullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Author *struct {
		Login string `json:"login"`
	} `json:"author"`
}

// createAndPushTag creates an annotated git tag on commit with message, kept verbatim so its
// Markdown headings survive, and pushes that one tag to origin on its own: GitHub fires no push
// event for a push that carries more than three tags. A failed push deletes that local tag. Otherwise the next release describes it as the
// current version and skips the number that never reached origin.
func createAndPushTag(ctx context.Context, tag, commit, message string) error {
	if err := runGit(ctx, "tag", "-a", "--cleanup=verbatim", tag, "-m", message, commit); err != nil {
		return fmt.Errorf("failed to create tag: %w", err)
	}

	if err := runGit(ctx, "push", "origin", "refs/tags/"+tag); err != nil {
		// Clean up even when Ctrl-C cancelled the push, unless origin got the tag before git died.
		cleanup := context.WithoutCancel(ctx)
		if remote, lsErr := gitOutput(cleanup, "ls-remote", "--tags", "origin", "refs/tags/"+tag); lsErr == nil && strings.TrimSpace(remote) != "" {
			return fmt.Errorf("push of %s was interrupted, but origin has the tag: %w", tag, err)
		}
		if delErr := runGit(cleanup, "tag", "-d", tag); delErr != nil {
			return fmt.Errorf("failed to push tag: %w (also failed to delete local tag: %v)", err, delErr)
		}
		return fmt.Errorf("failed to push tag: %w", err)
	}

	return nil
}

// gitOutput runs git and returns stdout. A non-zero exit includes stderr in the error.
func gitOutput(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", gitCommandError(args, err, stderr.Bytes())
	}
	return stdout.String(), nil
}

// runGit runs a git command, discarding stdout. Failures include git's stderr.
func runGit(ctx context.Context, args ...string) error {
	_, err := gitOutput(ctx, args...)
	return err
}

func gitCommandError(args []string, err error, stderr []byte) error {
	msg := strings.TrimSpace(string(stderr))
	command := strings.Join(args, " ")
	if msg == "" {
		return fmt.Errorf("git %s: %w", command, err)
	}
	return fmt.Errorf("git %s: %w: %s", command, err, msg)
}

// errReleaseCancelled is returned when the user declines or leaves the confirmation.
var errReleaseCancelled = errors.New("tag creation cancelled")

// confirmRelease asks the user to confirm creating and pushing the release tag; --yes answers.
func confirmRelease(ctx context.Context, u *ui.UI, v version) error {
	confirmed, err := u.Confirm(ctx, fmt.Sprintf("Create and push tag %s?", v))
	if errors.Is(err, ui.ErrAborted) || (err == nil && !confirmed) {
		return errReleaseCancelled
	}
	return err
}

// getActionsURL returns the origin repository's GitHub Actions tab. That tab is not a workflow
// page; the workflow page needs the run's file name, which is known only after a run is listed.
func getActionsURL(ctx context.Context) (string, error) {
	owner, repo, err := getOriginGitHubRepo(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("https://github.com/%s/%s/actions", owner, repo), nil
}

// getOriginGitHubRepo parses owner and repo name from the git origin remote URL.
func getOriginGitHubRepo(ctx context.Context) (owner, repo string, err error) {
	out, err := gitOutput(ctx, "remote", "get-url", "origin")
	if err != nil {
		return "", "", fmt.Errorf("failed to get remote URL: %w", err)
	}

	remote := strings.TrimSpace(out)
	remote = strings.TrimSuffix(remote, ".git")

	var path string
	switch {
	case strings.HasPrefix(remote, "git@github.com:"):
		path = strings.TrimPrefix(remote, "git@github.com:")
	case strings.HasPrefix(remote, "https://github.com/"):
		path = strings.TrimPrefix(remote, "https://github.com/")
	case strings.HasPrefix(remote, "http://github.com/"):
		path = strings.TrimPrefix(remote, "http://github.com/")
	default:
		return "", "", fmt.Errorf("unrecognized GitHub remote format: %s", remote)
	}

	parts := strings.SplitN(path, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid GitHub remote: %s", remote)
	}
	return parts[0], parts[1], nil
}

// requireGitHubOrigin ensures origin is a github.com remote before release steps.
func requireGitHubOrigin(ctx context.Context) error {
	if _, _, err := getOriginGitHubRepo(ctx); err != nil {
		return fmt.Errorf("GitHub origin required: %w", err)
	}
	return nil
}

// syncOrigin updates origin/main and origin's tags, then returns that tip's SHA and the local
// tags it dropped. The release tags this SHA, so a stale checkout is not what gets released.
//
// A local tag cannot say which version is out: git describe takes any tag near the tip, and
// that includes one this clone made and never pushed or one somebody moved on origin. So
// origin's tags replace the local ones (--force) and local tags origin does not have are
// dropped (--prune-tags). --prune-tags prunes only the refspecs the fetch asks for, so this
// passes none and lets the remote's configured branches decide; naming "main" here would keep
// the stale tags.
func syncOrigin(ctx context.Context) (tip string, dropped []string, err error) {
	before, err := localTags(ctx)
	if err != nil {
		return "", nil, err
	}
	if err := runGit(ctx, "fetch", "--prune", "--prune-tags", "--tags", "--force", "origin"); err != nil {
		return "", nil, fmt.Errorf("failed to fetch origin: %w", err)
	}
	out, err := gitOutput(ctx, "rev-parse", "origin/"+releaseBaseBranch)
	if err != nil {
		return "", nil, fmt.Errorf("failed to resolve origin/%s: %w", releaseBaseBranch, err)
	}
	tip = strings.TrimSpace(out)
	if tip == "" {
		return "", nil, fmt.Errorf("origin/%s resolved to an empty revision", releaseBaseBranch)
	}
	after, err := localTags(ctx)
	if err != nil {
		return "", nil, err
	}
	return tip, missingTags(before, after), nil
}

// localTags lists this repository's tag names.
func localTags(ctx context.Context) ([]string, error) {
	out, err := gitOutput(ctx, "tag", "--list")
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	return strings.Fields(out), nil
}

// missingTags returns the names in before that after no longer has, keeping their order.
func missingTags(before, after []string) []string {
	kept := make(map[string]struct{}, len(after))
	for _, name := range after {
		kept[name] = struct{}{}
	}
	missing := make([]string, 0, len(before))
	for _, name := range before {
		if _, ok := kept[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing
}

// commitsSince lists first-parent commits reachable from tip and not from baseline, newest
// first. An empty baseline lists the full first-parent history of tip. A dir limits the list to
// commits that change something under it, compared with their first parent.
func commitsSince(ctx context.Context, baseline, tip, dir string) ([]releaseCommit, error) {
	args := []string{"log", "--first-parent", "-z", "--pretty=tformat:%H%x1f%an%x1f%s"}
	if baseline != "" {
		args = append(args, baseline+".."+tip)
	} else {
		args = append(args, tip)
	}
	if dir != "" {
		args = append(args, "--", dir)
	}
	out, err := gitOutput(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("list commits: %w", err)
	}
	return parseCommitLog(out)
}

func parseCommitLog(out string) ([]releaseCommit, error) {
	out = strings.TrimRight(out, "\x00")
	if out == "" {
		return nil, nil
	}
	records := strings.Split(out, "\x00")
	commits := make([]releaseCommit, 0, len(records))
	for _, rec := range records {
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 3)
		if len(parts) != 3 || parts[0] == "" {
			return nil, fmt.Errorf("unexpected git log record %q", rec)
		}
		commit := releaseCommit{SHA: parts[0], Author: parts[1], Subject: parts[2]}
		if n, ok := parsePullRequestNumber(commit.Subject); ok {
			commit.Number = n
		}
		commits = append(commits, commit)
	}
	return commits, nil
}

// parsePullRequestNumber reads a squash-merge subject suffix such as "(#123)".
func parsePullRequestNumber(subject string) (int, bool) {
	match := pullRequestSuffix.FindStringSubmatch(subject)
	if match == nil {
		return 0, false
	}
	n, err := strconv.Atoi(match[1])
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// releaseCommitLines lists the commits on origin/main since baseline (or all of them), with
// pull request titles and authors loaded in one GitHub request.
func releaseCommitLines(ctx context.Context, token, tip, baseline string) ([]releaseLine, error) {
	commits, err := commitsSince(ctx, baseline, tip, "")
	if err != nil {
		return nil, err
	}
	return loadReleaseLines(ctx, token, commits)
}

// printReleaseLines shows the release's commits grouped into features, fixes, and other changes.
func printReleaseLines(u *ui.UI, baseline string, lines []releaseLine) {
	heading := fmt.Sprintf("Commits on %s (all history)", releaseBaseBranch)
	if baseline != "" {
		heading = fmt.Sprintf("Commits on %s since %s", releaseBaseBranch, baseline)
	}
	printGroupedLines(u, heading, lines)
}

// lineGroups orders and names the kinds in the preview and in a module's tag message.
var lineGroups = []struct {
	kind  changeKind
	title string
}{{kindFeature, "Features"}, {kindFix, "Fixes"}, {kindOther, "Other changes"}}

// printGroupedLines prints heading with the line count, then lines grouped by kind.
func printGroupedLines(u *ui.UI, heading string, lines []releaseLine) {
	u.Printf("%s (%d)\n", u.Heading(heading), len(lines))
	if len(lines) == 0 {
		u.Printf("  (none)\n")
		return
	}
	groups := map[changeKind][][]string{}
	for _, line := range lines {
		title := truncateRunes(line.Title, releaseTitleMaxRunes)
		if line.Breaking {
			title = u.Bad("BREAKING") + " " + title
		}
		groups[line.Kind] = append(groups[line.Kind], []string{line.Ref, line.Author, title})
	}
	for _, group := range lineGroups {
		rows := groups[group.kind]
		if len(rows) == 0 {
			continue
		}
		u.Printf("\n%s (%d)\n", u.Heading(group.title), len(rows))
		u.Table([]string{"Ref", "Author", "Title"}, rows)
	}
}

func loadReleaseLines(ctx context.Context, token string, commits []releaseCommit) ([]releaseLine, error) {
	prs, err := loadPullRequests(ctx, token, commits)
	if err != nil {
		return nil, err
	}
	return releaseLines(commits, prs), nil
}

// loadPullRequests loads the pull requests commits name, in one GitHub request. No numbers
// means no request.
func loadPullRequests(ctx context.Context, token string, commits []releaseCommit) (map[int]pullRequestSummary, error) {
	numbers := pullRequestNumbers(commits)
	if len(numbers) == 0 {
		return nil, nil
	}
	owner, repo, err := getOriginGitHubRepo(ctx)
	if err != nil {
		return nil, err
	}
	client, err := githubclient.New(token, "")
	if err != nil {
		return nil, err
	}
	return fetchPullRequestSummaries(ctx, client, owner, repo, numbers)
}

func pullRequestNumbers(commits []releaseCommit) []int {
	numbers := make([]int, 0)
	for _, commit := range commits {
		if commit.Number > 0 {
			numbers = append(numbers, commit.Number)
		}
	}
	return numbers
}

func releaseLines(commits []releaseCommit, prs map[int]pullRequestSummary) []releaseLine {
	lines := make([]releaseLine, 0, len(commits))
	for _, commit := range commits {
		if commit.Number == 0 {
			lines = append(lines, newReleaseLine(shortSHA(commit.SHA), commit.Author, commit.Subject))
			continue
		}
		pr, ok := prs[commit.Number]
		if !ok {
			lines = append(lines, newReleaseLine(fmt.Sprintf("#%d", commit.Number), commit.Author, commit.Subject))
			continue
		}
		lines = append(lines, newReleaseLine(fmt.Sprintf("#%d", pr.Number), pr.Author, pr.Title))
	}
	return lines
}

func shortSHA(sha string) string {
	if len(sha) <= shortSHALen {
		return sha
	}
	return sha[:shortSHALen]
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(r[:maxRunes-1]) + "…"
}

func githubAuthError(err error) error {
	if errors.Is(err, githubclient.ErrAuthUnavailable) {
		return exitcode.Newf(exitcode.Auth, "GitHub auth required (run `gh auth login` or set GITHUB_TOKEN)")
	}
	return err
}

// fetchPullRequestSummaries loads titles and authors for numbers in one GraphQL request.
// No numbers means no request. A null pull request is omitted so the caller can keep the git commit.
func fetchPullRequestSummaries(ctx context.Context, client *github.Client, owner, repo string, numbers []int) (map[int]pullRequestSummary, error) {
	query, ok := pullRequestQuery(numbers)
	if !ok {
		return map[int]pullRequestSummary{}, nil
	}

	req, err := client.NewRequest("POST", "graphql", graphQLRequest{
		Query: query,
		Variables: map[string]any{
			"owner": owner,
			"name":  repo,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("fetch pull requests: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	var payload graphQLPullRequests
	if _, err := client.Do(ctx, req, &payload); err != nil {
		return nil, fmt.Errorf("fetch pull requests: %w", err)
	}
	if payload.Data.Repository == nil {
		return nil, graphQLFailure(payload.Errors, "github graphql returned no repository")
	}
	if msgs := fatalGraphQLErrors(payload.Errors); len(msgs) > 0 {
		return nil, fmt.Errorf("fetch pull requests: %s", strings.Join(msgs, "; "))
	}

	found := make(map[int]pullRequestSummary)
	for _, node := range payload.Data.Repository {
		if node == nil || node.Number <= 0 {
			continue
		}
		author := ""
		if node.Author != nil {
			author = node.Author.Login
		}
		found[node.Number] = pullRequestSummary{
			Number: node.Number,
			Title:  node.Title,
			Author: author,
			URL:    node.URL,
		}
	}
	return found, nil
}

// fatalGraphQLErrors keeps errors that are not a single missing pull request.
// GitHub returns HTTP 200 with the alias set to null and a NOT_FOUND error when a
// subject suffix is not a pull request in this repository. Those commits stay in the list.
func fatalGraphQLErrors(errs []graphQLError) []string {
	msgs := make([]string, 0)
	for _, e := range errs {
		if e.missingPullRequest() {
			continue
		}
		if e.Message != "" {
			msgs = append(msgs, e.Message)
			continue
		}
		msgs = append(msgs, "github graphql error")
	}
	return msgs
}

func graphQLFailure(errs []graphQLError, fallback string) error {
	if msgs := fatalGraphQLErrors(errs); len(msgs) > 0 {
		return fmt.Errorf("fetch pull requests: %s", strings.Join(msgs, "; "))
	}
	return fmt.Errorf("fetch pull requests: %s", fallback)
}

// missingPullRequest reports a NOT_FOUND aimed at one pullRequest alias.
// A missing repository has a shorter path and must still fail the preview.
func (e graphQLError) missingPullRequest() bool {
	if len(e.Path) < 2 {
		return false
	}
	head, ok := e.Path[0].(string)
	if !ok || head != "repository" {
		return false
	}
	if strings.EqualFold(e.Type, "NOT_FOUND") {
		return true
	}
	return strings.Contains(e.Message, "Could not resolve to a PullRequest")
}

// pullRequestQuery builds one GraphQL query for the distinct positive PR numbers.
func pullRequestQuery(numbers []int) (string, bool) {
	seen := make(map[int]struct{}, len(numbers))
	var b strings.Builder
	b.WriteString("query ($owner: String!, $name: String!) {\n")
	b.WriteString("  repository(owner: $owner, name: $name) {\n")
	wrote := false
	for _, n := range numbers {
		if n <= 0 {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		fmt.Fprintf(&b, "    pr%d: pullRequest(number: %d) { number title url author { login } }\n", n, n)
		wrote = true
	}
	if !wrote {
		return "", false
	}
	b.WriteString("  }\n}\n")
	return b.String(), true
}
