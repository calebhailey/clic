// Package clictest provides reusable assertions for Clic consumers.
package clictest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/calebhailey/clic"
)

// AssertNoHelpStutters checks every command's rendered usage metadata for
// adjacent repetitions of its mounted name or specification key. It does not
// invoke command handlers or custom help callbacks.
func AssertNoHelpStutters(t testing.TB, cli clic.CLI) {
	t.Helper()
	for _, err := range helpStutters(cli) {
		t.Error(err)
	}
}

func helpStutters(cli clic.CLI) []error {
	if err := cli.Validate(); err != nil {
		return []error{fmt.Errorf("validate CLI: %w", err)}
	}
	var problems []error
	var visit func(clic.Command, []string)
	visit = func(command clic.Command, parent []string) {
		path := append(slices.Clone(parent), command.Name())
		invocation := strings.Join(path, " ")
		meta := command.Meta
		meta.Name = command.Name()
		rendered, err := meta.Render(clic.MetadataTemplateData{
			CLI:     path[0],
			Command: invocation,
		})
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", invocation, err))
		} else {
			for _, usage := range rendered.Usage {
				for _, line := range strings.Split(usage, "\n") {
					words := strings.Fields(line)
					start := 1
					// Repeated names in the canonical path can be intentional.
					if len(words) >= len(path) && slices.Equal(words[:len(path)], path) {
						start = len(path)
					}
					for i := start; i < len(words); i++ {
						word := words[i]
						if word == words[i-1] && (word == command.Name() || word == command.Spec.Key) {
							problems = append(problems, fmt.Errorf("%s: repeated command name %q in usage: %s", invocation, word, strings.TrimSpace(line)))
						}
					}
				}
			}
		}
		for _, child := range command.Commands.Sorted() {
			visit(*child, path)
		}
	}
	visit(cli.Command, nil)
	return problems
}
