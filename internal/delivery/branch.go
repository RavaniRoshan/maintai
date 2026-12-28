package delivery

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

type BranchClient interface {
	DefaultBranch(ctx context.Context, gitDir, repo string) (string, error)
	Head(ctx context.Context, gitDir, repo, ref string) (string, error)
	CompareAndPush(ctx context.Context, gitDir, repo, ref, expected, commit string) error
}

type PublishBranchInput struct {
	Repo         string
	GitDir       string
	Commit       string
	ExpectedHead string
	Task         state.TaskRecord
	Evidence     core.VerificationEvidence
	Authorize    func(context.Context) error
}

type PublishedBranch struct {
	BaseBranch string `json:"baseBranch"`
	HeadBranch string `json:"headBranch"`
	Commit     string `json:"commit"`
	Reused     bool   `json:"reused"`
}

var gitObjectID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
var branchComponent = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)
var repositorySlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)

func validRepositorySlug(repo string) bool {
	_, name, _ := strings.Cut(repo, "/")
	return repositorySlug.MatchString(repo) && name != "." && name != ".."
}

// PublishVerifiedBranch only updates the task's owned ref, under an exact remote
// head lease, after recording the intended commit and expected parent.
func PublishVerifiedBranch(ctx context.Context, store *state.Store, client BranchClient, in PublishBranchInput) (PublishedBranch, error) {
	if !validRepositorySlug(in.Repo) || !branchComponent.MatchString(in.Task.AgentName) || !branchComponent.MatchString(in.Task.TaskID) ||
		!gitObjectID.MatchString(in.Commit) || !gitObjectID.MatchString(in.Evidence.CandidateTree) ||
		(in.ExpectedHead != "" && !gitObjectID.MatchString(in.ExpectedHead)) {
		return PublishedBranch{}, core.InvalidInput("invalid_branch_publication", "invalid repository, owned branch or candidate revision")
	}
	if in.Task.SourceKind != "github" || in.Evidence.TaskID != in.Task.TaskID || in.Task.BaseRev != in.Evidence.Base ||
		(in.Evidence.Disposition != core.DispositionDraft && (in.Evidence.Disposition != core.DispositionReady ||
			(in.Evidence.Grade != core.GradeV3 && in.Evidence.Grade != core.GradeV4))) {
		return PublishedBranch{}, core.AuthDenied("branch_evidence_denied", "branch publication requires authorized matching evidence")
	}
	if err := verifyBranchCommit(ctx, in); err != nil {
		return PublishedBranch{}, err
	}
	if client == nil || in.Authorize == nil {
		return PublishedBranch{}, core.AuthDenied("branch_authority_missing", "branch publication requires a transport and active authorization")
	}
	if err := in.Authorize(ctx); err != nil {
		return PublishedBranch{}, err
	}
	headBranch := "maintainer/" + in.Task.AgentName + "/" + in.Task.TaskID
	ref := "refs/heads/" + headBranch
	intent, err := json.Marshal(struct {
		Commit   string `json:"commit"`
		Expected string `json:"expected"`
	}{in.Commit, in.ExpectedHead})
	if err != nil {
		return PublishedBranch{}, err
	}
	ob, _, err := store.CreateOrGetOutbox(ctx, state.OutboxRecord{
		OutboxID: "ob_" + uuid.NewString()[:10], SideEffectKey: in.Task.TaskID + ":branch:" + in.Commit + ":" + in.Repo + ":" + ref,
		TaskID: in.Task.TaskID, Operation: "publish-branch", CandidateTree: in.Evidence.CandidateTree,
		Target: in.Repo + ":" + ref, Status: "pending", ResultJSON: string(intent),
	})
	if err != nil {
		return PublishedBranch{}, err
	}
	if ob.Status != "completed" && ob.ResultJSON != string(intent) {
		return PublishedBranch{}, core.Blocked("branch_intent_changed", "the recorded publication intent differs from the request")
	}
	baseBranch, err := client.DefaultBranch(ctx, in.GitDir, in.Repo)
	if err != nil {
		return PublishedBranch{}, err
	}
	base, err := client.Head(ctx, in.GitDir, in.Repo, "refs/heads/"+baseBranch)
	if err != nil {
		return PublishedBranch{}, err
	}
	if base != in.Evidence.Base {
		return PublishedBranch{}, core.Blocked("publication_base_advanced", "remote base changed after verification")
	}
	head, err := client.Head(ctx, in.GitDir, in.Repo, ref)
	if err != nil {
		return PublishedBranch{}, err
	}
	result := PublishedBranch{BaseBranch: baseBranch, HeadBranch: headBranch, Commit: in.Commit, Reused: head == in.Commit}
	if head != in.Commit {
		if head != in.ExpectedHead || ob.Status == "completed" {
			return PublishedBranch{}, core.Blocked("publication_head_advanced", "the task branch changed outside this publication intent")
		}
		if err := in.Authorize(ctx); err != nil {
			return PublishedBranch{}, err
		}
		if err := store.MarkOutboxComplete(ctx, ob.OutboxID, "in-flight", string(intent)); err != nil {
			return PublishedBranch{}, err
		}
		if err := client.CompareAndPush(ctx, in.GitDir, in.Repo, ref, in.ExpectedHead, in.Commit); err != nil {
			_ = store.MarkOutboxComplete(context.WithoutCancel(ctx), ob.OutboxID, "uncertain", string(intent))
			return PublishedBranch{}, err
		}
	}
	raw, _ := json.Marshal(result)
	if err := store.MarkOutboxComplete(ctx, ob.OutboxID, "completed", string(raw)); err != nil {
		return PublishedBranch{}, err
	}
	return result, nil
}

