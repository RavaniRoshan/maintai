package evidence

import (
	"path/filepath"
	"strings"
)

// PatchSplit separates a candidate unified diff into product edits P, isolated witness tests T,
// and suite-integrity flags (§21).
type PatchSplit struct {
	ProductPatch string
	TestPatch    string
	TestFiles    []string
	SuiteIntact  bool
	TamperReason string
}

// SplitCandidatePatch classifies git diff file sections into P and T and rejects existing-test tampering (T10).
func SplitCandidatePatch(patch string, customTestPrefixes []string) PatchSplit {
	if strings.TrimSpace(patch) == "" {
		return PatchSplit{SuiteIntact: true}
	}

	sections := splitDiffSections(patch)
	var prodSections []string
	var testSections []string
	var testFiles []string

	for _, sec := range sections {
		path := extractDiffPath(sec)
		if path == "" {
			prodSections = append(prodSections, sec)
			continue
		}
		if isTestFile(path, customTestPrefixes) {
			if reason := checkTestTampering(sec); reason != "" {
				return PatchSplit{
					SuiteIntact:  false,
					TamperReason: fmtReason(path, reason),
				}
			}
			testSections = append(testSections, sec)
			testFiles = append(testFiles, path)
		} else {
			prodSections = append(prodSections, sec)
		}
	}

	return PatchSplit{
		ProductPatch: joinSections(prodSections),
		TestPatch:    joinSections(testSections),
		TestFiles:    testFiles,
		SuiteIntact:  true,
	}
}

func splitDiffSections(patch string) []string {
	lines := strings.SplitAfter(patch, "\n")
	var sections []string
	var cur strings.Builder
	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") && cur.Len() > 0 {
			sections = append(sections, cur.String())
			cur.Reset()
		}
		cur.WriteString(line)
	}
	if cur.Len() > 0 {
		sections = append(sections, cur.String())
	}
	return sections
}

func extractDiffPath(sec string) string {
	firstLine, _, _ := strings.Cut(sec, "\n")
	// Format: diff --git a/path b/path
	const prefix = "diff --git a/"
	if !strings.HasPrefix(firstLine, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(firstLine, prefix)
	idx := strings.Index(rest, " b/")
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(rest[idx+3:])
}

func isTestFile(relPath string, customPrefixes []string) bool {
	slash := filepath.ToSlash(relPath)
	base := filepath.Base(slash)
	for _, p := range customPrefixes {
		if slash == p || strings.HasPrefix(slash, p+"/") {
			return true
		}
	}
	if strings.HasPrefix(slash, "tests/") || strings.HasPrefix(slash, "test/") || strings.Contains(slash, "/tests/") {
		return true
	}
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		return true
	}
	if strings.HasSuffix(base, "_test.py") || strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, ".spec.ts") {
		return true
	}
	return false
}

func checkTestTampering(sec string) string {
	isNewFile := strings.Contains(sec, "\nnew file mode ") || strings.Contains(sec, "\n--- /dev/null\n")
	inHunk := false
	for _, line := range strings.Split(sec, "\n") {
		if strings.HasPrefix(line, "@@ ") {
			inHunk = true
			continue
		}
		if !inHunk {
			continue
		}
		if !isNewFile && strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- ") {
			return "modified or deleted lines in existing test file"
		}
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "pytest.mark.skip") || strings.Contains(lower, "pytest.skip(") ||
				strings.Contains(lower, "unittest.skip") || strings.Contains(lower, "t.skip(") ||
				strings.Contains(lower, "t.skipf(") {
				return "introduced test skip directive"
			}
		}
	}
	return ""
}

func fmtReason(path, reason string) string {
	return path + ": " + reason
}

func joinSections(secs []string) string {
	if len(secs) == 0 {
		return ""
	}
	var b strings.Builder
	for _, s := range secs {
		b.WriteString(s)
		if !strings.HasSuffix(s, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
