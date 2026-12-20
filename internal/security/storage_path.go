package security

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ValidateUsername reports whether username is safe for a single storage subdirectory.
func ValidateUsername(username string) bool {
	if username == "" || username == "." || strings.Contains(username, "..") ||
		strings.Contains(username, "/") || strings.Contains(username, `\`) {
		return false
	}
	return true
}

// HasTraversalSegment reports whether any slash- or backslash-delimited segment of relPath is "..".
func HasTraversalSegment(relPath string) bool {
	for _, part := range strings.FieldsFunc(relPath, func(r rune) bool {
		return r == '/' || r == '\\'
	}) {
		if part == ".." || strings.TrimSpace(part) == ".." {
			return true
		}
	}
	return false
}

// IsPathContained reports whether targetPath equals rootDir or is strictly inside rootDir separated by sep.
func IsPathContained(rootDir, targetPath, sep string) bool {
	if targetPath == rootDir {
		return true
	}
	return strings.HasPrefix(targetPath, rootDir+sep)
}

// cleanJoinPath joins dir and elem with filepath.Join and cleans the result.
func cleanJoinPath(dir, elem string) string {
	return filepath.Clean(filepath.Join(dir, elem))
}

// cleanRelPath cleans a relative storage path and strips any leading slash or backslash.
func cleanRelPath(relPath string) string {
	clean := filepath.Clean(relPath)
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimPrefix(clean, `\`)
	return clean
}

// ResolveLexicalPath validates username and relPath and checks lexical containment under baseDir/username.
func ResolveLexicalPath(baseDir, username, relPath, sep string) (userDir, fullPath string, err error) {
	if !ValidateUsername(username) {
		return "", "", fmt.Errorf("invalid username: %s", username)
	}

	if HasTraversalSegment(relPath) {
		return "", "", fmt.Errorf("directory traversal attempt detected: %s", relPath)
	}

	cleanRel := cleanRelPath(relPath)
	userDir = cleanJoinPath(baseDir, username)
	fullPath = cleanJoinPath(userDir, cleanRel)

	if !IsPathContained(userDir, fullPath, sep) {
		return "", "", fmt.Errorf("directory traversal attempt detected: %s", relPath)
	}

	return userDir, fullPath, nil
}
