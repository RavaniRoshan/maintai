package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

var commitObjectID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// CommitVerifiedTree commits the tree already collected from the isolated
// workspace. Its identity is stable for a given tree, base and task timestamp.
func (w *SandboxWorkspace) CommitVerifiedTree(ctx context.Context, tree string, createdAt time.Time) (string, error) {
	if !commitObjectID.MatchString(tree) || !commitObjectID.MatchString(w.BaseRev) || createdAt.IsZero() {
		return "", core.InvalidInput("invalid_candidate_commit", "verified tree, base and task timestamp are required")
	}
	date := createdAt.UTC().Format(time.RFC3339)
	cmd := exec.CommandContext(ctx, "git", "--git-dir="+w.MirrorDir, "-c", "core.hooksPath=/dev/null",
		"-c", "commit.gpgSign=false", "commit-tree", tree, "-p", w.BaseRev, "-m", "Maintainer verified candidate")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Maintainer", "GIT_AUTHOR_EMAIL=maintainer@local", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=Maintainer", "GIT_COMMITTER_EMAIL=maintainer@local", "GIT_COMMITTER_DATE=" + date}
	raw, err := cmd.Output()
	if err != nil {
		return "", core.WrapBlocked("candidate_commit_failed", "could not commit the independently verified tree", err)
	}
	commit := strings.TrimSpace(string(raw))
	if !commitObjectID.MatchString(commit) {
		return "", fmt.Errorf("git returned an invalid candidate commit ID")
	}
	return commit, nil
}
