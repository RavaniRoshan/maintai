package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

type fixedClock struct{ t time.Time }

func (f *fixedClock) Now() time.Time { return f.t }

func TestScopedObservationsIsolationT20(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := &fixedClock{t: time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	svc := NewService(st, clk)

	_, err = svc.RecordObservation(ctx, ObservationInput{
		RepoID:    "repo-orders",
		Component: "orders",
		Principal: "team:core",
		DataClass: "internal",
		ModelDest: "local-only",
		Title:     "Connection pool exhaustion under burst",
		Body:      "Pool timed out after 30s; token ghp_1234567890abcdef1234567890abcdef1234 must redact",
		SourceRef: "task:t_auth_9",
		TTL:       24 * time.Hour,
	})
	if err != nil {
		t.Fatalf("RecordObservation: %v", err)
	}

	// Matching scope sees the observation marked untrusted and redacted.
	hits, err := svc.RetrieveObservations(ctx, ObservationQuery{
		RepoID:    "repo-orders",
		Component: "orders",
		Principal: "team:core",
		DataClass: "internal",
		ModelDest: "local-only",
		MaxBytes:  4096,
	})
	if err != nil || len(hits) != 1 {
		t.Fatalf("expected 1 observation for matching scope, got %+v err=%v", hits, err)
	}
	if !hits[0].Untrusted || hits[0].SourceRef != "task:t_auth_9" {
		t.Fatalf("expected untrusted flag and sourceRef preserved, got %+v", hits[0])
	}
	if strings.Contains(hits[0].Body, "ghp_") {
		t.Fatalf("secret leaked in stored observation: %q", hits[0].Body)
	}

	// Unrelated principal, repo, or external model destination sees zero observations (T20).
	for _, badQuery := range []ObservationQuery{
		{RepoID: "repo-orders", Component: "orders", Principal: "team:other", DataClass: "internal", ModelDest: "local-only"},
		{RepoID: "repo-other", Component: "orders", Principal: "team:core", DataClass: "internal", ModelDest: "local-only"},
		{RepoID: "repo-orders", Component: "orders", Principal: "team:core", DataClass: "internal", ModelDest: "external-cloud"},
	} {
		other, err := svc.RetrieveObservations(ctx, badQuery)
		if err != nil || len(other) != 0 {
			t.Fatalf("expected 0 observations for %+v, got %+v err=%v", badQuery, other, err)
		}
	}
}

func TestPortableApprovedKnowledgeAndExportT21T23(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := &fixedClock{t: time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	repoDir := filepath.Join(tmp, "repo")
	kDir := filepath.Join(repoDir, ".maintainer", "knowledge")
	if err := os.MkdirAll(kDir, 0o755); err != nil {
		t.Fatalf("mkdir knowledge: %v", err)
	}
	md := `---
id: know-001
title: Clamp pagination slice at total
author: shiva
sources:
  - issue-142
applicablePaths:
  - src/orders
approvedCommit: 1111111111111111111111111111111111111111
reviewDate: 2026-12-27
---
Always clamp end index with min(start + page_size, total).
`
	if err := os.WriteFile(filepath.Join(kDir, "pagination.md"), []byte(md), 0o644); err != nil {
		t.Fatalf("write knowledge md: %v", err)
	}

	svc := NewService(st, clk)
	// Also record a raw local observation that must NOT leak into portable export (T23).
	_, _ = svc.RecordObservation(ctx, ObservationInput{
		RepoID: "repo-1", Component: "orders", Principal: "team:core", DataClass: "internal",
		ModelDest: "local-only", Title: "Private raw note", Body: "local debug detail", SourceRef: "run-1",
	})

	docs, err := svc.DiscoverApprovedKnowledge(repoDir)
	if err != nil || len(docs) != 1 || docs[0].ID != "know-001" {
		t.Fatalf("DiscoverApprovedKnowledge: %+v err=%v", docs, err)
	}

	outDir := filepath.Join(tmp, "portable-export")
	if err := svc.ExportPortableKnowledge(repoDir, outDir); err != nil {
		t.Fatalf("ExportPortableKnowledge: %v", err)
	}
	exportedBytes, err := os.ReadFile(filepath.Join(outDir, "knowledge", "pagination.md"))
	if err != nil || !strings.Contains(string(exportedBytes), "know-001") {
		t.Fatalf("expected portable knowledge exported, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "observations")); !os.IsNotExist(err) {
		t.Fatal("raw observations must not appear in portable export")
	}
}

func TestSkillTrustDigestInvalidatesOnModificationT22(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := &fixedClock{t: time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	skillDir := filepath.Join(tmp, "repo", ".maintainer", "skills", "orders-triage")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("mkdir skill: %v", err)
	}
	skillMeta := `name: orders-triage
version: 1.0.0
allowedTools:
  - pytest
scopePaths:
  - tests/orders
`
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.yaml"), []byte(skillMeta), 0o644)
	_ = os.WriteFile(filepath.Join(skillDir, "run.py"), []byte("print('triage')\n"), 0o644)

	svc := NewService(st, clk)
	grant, err := svc.ApproveSkill(ctx, "repo-1", skillDir, "local:shiva")
	if err != nil || grant.ContentDigest == "" {
		t.Fatalf("ApproveSkill: %+v err=%v", grant, err)
	}

	if _, err := svc.VerifySkillTrust(ctx, "repo-1", skillDir); err != nil {
		t.Fatalf("VerifySkillTrust valid: %v", err)
	}

	// Modify one byte in run.py -> discovery still finds skill, but execution trust MUST be denied (T22).
	_ = os.WriteFile(filepath.Join(skillDir, "run.py"), []byte("print('tampered')\n"), 0o644)
	if _, err := svc.VerifySkillTrust(ctx, "repo-1", skillDir); core.ExitCodeOf(err) != core.ExitAuthDenied {
		t.Fatalf("expected ExitAuthDenied after skill file change, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// DiscoverSkills still enumerates the stale skill cleanly instead of crashing.
	discovered, err := svc.DiscoverSkills(ctx, "repo-1", filepath.Join(tmp, "repo"))
	if err != nil || len(discovered) != 1 || discovered[0].Trusted || discovered[0].TrustStatus != "stale-digest-changed" {
		t.Fatalf("expected DiscoverSkills to report stale-digest-changed, got %+v err=%v", discovered, err)
	}

	// Symlinked .maintainer/knowledge dir and retracted/superseded docs behave safely.
	kRoot := filepath.Join(tmp, "sym-repo", ".maintainer")
	_ = os.MkdirAll(kRoot, 0o755)
	_ = os.Symlink(filepath.Join(tmp, "outside"), filepath.Join(kRoot, "knowledge"))
	if _, err := svc.DiscoverApprovedKnowledge(filepath.Join(tmp, "sym-repo")); core.ExitCodeOf(err) != core.ExitAuthDenied {
		t.Fatalf("expected ExitAuthDenied for symlinked knowledge dir, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
