package script

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxModuleSizeBytes = 256 << 10 // 256 KiB

// loadSandboxedModule reads a local CommonJS .js file strictly inside rootDir.
// Absolute paths, path traversal (..), and symlinks escaping rootDir are rejected.
func loadSandboxedModule(rootDir, name string) (canonical string, source string, err error) {
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return "", "", errors.New("local require() is disabled: no scripts directory configured")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", errors.New("module name must not be empty")
	}
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return "", "", fmt.Errorf("require(%q): absolute paths are not allowed", name)
	}
	if !strings.HasSuffix(strings.ToLower(name), ".js") {
		name += ".js"
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve scripts directory: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("scripts directory unavailable: %w", err)
	}

	candidate := filepath.Clean(filepath.Join(realRoot, filepath.FromSlash(name)))
	rel, err := filepath.Rel(realRoot, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("require(%q): path escapes scripts directory", name)
	}
	realPath, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", fmt.Errorf("require(%q): %w", name, err)
	}
	realRel, err := filepath.Rel(realRoot, realPath)
	if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) || filepath.IsAbs(realRel) {
		return "", "", fmt.Errorf("require(%q): symlink escapes scripts directory", name)
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", "", fmt.Errorf("require(%q): %w", name, err)
	}
	if info.IsDir() {
		return "", "", fmt.Errorf("require(%q): path is a directory", name)
	}
	if info.Size() > maxModuleSizeBytes {
		return "", "", fmt.Errorf("require(%q): module exceeds %d bytes", name, maxModuleSizeBytes)
	}
	data, err := os.ReadFile(realPath)
	if err != nil {
		return "", "", fmt.Errorf("require(%q): %w", name, err)
	}
	return realPath, string(data), nil
}