func verifyBranchCommit(ctx context.Context, in PublishBranchInput) error {
	if !filepath.IsAbs(in.GitDir) {
		return core.InvalidInput("invalid_git_transport", "expected an absolute private Git directory")
	}
	cmd := exec.CommandContext(ctx, "git", "--git-dir="+in.GitDir, "show", "-s", "--format=%T%n%P", in.Commit, "--")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	raw, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(raw)) != in.Evidence.CandidateTree+"\n"+in.Evidence.Base {
		return core.Blocked("branch_commit_mismatch", "candidate commit tree or parent differs from verified evidence")
	}
	return nil
}

type gitBranchClient struct {
	token       string
	tokenSource func(context.Context) (string, error)
	localRemote string // exercised only by controlled package fixtures
}

func (c *HTTPGitHubPRClient) BranchClient() BranchClient {
	if c.baseURL != "https://api.github.com" || (c.token == "" && c.tokenSource == nil) {
		return nil
	}
	return gitBranchClient{token: c.token, tokenSource: c.tokenSource}
}

func (c gitBranchClient) DefaultBranch(ctx context.Context, gitDir, repo string) (string, error) {
	output, err := c.git(ctx, gitDir, repo, "ls-remote", "--symref", "HEAD")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(output, "\n") {
		ref, name, ok := strings.Cut(line, "\t")
		if !ok || name != "HEAD" || !strings.HasPrefix(ref, "ref: refs/heads/") {
			continue
		}
		branch := strings.TrimPrefix(ref, "ref: refs/heads/")
		if branch != "" && !strings.ContainsAny(branch, " \t\r\n") && !strings.HasPrefix(branch, "maintainer/") {
			return branch, nil
		}
	}
	return "", core.MissingCapability("remote_default_branch_missing", "could not resolve the remote default branch")
}

func (c gitBranchClient) Head(ctx context.Context, gitDir, repo, ref string) (string, error) {
	if !strings.HasPrefix(ref, "refs/heads/") {
		return "", core.InvalidInput("invalid_git_ref", "only branch refs are supported")
	}
	output, err := c.git(ctx, gitDir, repo, "ls-remote", "--refs", ref)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(output, "\n") {
		hash, name, ok := strings.Cut(line, "\t")
		if ok && name == ref && gitObjectID.MatchString(hash) {
			return hash, nil
		}
	}
	return "", nil
}

func (c gitBranchClient) CompareAndPush(ctx context.Context, gitDir, repo, ref, expected, commit string) error {
	if !strings.HasPrefix(ref, "refs/heads/maintainer/") || !gitObjectID.MatchString(commit) ||
		(expected != "" && !gitObjectID.MatchString(expected)) {
		return core.AuthDenied("git_push_scope_denied", "only exact candidate commits on owned task branches may be pushed")
	}
	_, err := c.git(ctx, gitDir, repo, "push", "--porcelain", "--force-with-lease="+ref+":"+expected, commit+":"+ref)
	return err
}

func (c gitBranchClient) git(ctx context.Context, gitDir, repo, operation string, args ...string) (string, error) {
	if !validRepositorySlug(repo) || !filepath.IsAbs(gitDir) {
		return "", core.InvalidInput("invalid_git_transport", "expected an absolute private Git directory and approved repository")
	}
	if len(args) == 0 {
		return "", errors.New("git transport requires a target")
	}
	options, tail := args[:len(args)-1], args[len(args)-1]
	protocol, remote := "https", "https://github.com/"+repo+".git"
	if c.localRemote != "" {
		protocol, remote = "file", c.localRemote
	}
	argv := []string{"--git-dir=" + gitDir, "-c", "core.hooksPath=/dev/null", "-c", "credential.helper=",
		"-c", "http.followRedirects=false", "-c", "protocol.allow=never", "-c", "protocol." + protocol + ".allow=always", operation}
	argv = append(argv, options...)
	argv = append(argv, "--", remote, tail)
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0"}
	tok := c.token
	if c.tokenSource != nil {
		var err error
		tok, err = c.tokenSource(ctx)
		if err != nil {
			return "", err
		}
	}
	if tok != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.https://github.com/.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+basic)
	}
	output, err := cmd.Output()
	if err != nil {
		if operation == "push" {
			return "", core.Uncertain("branch_push_uncertain", "branch push did not complete normally; reconcile the remote head")
		}
		return "", core.MissingCapability("remote_ref_unavailable", "could not read the approved remote reference")
	}
	return string(output), nil
}
