package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// SkillManifest describes a developer-authored skill under `.maintainer/skills/<name>/SKILL.yaml` (§26, R22).
type SkillManifest struct {
	Name         string   `json:"name" yaml:"name"`
	Version      string   `json:"version" yaml:"version"`
	AllowedTools []string `json:"allowedTools" yaml:"allowedTools"`
	ScopePaths   []string `json:"scopePaths" yaml:"scopePaths"`
}

// DiscoveredSkill pairs parsed metadata with its deterministic full-directory SHA-256 digest.
type DiscoveredSkill struct {
	Manifest      SkillManifest `json:"manifest"`
	Dir           string        `json:"dir"`
	ContentDigest string        `json:"contentDigest"`
	Trusted       bool          `json:"trusted"`
	TrustStatus   string        `json:"trustStatus"`
}

// InspectSkill reads and hashes a skill directory deterministically without executing it (R22).
func InspectSkill(skillDir string) (DiscoveredSkill, error) {
	metaPath := filepath.Join(skillDir, "SKILL.yaml")
	rawMeta, err := os.ReadFile(metaPath)
	if err != nil {
		return DiscoveredSkill{}, core.InvalidInput("skill_manifest_missing", fmt.Sprintf("missing SKILL.yaml in %s: %v", skillDir, err))
	}
	if _, err := policy.ParseStrictYAML(rawMeta); err != nil {
		return DiscoveredSkill{}, err
	}
	var m SkillManifest
	if err := decodeStrictYAMLStruct(rawMeta, &m); err != nil {
		return DiscoveredSkill{}, core.InvalidInput("skill_manifest_invalid", err.Error())
	}
	if m.Name == "" || m.Version == "" {
		return DiscoveredSkill{}, core.InvalidInput("skill_metadata_incomplete", "skill requires name and version")
	}

	digest, err := computeSkillDigest(skillDir)
	if err != nil {
		return DiscoveredSkill{}, err
	}
	return DiscoveredSkill{
		Manifest:      m,
		Dir:           skillDir,
		ContentDigest: digest,
		TrustStatus:   "unapproved",
	}, nil
}

// DiscoverSkills finds all skills under `<repoRoot>/.maintainer/skills/` and compares each against stored trust grants.
func (s *Service) DiscoverSkills(ctx context.Context, repoID, repoRoot string) ([]DiscoveredSkill, error) {
	skillsRoot := filepath.Join(repoRoot, ".maintainer", "skills")
	entries, err := os.ReadDir(skillsRoot)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var out []DiscoveredSkill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(skillsRoot, e.Name())
		sk, err := InspectSkill(dir)
		if err != nil {
			return nil, err
		}
		if s.store != nil && repoID != "" {
			if grant, err := s.store.GetSkillGrant(ctx, repoID, sk.Manifest.Name); err == nil {
				if grant.Status == "approved" && grant.ContentDigest == sk.ContentDigest {
					sk.Trusted = true
					sk.TrustStatus = "approved"
				} else {
					sk.TrustStatus = "stale-digest-changed"
				}
			}
		}
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest.Name < out[j].Manifest.Name })
	return out, nil
}

// ApproveSkill binds an operator trust decision to the exact current directory digest (R22).
func (s *Service) ApproveSkill(ctx context.Context, repoID, skillDir, actor string) (state.SkillGrantRecord, error) {
	sk, err := InspectSkill(skillDir)
	if err != nil {
		return state.SkillGrantRecord{}, err
	}
	rec := state.SkillGrantRecord{
		SkillID:       "sk_" + uuid.NewString()[:10],
		RepoID:        repoID,
		Name:          sk.Manifest.Name,
		Version:       sk.Manifest.Version,
		ContentDigest: sk.ContentDigest,
		AllowedTools:  sk.Manifest.AllowedTools,
		ScopePaths:    sk.Manifest.ScopePaths,
		Actor:         actor,
		Status:        "approved",
	}
	if err := s.store.UpsertSkillGrant(ctx, rec); err != nil {
		return state.SkillGrantRecord{}, err
	}
	return rec, nil
}

// VerifySkillTrust checks the stored trust grant against the exact current files; any modification
// invalidates the prior grant and blocks execution (R22, T22).
func (s *Service) VerifySkillTrust(ctx context.Context, repoID, skillDir string) (DiscoveredSkill, error) {
	sk, err := InspectSkill(skillDir)
	if err != nil {
		return DiscoveredSkill{}, err
	}
	grant, err := s.store.GetSkillGrant(ctx, repoID, sk.Manifest.Name)
	if err != nil {
		return DiscoveredSkill{}, err
	}
	if grant.Status != "approved" {
		return DiscoveredSkill{}, core.AuthDenied("skill_grant_inactive", fmt.Sprintf("skill %q trust grant status is %s", sk.Manifest.Name, grant.Status))
	}
	if grant.ContentDigest != sk.ContentDigest {
		_ = s.store.MarkSkillGrantStale(ctx, repoID, sk.Manifest.Name)
		return DiscoveredSkill{}, core.AuthDenied("skill_trust_invalidated", fmt.Sprintf("skill %q content changed; prior approval invalidated until human reapproval", sk.Manifest.Name))
	}
	sk.Trusted = true
	sk.TrustStatus = "approved"
	return sk, nil
}

func computeSkillDigest(skillDir string) (string, error) {
	var files []string
	err := filepath.WalkDir(skillDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return core.AuthDenied("unsafe_skill_file", fmt.Sprintf("symlinks or special files forbidden in skill %s", p))
		}
		rel, err := filepath.Rel(skillDir, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)

	h := sha256.New()
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(skillDir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		h.Write([]byte(rel))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func decodeStrictYAMLStruct(raw []byte, dst any) error {
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return err
	}
	b, err := yaml.Marshal(&node)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(newBytesReader(b))
	dec.KnownFields(true)
	return dec.Decode(dst)
}
