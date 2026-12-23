package clic

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestValidatorPrecedenceAndOrder(t *testing.T) {
	s := newSite(t)
	opt := s.cli.Spec.Options["style"]
	rejected := errors.New("unsupported theme")
	var calls []string
	var source OptionSource
	opt.Spec.Validator = func(o Option) error {
		source = o.State.Source
		calls = append(calls, o.StringValue())
		if o.StringValue() == "bad" {
			return rejected
		}
		return nil
	}
	s.cli.Spec.Validator = func(*Execution) error { calls = append(calls, "command"); return nil }
	s.cli.Spec.Handler = func(*Execution) error { calls = append(calls, "handler"); return nil }
	check := func(value string, want OptionSource, args ...string) {
		t.Helper()
		calls = nil
		s.expect(t, "", args...)
		if !slices.Equal(calls, []string{value, "command", "handler"}) || source != want {
			t.Fatal(calls, source)
		}
	}
	check("system", OptionSourceDefault)
	s.write(t, "site.json", `{"website":{"theme":"dark"}}`)
	check("dark", OptionSourceConfig)
	s.write(t, "site.json", `{"website":{"theme":"bad"}}`)
	s.env["SITE_THEME"] = "light"
	check("light", OptionSourceEnvironment)
	s.env["SITE_THEME"] = "bad"
	check("gold", OptionSourceArgument, "--theme=gold")
	for _, args := range []Arguments{{"--theme=bad"}, nil} {
		calls = nil
		_, diag := s.run(t, true, args...)
		if !slices.Equal(calls, []string{"bad"}) || !strings.Contains(diag, "--theme: unsupported theme") {
			t.Fatal(calls, diag)
		}
	}
	delete(s.env, "SITE_THEME")
	s.run(t, true)
	s.run(t, true, "config", "get", "theme")
	s.run(t, true, "config", "list", "--resolved")
	calls = nil
	s.run(t, false, "--help")
	s.run(t, false, "config", "list")
	s.expect(t, "bad\n", "config", "get", "theme", "--saved")
	s.run(t, false, "config", "get", "theme", "--saved", "--verbose")
	s.expect(t, "", "config", "unset", "theme")
	if len(calls) != 0 {
		t.Fatal(calls)
	}
	opt.Meta.Default = "bad"
	if err := s.cli.Validate(); !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	check("dark", OptionSourceArgument, "--theme=dark")
}

func TestValidatorBeforeSet(t *testing.T) {
	s := newSite(t)
	s.cli.ConfigFiles = []string{"nested/site.json"}
	o := s.cli.Spec.Options["style"]
	o.Meta.Default = nil
	calls := 0
	o.Spec.Validator = func(opt Option) error {
		calls++
		if opt.State.Source != OptionSourceArgument {
			t.Fatal(opt.State)
		}
		if opt.StringValue() != "dark" {
			return errors.New("expected dark")
		}
		return nil
	}
	s.run(t, false)
	if calls != 0 {
		t.Fatal("validated implicit zero")
	}
	s.run(t, true, "--theme=")
	o.Spec.Required = true
	s.run(t, true, "config", "set", "theme", "")
	if calls != 1 {
		t.Fatal("required check should precede validator", calls)
	}
	s.run(t, true, "config", "set", "theme", "bad", "--force")
	if _, err := os.Stat(filepath.Join(s.dir, "nested")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	s.expect(t, "", "config", "set", "theme", "dark")
	s.run(t, true, "config", "set", "theme", "bad", "--force")
	s.expect(t, "dark\n", "config", "get", "theme", "--saved")
}

func TestValidatorSnapshotAndNormalizedDefault(t *testing.T) {
	s := newSite(t)
	opt := s.cli.Spec.Options["tags"]
	opt.Meta.Default = []string{" one ", ""}
	opt.Spec.ConfigNamespace = []string{"items"}
	opt.Spec.Validator = func(o Option) error {
		if !slices.Equal(o.StringSliceValue(), []string{"one"}) {
			t.Fatal(o.State)
		}
		o.StringSliceValue()[0] = "changed"
		o.Spec.ConfigNamespace[0] = "changed"
		o.Meta.Default.([]string)[0] = "changed"
		return nil
	}
	if err := s.cli.Validate(); err != nil {
		t.Fatal(err)
	}
	s.expect(t, `"system" default true ["one"] []`)
	s.expect(t, "", "config", "set", "tags", " one, ")
	s.expect(t, "[\"one\"]\n", "config", "get", "tags", "--saved")
	if opt.Meta.Default.([]string)[0] != " one " || opt.Spec.ConfigNamespace[0] != "items" {
		t.Fatal(opt)
	}
}
