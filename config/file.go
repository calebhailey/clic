package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func read(name string) (object, error) {
	// Avoid opening a device or blocking indefinitely on a named pipe.
	info, err := os.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return object{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular configuration file at %q", name)
	}
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return object{}, nil
	}
	if err != nil {
		return nil, err
	}
	root, err := parseRoot(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return root, nil
}

// Resolve the destination before creating the temporary file. Renaming over
// a symlink would replace the link itself. A dangling final link may point
// to a new file, so resolve its parent and follow the link to its target.
func destination(name string) (string, fs.FileMode, error) {
	for {
		info, err := os.Stat(name)
		if err == nil {
			target, err := filepath.EvalSymlinks(name)
			return target, info.Mode().Perm(), err
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", 0, err
		}
		dir, leaf := filepath.Split(name)
		if dir == "" {
			dir = "."
		}
		if leaf == "" {
			return "", 0, fmt.Errorf("expected a configuration filename at %q", name)
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", 0, err
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return "", 0, err
		}
		target, err := os.Readlink(name)
		if errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(dir, leaf), 0600, nil
		}
		if err != nil {
			return "", 0, err
		}
		name = target
		if !filepath.IsAbs(target) {
			name = dir + string(filepath.Separator) + target
		}
	}
}

func replace(name string, data []byte) error {
	target, mode, err := destination(name)
	if err != nil {
		return err
	}
	return writeAtomic(target, data, mode, os.Rename)
}

func writeAtomic(name string, data []byte, mode fs.FileMode, rename func(string, string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(name), ".clic-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return rename(tmp.Name(), name)
}
