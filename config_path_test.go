package clic

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigFileSyntax(t *testing.T) {
	c := siteCLI()
	for _, path := range []string{"site.json", "./site.json", ".config/site.json", "{{ .WorkingDirectory }}/site.json", "{{.UserHome}}/.config/site.json", "dir/name..json"} {
		c.ConfigFiles = []string{path}
		if err := c.Validate(); err != nil {
			t.Errorf("%q: %v", path, err)
		}
	}
	for _, path := range []string{"", " ", ".", "./", "folder/.", "dir/", "../a", "a/../b", "/etc/file", "~/file", `C:\etc\file`, `\\host\dir\file`, `a\..\b`, "{{ .UserHome }}", "{{ .UserHome }}//etc/x", "{{ .UserHome }}/../site", "{{ .Unknown }}/test", "{{ .UserHome | print }}/a", "x/{{ .UserHome }}/a", "{{.UserHome}}/{{.WorkingDirectory}}/a", "{{.UserHome}}file", "{{.WorkingDirectory}/a", "a\x00b"} {
		c.ConfigFiles = []string{"first.json", path}
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "ConfigFiles[1]") {
			t.Errorf("%q: %v", path, err)
		}
	}
}

func TestConfigFileExpansion(t *testing.T) {
	c := siteCLI()
	c.ConfigFiles = []string{"{{ .WorkingDirectory }}/site.json", "{{ .UserHome }}/.config/site.json"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	work, home := t.TempDir(), t.TempDir()
	e := testExecution(nil)
	e.WorkingDirectory = work
	var out bytes.Buffer
	e.Stdout = &out
	run := func(want string, args ...string) {
		t.Helper()
		out.Reset()
		if r := c.Run(e, args); r != (Result{}) || out.String() != want {
			t.Fatalf("%q: %v %q", args, r, out.String())
		}
	}
	// Explicit paths bypass expansion and retain ordinary filesystem semantics.
	override := filepath.Join(home, "override.json")
	run("", "--config", override, "config", "set", "theme", "gold")
	run("gold\n", "config", "get", "theme", "--config", override)
	e.LookupEnv = testExecution(map[string]string{"SITE_CONFIG": override}).LookupEnv
	run("gold\n", "config", "get", "theme")
	e.LookupEnv = nil
	if r := c.Run(e, Arguments{"config", "get", "theme"}); r.Error == nil || !strings.Contains(r.Error.Error(), "Execution.UserHome") {
		t.Fatal(r)
	}
	e.UserHome = home
	e.WorkingDirectory = ""
	if r := c.Run(e, Arguments{"config", "get", "theme"}); r.Error == nil || !strings.Contains(r.Error.Error(), "Execution.WorkingDirectory") {
		t.Fatal(r)
	}
	e.WorkingDirectory = work
	run("", "config", "set", "theme", "light")
	if _, err := os.Stat(filepath.Join(work, "site.json")); err != nil {
		t.Fatal(err)
	}
	e.UserHome = ""
	run("light\n", "config", "get", "theme")
	e.UserHome = home
	c.ConfigFiles = []string{"{{ .UserHome }}/.config/site.json"}
	run("", "config", "unset", "theme")
	if _, err := os.Stat(filepath.Join(home, ".config")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	run("", "config", "set", "theme", "dark")
	if _, err := os.Stat(filepath.Join(home, ".config", "site.json")); err != nil {
		t.Fatal(err)
	}
	c.ConfigFiles = []string{"absent.json", "{{ .UserHome }}/.config/site.json"}
	run("dark\n", "config", "get", "theme")
	e.UserHome = t.TempDir()
	run("system\n", "config", "get", "theme")
}

func TestConfigSetDestination(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		existing, override, blocked bool
		want                        string
	}{
		{name: "create project file", want: "project"},
		{name: "update existing home file", existing: true, want: "home"},
		{name: "explicit override", existing: true, override: true, want: "override"},
		{name: "failed project creation", blocked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := siteCLI()
			c.ConfigFiles = []string{".site/config.json", "{{ .UserHome }}/.config/site/config.json"}
			e := testExecution(nil)
			e.WorkingDirectory, e.UserHome = t.TempDir(), t.TempDir()
			paths := map[string]string{
				"project":  filepath.Join(e.WorkingDirectory, ".site", "config.json"),
				"home":     filepath.Join(e.UserHome, ".config", "site", "config.json"),
				"override": filepath.Join(e.WorkingDirectory, "profile", "config.json"),
			}
			if tc.existing {
				if err := os.MkdirAll(filepath.Dir(paths["home"]), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(paths["home"], []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.blocked {
				// Discovery sees a missing target. Creation fails because the
				// link target ends in a directory separator.
				if err := os.Mkdir(filepath.Dir(paths["project"]), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("missing/", paths["project"]); err != nil {
					t.Skip(err)
				}
			}
			args := Arguments{"config", "set", "theme", "dark"}
			if tc.override {
				args = append(args, "--config", "profile/config.json")
			}
			result := c.Run(e, args)
			if (result.Error != nil) != tc.blocked || (result.ExitCode != 0) != tc.blocked {
				t.Fatal(result)
			}
			for key, path := range paths {
				data, err := os.ReadFile(path)
				switch {
				case key == tc.want:
					if err != nil || !bytes.Contains(data, []byte(`"theme": "dark"`)) {
						t.Errorf("%s: %s %v", key, data, err)
					}
				case key == "home" && tc.existing:
					if err != nil || string(data) != "{}" {
						t.Errorf("unexpected home edit: %s %v", data, err)
					}
				default:
					if !os.IsNotExist(err) {
						t.Errorf("unexpected file %s: %v", path, err)
					}
				}
			}
			if tc.blocked {
				if _, err := os.Stat(filepath.Join(e.UserHome, ".config")); !os.IsNotExist(err) {
					t.Fatal("created home configuration directory")
				}
			}
		})
	}
}
