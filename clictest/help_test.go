package clictest

import (
	"strings"
	"testing"

	"github.com/calebhailey/clic"
)

func TestHelpStutters(t *testing.T) {
	tests := []struct {
		name  string
		mount string
		usage []string
		want  string
	}{
		{name: "spec key", usage: []string{"{{ .Command }} list <path>"}, want: `mycli files list: repeated command name "list" in usage: mycli files list list <path>`},
		{name: "name override", mount: "show", usage: []string{"{{ .Command }} {{ .Name }} <path>"}, want: `mycli files show: repeated command name "show" in usage: mycli files show show <path>`},
		{name: "stable key with override", mount: "show", usage: []string{"{{ .Command }} list list"}, want: `repeated command name "list"`},
		{name: "multiple usages", usage: []string{"{{ .Command }} <path>", "{{ .Command }} list"}, want: `repeated command name "list"`},
		{name: "multiline", usage: []string{"{{ .Command }} <path>\n{{ .Command }} list"}, want: `repeated command name "list"`},
		{name: "clean usage", usage: []string{"{{ .Command }} <path>"}},
		{name: "unrelated repeated words", usage: []string{"{{ .Command }} echo echo"}},
		{name: "same word on separate lines", usage: []string{"{{ .Command }}\nlist <path>"}},
		{name: "canonical path with repeated names", mount: "files", usage: []string{"{{ .Command }} <path>"}},
		{name: "stutter after repeated path", mount: "files", usage: []string{"{{ .Command }} files"}, want: `repeated command name "files"`},
		{name: "no usage"},
		{name: "invalid template", usage: []string{"{{ .Unknown }}"}, want: "render command usage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			leaf := clic.Command{
				Meta: clic.CommandMeta{
					Name:        tt.mount,
					Description: "list list is ordinary prose",
					Usage:       tt.usage,
				},
				Spec: clic.CommandSpec{
					Key: "list",
					Help: func(clic.CommandMeta, *clic.Execution) error {
						t.Fatal("custom help must not be invoked")
						return nil
					},
					Handler: func(*clic.Execution) error {
						t.Fatal("handler must not be invoked")
						return nil
					},
				},
			}
			cli := clic.CLI{
				Command: clic.Command{
					Spec: clic.CommandSpec{Key: "mycli"},
					Commands: clic.MustCommands(clic.Command{
						Spec:     clic.CommandSpec{Key: "files"},
						Commands: clic.MustCommands(leaf),
					}),
				},
			}
			problems := helpStutters(cli)
			if tt.want == "" {
				if len(problems) != 0 {
					t.Fatalf("unexpected problems: %v", problems)
				}
				AssertNoHelpStutters(t, cli)
				return
			}
			if len(problems) != 1 || !strings.Contains(problems[0].Error(), tt.want) {
				t.Fatalf("problems = %v, want one containing %q", problems, tt.want)
			}
		})
	}
}

func TestHelpStuttersInvalidTree(t *testing.T) {
	problems := helpStutters(clic.CLI{})
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "validate CLI") {
		t.Fatalf("expected validation error, got %v", problems)
	}
}
