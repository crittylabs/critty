package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"

	"github.com/crittylabs/critty/v2/internal/git"
)

type Ref struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

func ParseRef(raw string) (Ref, error) {
	u, err := url.Parse(raw)
	if err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, "github.com") && u.User == nil {
		parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
		if len(parts) == 4 && parts[2] == "pull" {
			number, err := strconv.Atoi(parts[3])
			if err == nil && number > 0 && strconv.Itoa(number) == parts[3] && validName(parts[0]) && validName(parts[1]) {
				return Ref{Owner: parts[0], Repo: parts[1], Number: number}, nil
			}
		}
	}
	return Ref{}, fmt.Errorf("expected a github.com pull request URL")
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && strings.IndexFunc(name, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.", r)
	}) == -1
}

func (r Ref) URL() string {
	return fmt.Sprintf("https://github.com/%s/%s/pull/%d", r.Owner, r.Repo, r.Number)
}

// MatchesGitRemote identifies HTTPS, SSH, and scp-style remotes for this repo.
func (r Ref) MatchesGitRemote(address string) bool {
	if !strings.Contains(address, "://") {
		host, path, ok := strings.Cut(address, ":")
		if !ok {
			return false
		}
		address = "ssh://" + host + "/" + path
	}
	u, err := url.Parse(address)
	if err != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !(u.Scheme == "https" && host == "github.com" || u.Scheme == "ssh" && (host == "github.com" || host == "ssh.github.com")) {
		return false
	}
	path := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	return strings.EqualFold(path, r.Owner+"/"+r.Repo)
}

func (r Ref) endpoint() string {
	return fmt.Sprintf("repos/%s/%s/pulls/%d", r.Owner, r.Repo, r.Number)
}

// Version identifies the diff and the GitHub account whose Viewed state it uses.
type Version struct {
	ID          string `json:"id"`
	HeadRefOID  string `json:"headRefOid"`
	BaseRefOID  string `json:"baseRefOid"`
	BaseTipOID  string `json:"baseTipOid,omitempty"`
	BaseRefName string `json:"baseRefName"`
	State       string `json:"state"`
	Viewer      string `json:"viewer"`
}

var ErrRevisionChanged = errors.New("GitHub PR changed since its diff was loaded")

// BaseTip returns the branch tip observed at review time. Older snapshots
// recorded only the base commit GitHub associated with the PR diff.
func (v Version) BaseTip() string {
	if v.BaseTipOID != "" {
		return v.BaseTipOID
	}
	return v.BaseRefOID
}

func (v Version) Check(current Version) error {
	if v.Viewer != current.Viewer {
		return fmt.Errorf("GitHub account changed from %s to %s", v.Viewer, current.Viewer)
	}
	if v.ID != current.ID {
		return fmt.Errorf("GitHub PR identity changed")
	}
	if current.State != "OPEN" {
		return fmt.Errorf("GitHub PR is %s", strings.ToLower(current.State))
	}
	if v.HeadRefOID != current.HeadRefOID || v.BaseRefOID != current.BaseRefOID || v.BaseRefName != current.BaseRefName || v.BaseTip() != current.BaseTip() {
		return fmt.Errorf("%w; reload the PR or run critty pr refresh SESSION", ErrRevisionChanged)
	}

	return nil
}

type Snapshot struct {
	PendingReviewID string          `json:"pending_review_id,omitempty"`
	Ref             Ref             `json:"ref"`
	Version         Version         `json:"version"`
	Viewed          map[string]bool `json:"viewed,omitempty"`
	Commits         []git.Commit    `json:"commits,omitempty"`
	SentComments    map[string]bool `json:"sent_comments,omitempty"`
}

func (s Snapshot) ViewedRevision() string {
	return "github:" + s.Version.BaseRefOID + ":" + s.Version.HeadRefOID
}

type Client struct {
	// Run uses argv and a separate JSON body so paths and comments remain data.
	Run func(context.Context, []byte, ...string) ([]byte, error)
}

