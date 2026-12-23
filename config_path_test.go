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
