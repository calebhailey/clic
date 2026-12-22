package clic

import (
	"bytes"
	"strings"
	"testing"
)

func TestEnvOnlyOption(t *testing.T) {
	var got OptionState
	cli := CLI{Command: Command{
		Meta: CommandMeta{EnvPrefix: "TOOL_"},
		Spec: CommandSpec{Key: "tool", Options: Options{
			"color":  {Meta: OptionMeta{Name: "color", ShortName: "c", EnvOnly: true, Global: true, EnvName: "{{ .EnvPrefix }}COLOR", Description: "Enable color via {{ .EnvName }}.", ShowDefault: true, Default: false}, Spec: OptionSpec{Key: "color", Kind: BoolOption}},
			"secret": {Meta: OptionMeta{EnvOnly: true, EnvName: "SECRET", Hidden: true, Global: true}, Spec: OptionSpec{Key: "secret"}},
		}},
		Commands: Commands{"run": {Spec: CommandSpec{Key: "run", Help: DefaultHelp, Options: Options{
			"mode": {Meta: OptionMeta{EnvName: "MODE", Description: "Output mode."}, Spec: OptionSpec{Key: "mode"}},
		}, Handler: func(e *Execution) error {
			got = e.Options["color"].State
			return nil
		}}}},
	}}
	if r := cli.Run(testExecution(map[string]string{"TOOL_COLOR": "true"}), Arguments{"run"}); r.Error != nil || got != (OptionState{Value: true, Source: OptionSourceEnvironment}) {
		t.Fatalf("environment run: result=%+v state=%+v", r, got)
	}
	if r := cli.Run(testExecution(nil), Arguments{"run"}); r.Error != nil || got != (OptionState{Value: false, Source: OptionSourceDefault}) {
		t.Fatalf("default run: result=%+v state=%+v", r, got)
	}
	for _, args := range []Arguments{{"run", "--color"}, {"run", "-c"}, {"--color", "run"}, {"-c", "run"}} {
		if r := cli.Run(testExecution(nil), args); r.Error == nil || !strings.Contains(r.Error.Error(), "unknown option") {
			t.Errorf("%q: expected unknown option, got %+v", args, r)
		}
	}
	if r := cli.Run(testExecution(map[string]string{"TOOL_COLOR": "invalid"}), Arguments{"run"}); r.Error == nil || !strings.Contains(r.Error.Error(), "TOOL_COLOR") {
		t.Errorf("invalid environment value: %+v", r)
	}
	e := testExecution(map[string]string{"TOOL_COLOR": "true"})
	var out bytes.Buffer
	e.Stdout = &out
	if r := cli.Run(e, Arguments{"run", "--help"}); r.Error != nil {
		t.Fatal(r.Error)
	}
	before, after, ok := strings.Cut(out.String(), "\nENVIRONMENT VARIABLES\n")
	if !ok || !strings.Contains(before, "\nOPTIONS\n") ||
		!strings.Contains(before, "--mode") || !strings.Contains(before, "(env: MODE)") ||
		strings.Contains(before, "TOOL_COLOR") || !strings.Contains(after, "TOOL_COLOR") ||
		!strings.Contains(after, "Enable color via TOOL_COLOR.") || strings.Contains(after, "--") ||
		strings.Contains(after, "SECRET") || strings.Contains(after, "(default: true)") {
		t.Fatalf("unexpected help:\n%s", out.String())
	}
}

func TestEnvOnlyOptionRequiresEnvName(t *testing.T) {
	option := &Option{Meta: OptionMeta{EnvOnly: true}, Spec: OptionSpec{Key: "color"}}
	cli := CLI{Command: Command{Spec: CommandSpec{Key: "tool", Options: Options{"color": option}}}}
	if err := cli.Validate(); err == nil || !strings.Contains(err.Error(), "EnvName") {
		t.Fatalf("Validate() = %v", err)
	}
	option.Meta.EnvName = "{{ .EnvPrefix }}"
	if r := cli.Run(testExecution(nil), nil); r.Error == nil || !strings.Contains(r.Error.Error(), "resolved EnvName") {
		t.Fatalf("Run() = %+v", r)
	}
}
