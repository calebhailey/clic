package clic

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func siteCLI() CLI {
	options := Options{
		"style": {
			Spec: OptionSpec{Key: "style", Configurable: true, ConfigNamespace: []string{"website"}, ConfigKey: "theme"},
			Meta: OptionMeta{Name: "theme", Default: "system", ShowDefault: true, EnvName: "{{ .EnvPrefix }}THEME", Description: "Style of {{ .Command }}"},
		},
		"verbose": {
			Spec: OptionSpec{Key: "verbose", Configurable: true, Kind: BoolOption},
			Meta: OptionMeta{ShortName: "v", Default: true},
		},
		"tags": {
			Spec: OptionSpec{Key: "tags", Configurable: true, Kind: StringsOption, Separator: ";"},
			Meta: OptionMeta{Default: []string{"one"}, Hidden: true},
		},
		"token": {
			Spec: OptionSpec{Key: "token", Secret: true},
			Meta: OptionMeta{ShowDefault: true, Default: "canary"},
		},
	}
	handler := func(e *Execution) error {
		o := e.Options["style"]
		sources := map[OptionSource]string{
			OptionSourceDefault: "default", OptionSourceConfig: "saved",
			OptionSourceArgument: "argument", OptionSourceEnvironment: "environment",
		}
		_, err := fmt.Fprintf(e.Stdout, "%q %s %t %q %q", o.StringValue(), sources[o.State.Source],
			e.Options.BoolValue("verbose"), e.Options.StringValues("tags"), e.Command.State.Arguments)
		return err
	}
	return CLI{
		ConfigFiles: []string{"site.json", "website.json"},
		Command: Command{
			Meta:     CommandMeta{EnvPrefix: "SITE_"},
			Spec:     CommandSpec{Key: "site", Help: DefaultHelp, Options: options, Handler: handler},
			Commands: MustCommandsFrom(AutoConfigCommand),
		},
	}
}

type scenario struct {
	cli CLI
	dir string
	env map[string]string
}

func newSite(t *testing.T) *scenario {
	return &scenario{siteCLI(), t.TempDir(), map[string]string{}}
}

