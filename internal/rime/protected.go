package rime

import (
	"path"
	"path/filepath"
	"strings"
)

var protectedUserFiles = map[string]struct{}{
	"installation.yaml": {},
	"user.yaml":         {},
	"custom_phrase.txt": {},
}

var protectedTopDirs = map[string]struct{}{
	"build": {},
	"sync":  {},
	"trash": {},
}

var repoMetadataTopDirs = map[string]struct{}{
	".git":    {},
	".github": {},
	".vscode": {},
	".idea":   {},
}

var repoMetadataTopFiles = map[string]struct{}{
	".gitignore":         {},
	".gitattributes":     {},
	".gitmodules":        {},
	".editorconfig":      {},
	"license":            {},
	"license.md":         {},
	"license.txt":        {},
	"contributing.md":    {},
	"code_of_conduct.md": {},
}

// IsUserCustomPath reports whether a relative path inside a RIME data folder
// represents user customization or local engine state that must not be replaced.
func IsUserCustomPath(relPath string) bool {
	norm := normalizeRelPath(relPath)
	if norm == "" || norm == "." {
		return false
	}

	parts := strings.Split(norm, "/")
	if _, ok := protectedTopDirs[parts[0]]; ok {
		return true
	}

	for _, part := range parts {
		if strings.HasSuffix(part, ".userdb") {
			return true
		}
	}

	base := parts[len(parts)-1]
	if strings.HasSuffix(base, ".custom.yaml") || strings.HasSuffix(base, ".custom.yml") {
		return true
	}
	if _, ok := protectedUserFiles[base]; ok {
		return true
	}
	return false
}

// IsRepoMetadataPath reports whether a relative path from a scheme repository
// is repository metadata rather than a RIME scheme asset.
func IsRepoMetadataPath(relPath string) bool {
	norm := normalizeRelPath(relPath)
	if norm == "" || norm == "." {
		return false
	}

	parts := strings.Split(norm, "/")
	base := parts[len(parts)-1]
	if base == ".ds_store" || base == "thumbs.db" {
		return true
	}

	if _, ok := repoMetadataTopDirs[parts[0]]; ok {
		return true
	}

	if len(parts) == 1 {
		if _, ok := repoMetadataTopFiles[base]; ok {
			return true
		}
		if strings.HasPrefix(base, "readme") {
			return true
		}
	}

	return false
}

func normalizeRelPath(relPath string) string {
	s := filepath.ToSlash(relPath)
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	s = path.Clean(s)
	return strings.ToLower(s)
}
