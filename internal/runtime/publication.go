package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func (s *Service) publishCandidate(ctx context.Context, in pipelineInput, ws *workspace.SandboxWorkspace,
	lease state.LeaseRecord, ev core.VerificationEvidence, summary, patch string, checkpoint *TaskCheckpoint) (string, error) {
	task := in.Task
	if task.SourceKind != "github" || ev.Disposition == core.DispositionBlocked {
		return "", nil
	}
	_, client, repo := s.resolveGitHubConfig(ctx, in.RepoReport.RepoRoot)
	if client == nil || repo == "" {
		return "", nil
	}
	if !strings.HasPrefix(strings.ToLower(task.CanonicalKey), "github:"+strings.ToLower(repo)+"#") {
		return "", core.AuthDenied("publication_repo_changed", "the approved issue repository and publisher target differ")
	}
	authorize := func(ctx context.Context) error {
		if err := s.store.AuthorizePublication(ctx, task.TaskID, lease.RunID, lease.FencingToken); err != nil {
			return err
		}
		if in.Route != nil {
			current, _, err := s.loadInstallation()
			if err != nil {
				return err
			}
			if current.Routing == nil || current.Routing.Digest != in.Installation.Routing.Digest {
				return core.AuthDenied("publication_routing_changed", "routing authority changed during verification")
			}
		}
		return nil
	}
	if err := authorize(ctx); err != nil {
		return "", err
	}
	if patch != "" {
		artifact, err := s.store.Artifacts().PutBytes(ctx, task.TaskID, "review", lease.RunID+".diff", []byte(patch))
		if err != nil {
			return "", err
		}
		checkpoint.PatchArtifactRef = artifact.ArtifactID
		if in.Route != nil {
			checkpoint.PatchProvider = in.Route.Decision.Provider
		} else {
			checkpoint.PatchProvider = ""
		}
	}
	headBranch, baseBranch := fmt.Sprintf("maintainer/%s/%s", in.Effective.Agent.Name, task.TaskID), "main"
	var verifyRemote func(context.Context) error
	if transport, ok := client.(interface{ BranchClient() delivery.BranchClient }); ok {
		if branchClient := transport.BranchClient(); branchClient != nil {
			created, err := time.Parse(time.RFC3339Nano, task.CreatedAt)
			if err != nil {
				return "", err
			}
			commit, err := ws.CommitVerifiedTree(ctx, ev.CandidateTree, created)
			if err != nil {
				return "", err
			}
			branch, err := delivery.PublishVerifiedBranch(ctx, s.store, branchClient, delivery.PublishBranchInput{
				Repo: repo, GitDir: ws.MirrorDir, Commit: commit, ExpectedHead: checkpoint.PRHead, Task: task, Evidence: ev, Authorize: authorize,
			})
			if err != nil {
				return "", err
			}
			headBranch, baseBranch = branch.HeadBranch, branch.BaseBranch
			checkpoint.PRHead = branch.Commit
			verifyRemote = func(ctx context.Context) error {
				base, err := branchClient.Head(ctx, ws.MirrorDir, repo, "refs/heads/"+branch.BaseBranch)
				if err != nil {
					return err
				}
				head, err := branchClient.Head(ctx, ws.MirrorDir, repo, "refs/heads/"+branch.HeadBranch)
				if err != nil {
					return err
				}
				if base != ev.Base || head != branch.Commit {
					return core.Blocked("publication_refs_advanced", "published branch or base no longer matches verified evidence")
				}
				return nil
			}
		}
	}
	if verifyRemote != nil {
		if err := verifyRemote(ctx); err != nil {
			return "", err
		}
	}
	authorizePR := func(ctx context.Context) error {
		if verifyRemote != nil {
			if err := verifyRemote(ctx); err != nil {
				return err
			}
		}
		return authorize(ctx)
	}
	result, err := delivery.PublishGuardedPR(ctx, s.store, client, delivery.PublishPRInput{
		Repo: repo, HeadBranch: headBranch, BaseBranch: baseBranch, Task: task, Evidence: ev,
		Title: fmt.Sprintf("Maintainer fix (%s)", ev.Grade), Body: summary, ExpectedDraft: ev.Disposition == core.DispositionDraft, Authorize: authorizePR,
	})
	if err != nil {
		return "", err
	}
	if result.PRNumber <= 0 {
		return "", core.Uncertain("pr_number_missing", "publisher did not confirm a pull request number")
	}
	checkpoint.PRRepo, checkpoint.PRBranch, checkpoint.PRBaseBranch = repo, headBranch, baseBranch
	checkpoint.Step, checkpoint.Reason = "in-review", ""
	checkpoint.PRRunID = lease.RunID
	if checkpoint.ReviewSignal != "" {
		checkpoint.CompletedReviewSignals = append(checkpoint.CompletedReviewSignals, checkpoint.ReviewSignal)
		checkpoint.ReviewSignal, checkpoint.ReviewReason, checkpoint.ReviewSummary = "", "", ""
	}
	return fmt.Sprintf("pr#%d", result.PRNumber), nil
}