func NewClient() Client {
	return Client{Run: func(ctx context.Context, input []byte, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "gh", args...)
		if input != nil {
			cmd.Stdin = bytes.NewReader(input)
		}
		out, err := cmd.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
				return nil, fmt.Errorf("gh: %s", strings.TrimSpace(string(exit.Stderr)))
			}
			return nil, fmt.Errorf("running gh: %w", err)
		}
		return out, nil
	}}
}

func (c Client) Resolve(ctx context.Context, args []string) (Ref, error) {
	if len(args) == 1 {
		if number, err := strconv.Atoi(args[0]); err != nil || number <= 0 || strconv.Itoa(number) != args[0] {
			return ParseRef(args[0])
		}
	}
	out, err := c.Run(ctx, nil, append([]string{"pr", "view", "--json", "url", "--"}, args...)...)
	if err != nil {
		return Ref{}, err
	}
	var pr struct{ URL string }
	if err := json.Unmarshal(out, &pr); err != nil {
		return Ref{}, err
	}
	return ParseRef(pr.URL)
}

func (c Client) api(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	return c.Run(ctx, input, append([]string{"api", "--hostname", "github.com"}, args...)...)
}

const versionFields = "id headRefOid baseRefOid baseRefName baseRef { target { oid } } state"

type changedFile struct {
	Path              string
	ViewerViewedState string
	Additions         int
	Deletions         int
}

type reviewThreadConnection struct {
	TotalCount int
	PageInfo   struct{ HasNextPage bool }
	Nodes      []ReviewThread
}

type pullRequestData struct {
	Version
	Overview
	BaseRef        struct{ Target struct{ OID string } }
	PendingReviews struct{ Nodes []PendingReview }
	ReviewThreads  reviewThreadConnection
	Files          struct {
		TotalCount int
		PageInfo   struct {
			HasNextPage bool
			EndCursor   string
		}
		Nodes []changedFile
	}
}

type queryResult struct {
	Data struct {
		Viewer     struct{ Login string }
		Repository struct{ PullRequest pullRequestData }
	}
	Errors []struct{ Message string }
}

func (r queryResult) pullRequest() (pullRequestData, error) {
	for _, problem := range r.Errors {
		return pullRequestData{}, fmt.Errorf("GitHub GraphQL: %s", problem.Message)
	}
	pr := r.Data.Repository.PullRequest
	pr.Viewer = r.Data.Viewer.Login
	pr.BaseTipOID = pr.BaseRef.Target.OID
	if pr.ID == "" || pr.Viewer == "" || pr.HeadRefOID == "" || pr.BaseRefOID == "" {
		return pullRequestData{}, fmt.Errorf("GitHub returned incomplete pull request metadata")
	}
	return pr, nil
}

func (c Client) query(ctx context.Context, ref Ref, fields, cursor string) (pullRequestData, error) {
	vars := ""
	args := []string{"-f", "owner=" + ref.Owner, "-f", "repo=" + ref.Repo, "-F", "number=" + strconv.Itoa(ref.Number)}
	if cursor != "" {
		vars = ", $cursor: String!"
		args = append(args, "-f", "cursor="+cursor)
	}
	query := "query($owner: String!, $repo: String!, $number: Int!" + vars + ") { viewer { login } repository(owner: $owner, name: $repo) { pullRequest(number: $number) { " + versionFields + " " + fields + " } } }"
	out, err := c.api(ctx, nil, append([]string{"graphql", "-f", "query=" + query}, args...)...)
	if err != nil {
		return pullRequestData{}, err
	}
	var result queryResult
	if err := json.Unmarshal(out, &result); err != nil {
		return pullRequestData{}, err
	}
	return result.pullRequest()
}

func (c Client) Check(ctx context.Context, snapshot Snapshot) error {
	_, _, err := c.CheckReview(ctx, snapshot)
	return err
}

// CheckReview checks the saved diff and identifies the viewer's pending review.
func (c Client) CheckReview(ctx context.Context, snapshot Snapshot) (string, PendingReview, error) {
	const fields = "author { login } pendingReviews: reviews(first: 1, states: [PENDING]) { nodes { id body author { login } } }"
	pr, err := c.query(ctx, snapshot.Ref, fields, "")
	if err != nil {
		return "", PendingReview{}, err
	}
	if err := snapshot.Version.Check(pr.Version); err != nil {
		return "", PendingReview{}, err
	}
	for _, pending := range pr.PendingReviews.Nodes {
		if strings.EqualFold(pending.Author.Login, pr.Viewer) {
			return pr.Author.Login, pending, nil
		}
	}
	return pr.Author.Login, PendingReview{}, nil
}

