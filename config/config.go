// Package config edits literal key paths in shared JSON object files.
package config

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// File caches a snapshot on first lookup. Use a fresh instance to observe
// external edits. Keep Name stable. A File is for sequential use only.
// Writes read a fresh snapshot and replace the file without writer locking.
type File struct {
	Name   string
	root   object
	loaded bool
	err    error
}

// StructureError reports a protected leaf that would lose its structure.
type StructureError struct {
	Path     []string
	Existing string
}

func (e *StructureError) Error() string {
	return fmt.Sprintf("configuration key %q contains %s", strings.Join(e.Path, "."), e.Existing)
}

func (f *File) validate(path []string) error {
	if f.Name == "" {
		return fmt.Errorf("configuration filename is empty")
	}
	if len(path) == 0 {
		return fmt.Errorf("configuration path is empty")
	}
	for _, key := range path {
		if !utf8.ValidString(key) {
			return fmt.Errorf("invalid UTF-8 configuration key")
		}
		if key == "" {
			return fmt.Errorf("empty configuration key")
		}
	}
	return nil
}

// Get returns a decoded value, its presence (true even for null), and any
// read error. JSON numbers are json.Number. Returned values are independent.
func (f *File) Get(path []string) (any, bool, error) {
	if err := f.validate(path); err != nil {
		return nil, false, err
	}
	if !f.loaded {
		f.root, f.err = read(f.Name)
		f.loaded = true
	}
	if f.err != nil {
		return nil, false, f.err
	}
	parent := f.root
	for i, key := range path[:len(path)-1] {
		raw, ok := parent[key]
		if !ok {
			return nil, false, nil
		}
		var err error
		parent, err = parseObject(raw)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %q: %w", f.Name, strings.Join(path[:i+1], "."), err)
		}
	}
	raw, ok := parent[path[len(path)-1]]
	if !ok {
		return nil, false, nil
	}
	value, err := decode(raw)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %q: %w", f.Name, strings.Join(path, "."), err)
	}
	return value, true, nil
}

// Exists reports whether the path is present, including a JSON null.
func (f *File) Exists(path []string) (bool, error) {
	_, ok, err := f.Get(path)
	return ok, err
}

// Set creates missing directories (0700) and parent objects before writing
// a JSON value. New files use mode 0600. Without override,
// objects require objects, arrays require arrays, and arrays containing
// objects or arrays require another such array.
func (f *File) Set(path []string, value any, override bool) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return f.mutate(path, raw, override)
}

// Unset removes a leaf, preserving empty parents. Removing an object or
// an array containing objects or arrays requires override.
func (f *File) Unset(path []string, override bool) error { return f.mutate(path, nil, override) }

func (f *File) mutate(path []string, next json.RawMessage, override bool) error {
	if err := f.validate(path); err != nil {
		return err
	}
	root, err := read(f.Name)
	if err != nil {
		return err
	}
	changed, err := root.edit(path, 0, next, override)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	if changed {
		data, err := json.MarshalIndent(root, "", "  ")
		if err != nil {
			return err
		}
		if err = replace(f.Name, append(data, '\n')); err != nil {
			return err
		}
	}
	f.root, f.loaded, f.err = root, true, nil
	return nil
}
