package knowledge

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"gopkg.in/yaml.v3"
)

// ApprovedKnowledge captures a human-reviewed Markdown document under `.maintainer/knowledge/` (§26, R21).
type ApprovedKnowledge struct {
	ID              string   `json:"id" yaml:"id"`
	Title           string   `json:"title" yaml:"title"`
	Author          string   `json:"author" yaml:"author"`
	Sources         []string `json:"sources" yaml:"sources"`
	ApplicablePaths []string `json:"applicablePaths" yaml:"applicablePaths"`
	ApprovedCommit  string   `json:"approvedCommit" yaml:"approvedCommit"`
	ReviewDate      string   `json:"reviewDate" yaml:"reviewDate"`
	Supersedes      []string `json:"supersedes,omitempty" yaml:"supersedes,omitempty"`
	Retracted       bool     `json:"retracted,omitempty" yaml:"retracted,omitempty"`
	Body            string   `json:"body" yaml:"-"`
	RelPath         string   `json:"relPath" yaml:"-"`
	RawContent      string   `json:"-" yaml:"-"`
}

// DiscoverApprovedKnowledge loads reviewed Markdown knowledge from `<repoRoot>/.maintainer/knowledge/`,
// ignoring symlinks outside repoRoot and filtering retracted/superseded records (R21, T21).
func (s *Service) DiscoverApprovedKnowledge(repoRoot string) ([]ApprovedKnowledge, error) {
	kDir := filepath.Join(repoRoot, ".maintainer", "knowledge")
	info, err := os.Lstat(kDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, core.AuthDenied("unsafe_knowledge_dir", ".maintainer/knowledge must be a regular directory")
	}

	entries, err := os.ReadDir(kDir)
	if err != nil {
		return nil, err
	}

	var parsed []ApprovedKnowledge
	superseded := map[string]struct{}{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		p := filepath.Join(kDir, e.Name())
		finfo, err := os.Lstat(p)
		if err != nil || finfo.Mode()&os.ModeSymlink != 0 || !finfo.Mode().IsRegular() {
			continue
		}
		rawBytes, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		doc, err := parseKnowledgeMarkdown(string(rawBytes), filepath.ToSlash(filepath.Join(".maintainer", "knowledge", e.Name())))
		if err != nil {
			return nil, err
		}
		for _, sup := range doc.Supersedes {
			superseded[sup] = struct{}{}
		}
		parsed = append(parsed, doc)
	}

	var active []ApprovedKnowledge
	for _, doc := range parsed {
		if doc.Retracted {
			continue
		}
		if _, isSup := superseded[doc.ID]; isSup {
			continue
		}
		active = append(active, doc)
	}
	sort.Slice(active, func(i, j int) bool { return active[i].ID < active[j].ID })
	return active, nil
}

// ExportPortableKnowledge exports ONLY approved Git knowledge to `<outDir>/knowledge/` (never raw observations or private logs) (R23, T23).
func (s *Service) ExportPortableKnowledge(repoRoot, outDir string) error {
	if outDir == "" {
		return core.InvalidInput("empty_export_dir", "export output directory is required")
	}
	docs, err := s.DiscoverApprovedKnowledge(repoRoot)
	if err != nil {
		return err
	}
	destDir := filepath.Join(outDir, "knowledge")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	for _, doc := range docs {
		target := filepath.Join(destDir, filepath.Base(doc.RelPath))
		if err := os.WriteFile(target, []byte(core.Redact(doc.RawContent)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func parseKnowledgeMarkdown(raw, relPath string) (ApprovedKnowledge, error) {
	if !strings.HasPrefix(raw, "---\n") {
		return ApprovedKnowledge{}, core.InvalidInput("knowledge_frontmatter_missing", fmt.Sprintf("%s missing YAML frontmatter", relPath))
	}
	rest := strings.TrimPrefix(raw, "---\n")
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		return ApprovedKnowledge{}, core.InvalidInput("knowledge_frontmatter_unclosed", fmt.Sprintf("%s frontmatter not terminated", relPath))
	}
	fm := rest[:idx]
	body := strings.TrimSpace(rest[idx+5:])

	if _, err := policy.ParseStrictYAML([]byte(fm)); err != nil {
		return ApprovedKnowledge{}, err
	}
	var doc ApprovedKnowledge
	dec := yaml.NewDecoder(strings.NewReader(fm))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return ApprovedKnowledge{}, core.InvalidInput("knowledge_frontmatter_invalid", fmt.Sprintf("%s: %v", relPath, err))
	}
	if doc.ID == "" || doc.Author == "" || doc.ApprovedCommit == "" {
		return ApprovedKnowledge{}, core.InvalidInput("knowledge_provenance_missing", fmt.Sprintf("%s requires id, author, and approvedCommit", relPath))
	}
	doc.Body = body
	doc.RelPath = relPath
	doc.RawContent = raw
	return doc, nil
}
