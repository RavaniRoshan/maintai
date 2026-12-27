package policy

import (
	"fmt"
	"path"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
)

// DefaultProtectedPaths are protected from agent writes unless explicitly governed by humans.
var DefaultProtectedPaths = []string{
	".git",
	".github/workflows",
	".maintainer",
}

// ValidateRelativePath checks that p is a clean relative path without traversal, symlinks cues, or unsafe characters.
func ValidateRelativePath(p string) error {
	if p == "" {
		return core.InvalidInput("invalid_path", "path cannot be empty")
	}
	if len(p) > 255 {
		return core.InvalidInput("invalid_path", fmt.Sprintf("path %q exceeds 255 characters", p))
	}
	if strings.ContainsRune(p, '\x00') || strings.Contains(p, "\\") {
		return core.InvalidInput("invalid_path", fmt.Sprintf("path %q contains disallowed characters", p))
	}
	if strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, "//") {
		return core.InvalidInput("invalid_path", fmt.Sprintf("path %q must be a clean relative path without leading/trailing slashes", p))
	}
	segments := strings.Split(p, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return core.InvalidInput("invalid_path", fmt.Sprintf("path %q contains invalid segment %q", p, seg))
		}
	}
	cleaned := path.Clean(p)
	if cleaned != p {
		return core.InvalidInput("invalid_path", fmt.Sprintf("path %q is not canonical (expected %q)", p, cleaned))
	}
	return nil
}

// ValidateWritePaths checks uniqueness, case-collision safety, and protection against protected paths.
func ValidateWritePaths(paths []string, protected []string) error {
	if len(paths) == 0 {
		return core.InvalidInput("empty_write_paths", "writePaths must contain at least one path")
	}
	seenExact := make(map[string]struct{}, len(paths))
	seenLower := make(map[string]struct{}, len(paths))

	for _, p := range paths {
		if err := ValidateRelativePath(p); err != nil {
			return err
		}
		if _, dup := seenExact[p]; dup {
			return core.InvalidInput("duplicate_write_path", fmt.Sprintf("duplicate writePath %q", p))
		}
		lower := strings.ToLower(p)
		if _, col := seenLower[lower]; col {
			return core.InvalidInput("case_colliding_path", fmt.Sprintf("case-colliding writePath %q", p))
		}
		seenExact[p] = struct{}{}
		seenLower[lower] = struct{}{}

		for _, prot := range protected {
			if PathMatchesPrefix(p, prot) || PathMatchesPrefix(prot, p) {
				return core.InvalidInput("protected_write_path", fmt.Sprintf("writePath %q overlaps protected path %q", p, prot))
			}
		}
	}
	return nil
}

// PathMatchesPrefix tests segment-aware containment (target == prefix or target is inside prefix/).
func PathMatchesPrefix(target, prefix string) bool {
	if target == prefix {
		return true
	}
	return strings.HasPrefix(target, prefix+"/")
}

// IsPathAllowed verifies whether a relative file path is within writePaths and outside protectedPaths.
func IsPathAllowed(relPath string, writePaths, protectedPaths []string) bool {
	if err := ValidateRelativePath(relPath); err != nil {
		return false
	}
	for _, prot := range protectedPaths {
		if PathMatchesPrefix(relPath, prot) {
			return false
		}
	}
	for _, wp := range writePaths {
		if PathMatchesPrefix(relPath, wp) {
			return true
		}
	}
	return false
}

// IntersectWritePaths computes the segment-aware intersection of two path prefix lists.
func IntersectWritePaths(a, b []string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	for _, pa := range a {
		for _, pb := range b {
			switch {
			case PathMatchesPrefix(pa, pb):
				add(pa)
			case PathMatchesPrefix(pb, pa):
				add(pb)
			}
		}
	}
	return out
}

// UnionPaths deduplicates and preserves order across two path slices.
func UnionPaths(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, item := range list {
			if _, ok := seen[item]; !ok {
				seen[item] = struct{}{}
				out = append(out, item)
			}
		}
	}
	return out
}