func (s *scenario) write(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func (s *scenario) run(t *testing.T, fail bool, args ...string) (string, string) {
	t.Helper()
	e := testExecution(s.env)
	var out, diag bytes.Buffer
	e.Stdout, e.Stderr, e.WorkingDirectory = &out, &diag, s.dir
	result := s.cli.Run(e, args)
	if (result.ExitCode != 0) != fail || (result.Error != nil) != fail {
		t.Fatalf("%q: code %d, err %v, stdout %q, stderr %q", args, result.ExitCode, result.Error, out.String(), diag.String())
	}
	if result.Error != nil {
		fmt.Fprintln(&diag, result.Error)
	}
	return out.String(), diag.String()
}

func (s *scenario) expect(t *testing.T, want string, args ...string) {
	t.Helper()
	out, diag := s.run(t, false, args...)
	if out != want || diag != "" {
		t.Fatalf("%q: stdout %q, want %q, stderr %q", args, out, want, diag)
	}
}

func TestAutoResolution(t *testing.T) {
	s := newSite(t)
	s.expect(t, `"system" default true ["one"] []`)
	s.write(t, "website.json", `{"website":{"theme":"dark"},"verbose":false,"tags":[]}`)
	s.expect(t, `"dark" saved false [] []`)
	s.expect(t, `"dark" saved true [] ["false"]`, "--verbose", "false")
	s.expect(t, `"dark" saved true [] []`, "-v=true")
	s.run(t, true, "-v=oops")
	help, _ := s.run(t, false, "--help")
	if strings.Contains(help, "canary") || !strings.Contains(help, "--token") || !strings.Contains(help, "default: dark") || !strings.Contains(help, "config") {
		t.Fatal(help)
	}
	s.env["SITE_THEME"] = "light"
	s.expect(t, `"light" environment false [] []`)
	s.expect(t, `"gold" argument false ["a" "b"] []`, "--theme=gold", "--tags=a;b", "-v=false")
	s.write(t, "site.json", "")
	delete(s.env, "SITE_THEME")
	s.expect(t, `"system" default true ["one"] []`)
	s.write(t, "site.json", "{")
	s.run(t, true)
	s.run(t, true, "config", "get", "theme", "--saved")
	s.run(t, true, "config", "set", "theme", "dark", "--force")
	list, _ := s.run(t, false, "config", "list")
	if !strings.Contains(list, "Style of site") || !strings.Contains(list, "tags") || strings.Contains(list, "token") {
		t.Fatal(list)
	}
	s.env["SITE_CONFIG"] = "website.json"
	s.expect(t, `"dark" saved false [] []`)
	s.run(t, true, "--config", "missing")
	s.expect(t, "", "--config", "custom", "config", "set", "theme", "")
	s.expect(t, `"" saved true ["one"] []`, "--config=custom")
	s.expect(t, "\n", "config", "get", "theme", "--saved", "--config", "custom")
	delete(s.cli.Commands, "config")
	s.run(t, true, "--config=custom")
	s.write(t, "site.json", `{"website":{"theme":"blue"}}`)
	s.expect(t, `"blue" saved true ["one"] []`)
}

func TestAutoCommands(t *testing.T) {
	s := newSite(t)
	s.env["SITE_THEME"] = "light"
	s.expect(t, "", "config", "get", "theme", "--saved")
	s.expect(t, "", "config", "unset", "theme")
	s.run(t, true, "config", "set", "verbose", "nonsense", "--force")
	s.run(t, true, "config", "set", "unknown", "x")
	s.run(t, true, "config", "set", "token", "password")
	s.run(t, true, "config", "set", "theme")
	s.run(t, true, "config", "get", "theme", "--force")
	if files, err := os.ReadDir(s.dir); err != nil || len(files) > 0 {
		t.Fatal(files, err)
	}
	s.expect(t, "", "config", "set", "theme", "dark")
	s.expect(t, "dark\n", "config", "get", "theme", "--saved")
	out, diag := s.run(t, false, "config", "get", "theme", "--verbose")
	if out != "light\n" || diag != "default value: \"system\"\nconfig value: \"dark\"\nenvironment value: \"light\"\nresolved value: \"light\"\n" {
		t.Fatal(out, diag)
	}
	s.expect(t, "", "config", "set", "tags", " alpha, beta ")
	s.expect(t, "[\"alpha\",\"beta\"]\n", "config", "get", "tags")
	s.expect(t, "", "config", "set", "tags", "")
	s.expect(t, "[]\n", "config", "get", "tags")
	list, _ := s.run(t, false, "config", "list", "--resolved")
	if !strings.Contains(list, "Resolved") || !strings.Contains(list, `"dark"`) || !strings.Contains(list, `"light"`) || strings.Index(list, "theme") < strings.Index(list, "tags") {
		t.Fatal(list)
	}
	s.expect(t, "", "config", "unset", "theme")
	s.expect(t, "", "config", "unset", "theme")
	s.expect(t, "light\n", "config", "get", "theme")
}

func TestAutoRepair(t *testing.T) {
	s := newSite(t)
	s.write(t, "site.json", `{"verbose":"oops","website":{"theme":null}}`)
	s.run(t, true)
	s.run(t, true, "config", "get", "verbose")
	s.expect(t, "oops\n", "config", "get", "verbose", "--saved")
	out, diag := s.run(t, false, "config", "get", "verbose", "--saved", "--verbose")
	if out != "oops\n" || !strings.Contains(diag, "expected configuration key") {
		t.Fatal(out, diag)
	}
	s.expect(t, "null\n", "config", "get", "theme", "--saved")
	s.expect(t, `"ok" argument false ["one"] []`, "--theme=ok", "--verbose=false")
	s.expect(t, "", "config", "set", "verbose", "true")
	s.expect(t, "", "config", "unset", "theme")
	s.expect(t, `"system" default true ["one"] []`)
	s.cli.Spec.Options["style"].Spec.Required = true
	s.cli.Spec.Options["style"].Meta.Default = nil
	s.cli.Spec.Options["style"].Meta.Global = true
	s.run(t, true)
	s.run(t, true, "config", "set", "theme", "", "--force")
	s.expect(t, "", "config", "set", "theme", "new")
	s.expect(t, "", "config", "unset", "theme")
	for _, op := range []string{"set", "unset"} {
		s.write(t, "site.json", `{"website":{"theme":{"data":1}}}`)
		args := []string{"config", op, "theme"}
		if op == "set" {
			args = append(args, "new")
		}
		_, msg := s.run(t, true, args...)
		if !strings.Contains(msg, `expected configuration key "website.theme" to contain a string, but found an object; use --force to override`) {
			t.Fatal(msg)
		}
		s.expect(t, "", append(args, "--force")...)
		s.write(t, "site.json", `{"website":null}`)
		s.run(t, true, append(args, "--force")...)
	}
}

func TestAutoComposition(t *testing.T) {
	s := newSite(t)
	child := s.cli.Command
	child.Meta.Name = "website"
	child.Meta.Aliases = []string{"web"}
	child.Meta.Hidden = true
	other := siteCLI().Command
	other.Spec.Key = "other"
	s.cli.Command = Command{Spec: CommandSpec{Key: "host"}, Commands: Commands{"site": &child, "other": &other}, Links: Links{{From: "quick", To: []string{"web"}}}}
	s.env["CONFIG"] = "bad"
	s.env["SITE_CONFIG"] = "bad"
	s.expect(t, "", "web", "config", "set", "theme", "blue")
	s.expect(t, "blue\n", "other", "config", "get", "theme")
	s.expect(t, `"blue" saved true ["one"] []`, "quick")
	manager := AutoConfigCommand()
	s.cli.Commands["config"] = &manager
	// A suppressed command leaves ordinary positional arguments untouched.
	s.expect(t, `"blue" saved true ["one"] ["config" "get" "theme"]`, "website", "config", "get", "theme")
	s.expect(t, "blue\n", "config", "get", "website.theme")
	s.env["SITE_THEME"] = "orange"
	s.expect(t, "orange\n", "config", "get", "website.theme")
	list, _ := s.run(t, false, "config", "list")
	if !strings.Contains(list, "website.theme") || strings.Contains(list, "web.theme") || !strings.Contains(list, "Style of host website") {
		t.Fatal(list)
	}
	if child.Commands["config"] == nil || s.cli.Commands["config"] != &manager || s.cli.Spec.Options["config"] != nil {
		t.Fatal("generation mutated composition")
	}
}

func TestAutoValidation(t *testing.T) {
	for name, change := range map[string]func(*CLI){
		"nil files": func(c *CLI) { c.ConfigFiles = nil },
		"blank":     func(c *CLI) { c.ConfigFiles[0] = "" },
		"secret":    func(c *CLI) { c.Spec.Options["style"].Spec.Secret = true },
		"reserved":  func(c *CLI) { c.Spec.Options["style"].Meta.Name = "config" },
		"dot":       func(c *CLI) { c.Spec.Options["style"].Spec.ConfigKey = "a.b" },
		"segment":   func(c *CLI) { c.Spec.Options["style"].Spec.ConfigNamespace = []string{""} },
		"verbose":   func(c *CLI) { c.Spec.Options["verbose"].Meta.Global = true },
		"force":     func(c *CLI) { c.Spec.Options["style"].Meta.Global = true; c.Spec.Options["style"].Meta.Name = "force" },
		"path":      func(c *CLI) { c.Spec.Options["tags"].Spec.ConfigKey = "website" },
		"kind":      func(c *CLI) { c.Spec.Options["tags"].Spec.ConfigKey = "verbose" },
		"empty suppressed": func(c *CLI) {
			c.Commands["a"] = &Command{Spec: CommandSpec{Key: "a"}, Commands: MustCommands(AutoConfigCommand())}
		},
		"authored": func(c *CLI) {
			c.Commands["custom"] = &Command{Spec: CommandSpec{Key: "custom"}, Meta: CommandMeta{Name: "config"}}
		},
		"alias": func(c *CLI) {
			c.Commands["a"] = &Command{Spec: CommandSpec{Key: "a"}, Meta: CommandMeta{Aliases: []string{"config"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := siteCLI()
			change(&c)
			if err := c.Validate(); err == nil {
				t.Error("expected rejection")
			}
		})
	}
}

func TestConcurrentAutoConfig(t *testing.T) {
	c := siteCLI()
	var group sync.WaitGroup
	for i := 0; i < 10; i++ {
		s := newSite(t)
		s.cli = c
		theme := fmt.Sprintf("theme-%d", i)
		group.Add(1)
		go func() {
			defer group.Done()
			s.expect(t, "", "config", "set", "theme", theme)
			s.expect(t, theme+"\n", "config", "get", "theme")
		}()
	}
	group.Wait()
}

func TestManagedGlobals(t *testing.T) {
	s := newSite(t)
	s.cli.Spec.Options["style"].Meta.Global = true
	s.cli.Commands["run"] = &Command{Spec: CommandSpec{Key: "run", Handler: func(*Execution) error { return nil }}}
	s.env["SITE_THEME"] = "light"
	s.expect(t, "", "config", "set", "theme", "dark")
	s.expect(t, "gold\n", "--theme=gold", "config", "get", "theme")
	s.expect(t, "dark\n", "--theme=gold", "config", "get", "theme", "--saved")
	list, _ := s.run(t, false, "--theme=gold", "config", "list", "--resolved")
	if !strings.Contains(list, `"gold"`) || strings.Count(list, "theme") != 1 {
		t.Fatal(list)
	}
	out, _ := s.run(t, false, "config", "set", "--help")
	if !strings.Contains(out, "site config set <setting> <value>") || !strings.Contains(out, "--force") {
		t.Fatal(out)
	}
}

func TestConfigDisabled(t *testing.T) {
	s := newSite(t)
	delete(s.cli.Commands, "config")
	for _, o := range s.cli.Spec.Options {
		o.Spec.Configurable = false
	}
	s.cli.Spec.Options["config"] = &Option{Spec: OptionSpec{Key: "config"}, Meta: OptionMeta{Global: true}}
	// An unused discovery path must not require an injected home directory.
	s.cli.ConfigFiles = []string{"{{ .UserHome }}/site.json"}
	s.env["SITE_CONFIG"] = "invalid"
	s.expect(t, `"system" default true ["one"] ["config"]`, "--config=app.json", "config")
	s.expect(t, `"system" default false ["one"] []`, "--verbose=false")
	s.cli.Spec.Options["style"].Meta.Name = "foo.bar"
	if err := s.cli.Validate(); err == nil {
		t.Fatal("dot accepted")
	}
}

func TestExplicitSelectorAndRequiredList(t *testing.T) {
	s := newSite(t)
	s.cli.Spec.Options["tags"].Spec.Required = true
	s.env["SITE_CONFIG"] = "override.json"
	s.run(t, true, "config", "set", "tags", ", ", "--force")
	s.expect(t, "", "config", "unset", "tags")
	if files, _ := os.ReadDir(s.dir); len(files) != 0 {
		t.Fatal(files)
	}
	s.expect(t, "", "config", "set", "tags", "one,two")
	s.expect(t, `"system" default true ["one" "two"] []`)
	s.write(t, "override.json", `{"tags":[]}`)
	s.run(t, true)
	s.write(t, "override.json", `{"tags":[{"unrelated":1}]}`)
	_, err := s.run(t, true, "config", "set", "tags", "value", "--force=false")
	if !strings.Contains(err, "array containing objects") {
		t.Fatal(err)
	}
	s.expect(t, "", "config", "set", "tags", "value", "--force")
	s.expect(t, "[\"value\"]\n", "config", "get", "tags", "--saved")
}

func TestSiblingSelectorConflict(t *testing.T) {
	s := newSite(t)
	child := s.cli.Command
	sibling := &Command{Spec: CommandSpec{Key: "app", Options: Options{"config": {Spec: OptionSpec{Key: "config"}, Meta: OptionMeta{Name: "choose"}}}}}
	s.cli.Command = Command{Spec: CommandSpec{Key: "root"}, Commands: Commands{"site": &child, "app": sibling}}
	if err := s.cli.Validate(); err == nil {
		t.Fatal("reserved config key")
	}
	delete(child.Commands, "config")
	if err := s.cli.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestInspectionPrecedence(t *testing.T) {
	s := newSite(t)
	s.write(t, "site.json", `{"website":null}`)
	s.env["SITE_THEME"] = "dark"
	s.expect(t, "dark\n", "config", "get", "theme")
	out, diag := s.run(t, false, "config", "get", "theme", "--verbose")
	if out != "dark\n" || !strings.Contains(diag, "expected a JSON object") {
		t.Fatal(out, diag)
	}
	s.run(t, true, "config", "get", "theme", "--saved", "--verbose")
	delete(s.env, "SITE_THEME")
	s.cli.Spec.Options["style"].Spec.Required = true
	s.write(t, "site.json", `{"website":{"theme":""}}`)
	s.run(t, true, "config", "get", "theme")
	s.run(t, true, "config", "get", "theme", "--verbose")
	s.run(t, true, "config", "list", "--resolved")
	s.expect(t, "\n", "config", "get", "theme", "--saved")
	s.expect(t, "", "config", "set", "theme", "blue")
	s.expect(t, "blue\n", "config", "get", "theme")
}

func TestApplicationHelpOption(t *testing.T) {
	s := newSite(t)
	s.cli.Spec.Help = nil
	s.cli.Spec.Options["help"] = &Option{Spec: OptionSpec{Key: "help", Kind: BoolOption, Configurable: true}}
	s.expect(t, "", "config", "set", "help", "true")
	s.expect(t, `"system" default true ["one"] []`)
}

func TestSelectorFollowsLinks(t *testing.T) {
	s := newSite(t)
	if err := os.MkdirAll(filepath.Join(s.dir, "other", "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other/sub", filepath.Join(s.dir, "link")); err != nil {
		t.Skip(err)
	}
	s.write(t, "site.json", `{"verbose":true}`)
	s.write(t, "other/site.json", `{"verbose":true}`)
	s.expect(t, "", "--config", "link/../site.json", "config", "set", "verbose", "false")
	s.expect(t, "false\n", "--config", "other/site.json", "config", "get", "verbose", "--saved")
	s.expect(t, "true\n", "config", "get", "verbose", "--saved")
}

func TestOptionAndChildShareName(t *testing.T) {
	s := newSite(t)
	// The root option and child share the stable key "style" and mounted name "theme".
	s.cli.Spec.Options["style"].Meta.Global = true
	color := &Option{Spec: OptionSpec{Key: "color", Configurable: true}}
	s.cli.Commands["style"] = &Command{
		Meta: CommandMeta{Name: "theme"},
		Spec: CommandSpec{Key: "style", Options: Options{"color": color}, Handler: func(e *Execution) error {
			_, err := fmt.Fprintln(e.Stdout, e.Options.StringValue("style"), e.Options.StringValue("color"))
			return err
		}},
	}
	if err := s.cli.Validate(); err != nil {
		t.Fatal(err)
	}
	s.expect(t, "", "config", "set", "theme", "dark")
	s.expect(t, "", "config", "set", "theme.color", "blue")
	s.expect(t, "dark\n", "config", "get", "theme")
	s.expect(t, "blue\n", "config", "get", "theme.color")
	s.expect(t, "dark blue\n", "theme")
	s.expect(t, "light blue\n", "--theme", "light", "theme")
	help, _ := s.run(t, false, "--help")
	if !strings.Contains(help, "--theme") || !strings.Contains(help, "\ttheme") {
		t.Fatal(help)
	}
	// The same prefix relationship in storage would require a scalar to be an object.
	color.Spec.ConfigNamespace = []string{"website", "theme"}
	if err := s.cli.Validate(); err == nil || !strings.Contains(err.Error(), "configuration leaf") {
		t.Fatal(err)
	}
	color.Spec.ConfigNamespace = nil
	delete(s.cli.Commands, "config")
	s.expect(t, "light blue\n", "theme", "--theme=light")
}

func TestAutoConfigPresentation(t *testing.T) {
	s := newSite(t)
	manager := AutoConfigCommand()
	manager.Meta.Name = "preferences"
	manager.Meta.Order = 900
	manager.Meta.Aliases = []string{"prefs"}
	manager.Meta.Description = "Site preferences."
	manager.Commands["get"].Meta.Name = "read"
	manager.Commands["get"].Meta.Aliases = []string{"show"}
	manager.Commands["get"].Meta.Order = 999
	manager.Commands["list"].Meta.Name = "keys"
	s.cli.Commands = MustCommands(manager, Command{Spec: CommandSpec{Key: "publish"}})
	s.cli.Links = Links{{From: "lookup", To: []string{"prefs", "show"}}}
	if !manager.IsAutoConfig() || manager.Commands["get"].IsAutoConfig() {
		t.Fatal("unexpected manager identity")
	}
	help, _ := s.run(t, false, "--help")
	if !strings.Contains(help, "Site preferences.") || strings.Index(help, "\tpublish") < 0 || strings.Index(help, "\tpreferences") < strings.Index(help, "\tpublish") {
		t.Fatal(help)
	}
	help, _ = s.run(t, false, "prefs", "--help")
	if !strings.Contains(help, "site preferences <command>") || strings.Index(help, "\tunset") < 0 || strings.Index(help, "\tread") < strings.Index(help, "\tunset") {
		t.Fatal(help)
	}
	s.expect(t, "", "prefs", "set", "theme", "blue")
	for _, args := range [][]string{{"preferences", "read", "theme"}, {"prefs", "show", "theme"}, {"lookup", "theme"}} {
		s.expect(t, "blue\n", args...)
	}
	_, diag := s.run(t, true, "prefs", "show", "unknown")
	if !strings.Contains(diag, "preferences keys") {
		t.Fatal(diag)
	}
	manager.Meta.Hidden = true
	s.cli.Commands["config"] = &manager
	help, _ = s.run(t, false, "--help")
	if strings.Contains(help, "Site preferences.") {
		t.Fatal(help)
	}
	manager.Commands["get"].Spec.Help = func(_ CommandMeta, e *Execution) error {
		_, err := fmt.Fprintln(e.Stdout, "custom help")
		return err
	}
	s.expect(t, "custom help\n", "prefs", "show", "--help")
	fresh := AutoConfigCommand()
	if fresh.Name() != "config" || fresh.Commands["get"].Name() != "get" || fresh.Commands["get"].Spec.Options["saved"] == manager.Commands["get"].Spec.Options["saved"] {
		t.Fatal("shared factory state")
	}
}

func TestSuppressedAutoConfigLinks(t *testing.T) {
	s := newSite(t)
	child := siteCLI().Command
	child.Meta.Name = "website"
	child.Commands["config"].Meta.Name = "preferences"
	child.Links = Links{{From: "lookup", To: []string{"preferences", "get"}}}
	s.cli.Commands["site"] = &child
	s.cli.Links = Links{
		{From: "shortcut", To: []string{"website", "preferences", "get"}},
		{From: "web", To: []string{"website"}},
	}
	prepared, _, err := s.cli.prepare()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := prepared.Link("shortcut"); ok {
		t.Fatal("kept link to suppressed manager")
	}
	if _, ok := prepared.Link("web"); !ok {
		t.Fatal("lost unrelated link")
	}
	if _, ok := prepared.Commands["site"].Link("lookup"); ok {
		t.Fatal("kept nested link")
	}
	if prepared.Commands["site"].Commands["config"] != nil {
		t.Fatal("kept nested manager")
	}
	s.expect(t, "", "config", "set", "website.theme", "gold")
	s.cli.Command = child
	s.expect(t, "gold\n", "lookup", "theme")
}

func TestCustomConfigIsOrdinaryCommand(t *testing.T) {
	s := newSite(t)
	s.cli.ConfigFiles = nil
	custom := Command{Spec: CommandSpec{Key: "config", Handler: func(e *Execution) error {
		_, err := fmt.Fprintln(e.Stdout, "custom")
		return err
	}}}
	s.cli.Commands = MustCommands(custom)
	if custom.IsAutoConfig() {
		t.Fatal("identified by key")
	}
	s.expect(t, "custom\n", "config")
	s.run(t, true, "--config", "file", "config")
}

func TestInvalidManagerMounts(t *testing.T) {
	c := siteCLI()
	second := AutoConfigCommand()
	second.Spec.Key = "alternate"
	c.Commands["alternate"] = &second
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "multiple auto-config") {
		t.Fatal(err)
	}
	c.Commands = MustCommands(second)
	if err := c.Validate(); err == nil {
		t.Fatal("changed implementation key accepted")
	}
	c.Commands = MustCommands(AutoConfigCommand())
	delete(c.Commands["config"].Commands, "set")
	if err := c.Validate(); err == nil {
		t.Fatal("missing action accepted")
	}
	c.Command = AutoConfigCommand()
	if err := c.Validate(); err == nil {
		t.Fatal("accepted manager without parent")
	}
}