type PullRequest struct {
	Snapshot Snapshot
	Overview Overview
	Patch    *git.Patch `json:"-"`
	Comments []Comment
	Threads  map[string]ReviewThread
}

func (c Client) Load(ctx context.Context, ref Ref) (PullRequest, error) {
	snapshot, overview, files, err := c.files(ctx, ref)
	if err != nil {
		return PullRequest{}, err
	}
	raw, err := c.Run(ctx, nil, "pr", "diff", "--color", "never", "--", ref.URL())
	if err != nil {
		return PullRequest{}, err
	}
	patch, err := git.ParseRemotePatch(bytes.NewReader(raw))
	if err != nil {
		return PullRequest{}, err
	}
	if len(patch.Files) != len(files) {
		return PullRequest{}, fmt.Errorf("GitHub returned a diff that does not cover the changed files")
	}
	for _, file := range patch.Files {
		deletions := 0
		for _, lines := range file.Diff.DeletedAfter {
			deletions += len(lines)
		}
		counts, exists := files[file.Change.Path]
		if !exists || counts.Additions != len(file.Diff.ChangedLines) || counts.Deletions != deletions {
			return PullRequest{}, fmt.Errorf("GitHub returned an incomplete diff for %q", file.Change.Path)
		}
	}
	_, pending, err := c.CheckReview(ctx, snapshot)
	if err != nil {
		return PullRequest{}, err
	}
	snapshot.PendingReviewID = pending.ID
	comments, threads, err := c.Discussion(ctx, snapshot, pending)
	if err != nil {
		return PullRequest{}, fmt.Errorf("loading GitHub review comments: %w", err)
	}
	pr := PullRequest{Snapshot: snapshot, Overview: overview, Patch: patch, Comments: comments, Threads: threads}
	if err := c.completeChecks(ctx, pr); err != nil {
		return PullRequest{}, fmt.Errorf("loading CI checks: %w", err)
	}
	if err := c.Check(ctx, snapshot); err != nil {
		return PullRequest{}, err
	}
	return pr, nil
}

func (c Client) files(ctx context.Context, ref Ref) (Snapshot, Overview, map[string]changedFile, error) {
	const fileFields = "{ totalCount pageInfo { hasNextPage endCursor } nodes { path viewerViewedState additions deletions } }"
	pr, err := c.query(ctx, ref, overviewFields+" files(first: 100) "+fileFields, "")
	if err != nil {
		return Snapshot{}, Overview{}, nil, err
	}
	snapshot := Snapshot{Ref: ref, Version: pr.Version, Viewed: map[string]bool{}}
	overview := pr.Overview
	overview.Files = pr.Files.TotalCount
	files := make(map[string]changedFile)
	cursors := make(map[string]bool)
	for {
		if err := snapshot.Version.Check(pr.Version); err != nil {
			return Snapshot{}, Overview{}, nil, err
		}
		if pr.Files.TotalCount != overview.Files {
			return Snapshot{}, Overview{}, nil, fmt.Errorf("GitHub returned an incomplete list of changed files")
		}
		for _, file := range pr.Files.Nodes {
			files[file.Path] = file
			snapshot.Viewed[file.Path] = file.ViewerViewedState == "VIEWED"
		}
		if !pr.Files.PageInfo.HasNextPage {
			break
		}
		cursor := pr.Files.PageInfo.EndCursor
		if cursor == "" || cursors[cursor] {
			return Snapshot{}, Overview{}, nil, fmt.Errorf("GitHub returned an invalid changed files cursor")
		}
		cursors[cursor] = true
		pr, err = c.query(ctx, ref, "files(first: 100, after: $cursor) "+fileFields, cursor)
		if err != nil {
			return Snapshot{}, Overview{}, nil, err
		}
	}
	if len(files) != overview.Files {
		return Snapshot{}, Overview{}, nil, fmt.Errorf("GitHub returned an incomplete list of changed files")
	}
	return snapshot, overview, files, nil
}
