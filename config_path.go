package clic

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ConfigFiles accepts a single optional root variable followed by a literal
// relative filename. This is a check for mistakes, not a filesystem sandbox.
type configPath struct {
	root     string
	relative string
}

func parseConfigPath(candidate string) (configPath, error) {
	name := strings.ReplaceAll(candidate, `\`, "/")
	root := ""
	if strings.HasPrefix(name, "{{") {
		token, rest, ok := strings.Cut(name[2:], "}}")
		root = strings.TrimSpace(token)
		if !ok || (root != ".UserHome" && root != ".WorkingDirectory") || !strings.HasPrefix(rest, "/") {
			return configPath{}, fmt.Errorf("expected a leading {{ .UserHome }}/ or {{ .WorkingDirectory }}/")
		}
		name = rest[1:]
	}
	if strings.Contains(name, "{{") || strings.Contains(name, "}}") {
		return configPath{}, fmt.Errorf("template variables are only supported as the first path component")
	}
	if strings.TrimSpace(name) == "" || strings.HasSuffix(name, "/") || filepath.Base(name) == "." || strings.ContainsRune(name, 0) {
		return configPath{}, fmt.Errorf("expected a filename")
	}
	if strings.HasPrefix(name, "~") || strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') || !filepath.IsLocal(name) {
		return configPath{}, fmt.Errorf("expected a relative path")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return configPath{}, fmt.Errorf("parent directory components are not allowed")
		}
	}
	return configPath{root: root, relative: filepath.FromSlash(name)}, nil
}

func (p configPath) expand(e *Execution) (string, error) {
	base := e.WorkingDirectory
	if p.root == ".UserHome" {
		base = e.UserHome
	}
	if p.root != "" && base == "" {
		return "", fmt.Errorf("Execution%s is required for configuration discovery", p.root)
	}
	return relativeTo(base, p.relative), nil
}

// Preserve parent traversal after symlinks in explicit runtime overrides.
func relativeTo(base, name string) string {
	if filepath.IsAbs(name) || base == "" {
		return name
	}
	return base + string(filepath.Separator) + name
}
