package clic

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/calebhailey/clic/config"
)

// AutoConfigCommand returns a fresh management command for its parent's
// subtree. Mount it with MustCommands or pass the factory to MustCommandsFrom.
// Customize presentation through Meta and Help, keeping the stable keys and
// built-in operations intact. An ancestor mount suppresses nested mounts.
func AutoConfigCommand() Command {
	command := func(name, description, usage string) *Command {
		return &Command{
			Meta: CommandMeta{Description: description, Usage: []string{"{{ .Command }}" + usage + " [options]"}},
			Spec: CommandSpec{Key: name, Help: DefaultHelp, Options: Options{}},
		}
	}
	flag := func(cmd *Command, key, description string) {
		cmd.Spec.Options[key] = &Option{Spec: OptionSpec{Key: key, Kind: BoolOption}, Meta: OptionMeta{Description: description}}
	}
	root := command("config", "Manage saved configuration.", " <command>")
	root.Spec.kind = autoConfigCommand
	list := command("list", "List configurable settings.", "")
	flag(list, "resolved", "Include saved and effective values.")
	get := command("get", "Print a setting.", " <setting>")
	flag(get, "saved", "Print only the stored value, if present.")
	flag(get, "verbose", "Explain value resolution on stderr.")
	set := command("set", "Save a setting.", " <setting> <value>")
	unset := command("unset", "Remove a saved setting.", " <setting>")
	for _, cmd := range []*Command{set, unset} {
		flag(cmd, "force", "Allow replacing or removing a protected leaf.")
	}
	root.Commands = Commands{"list": list, "get": get, "set": set, "unset": unset}
	return *root
}

// Dispatch before resolving inherited globals or validating application values.
// A damaged setting must not prevent an unrelated inspection or repair.
func (cli CLI) runManagement(e *Execution, m management) Result {
	if e.Options.BoolValue("help") || e.Command.IsNamespace() {
		if err := e.Command.Help(e); err != nil {
			return WarningResult(err)
		}
		return Result{}
	}
	// Only globals declared by this owner can be both addressable here
	// and supplied as flags on this management invocation.
	for address, entry := range m.entries {
		o := entry.option
		if o.Meta.Global && !strings.Contains(address, ".") {
			if arg := e.Options[o.Spec.Key]; arg != nil && arg.State.Source == OptionSourceArgument {
				o.State = arg.State
			}
		}
	}
	if err := cli.manage(e, m); err != nil {
		return WarningResult(err)
	}
	return Result{}
}

func (cli CLI) manage(e *Execution, m management) error {
	entries := m.entries
	action := e.Command.Spec.Key
	args := e.Command.State.Arguments
	want := 1
	switch action {
	case "list":
		want = 0
	case "set":
		want = 2
	}
	if len(args) != want {
		return fmt.Errorf("%s expects %d positional arguments", e.CommandPathString(), want)
	}
	if (action == "list" || action == "get") && e.Stdout == nil {
		return fmt.Errorf("%s requires stdout", e.CommandPathString())
	}
	if action == "list" && !e.Options.BoolValue("resolved") {
		return entries.list(e, nil, false)
	}
	var opt *Option
	if want > 0 {
		entry, ok := entries[args[0]]
		if !ok {
			return fmt.Errorf("unknown setting %q; use %s to see supported settings", args[0], m.listPath)
		}
		opt = entry.option
	}
	file, err := cli.selectFile(e, true, action == "set" || action == "unset")
	if err != nil {
		return err
	}
	switch action {
	case "list":
		return entries.list(e, file, true)
	case "get":
		return getSetting(e, file, opt)
	case "set", "unset":
		force := e.Options.BoolValue("force")
		if action == "unset" {
			return mutationError(opt, file.Unset(opt.configPath(), force))
		}
		value, err := parseSetting(opt, args[1])
		if err != nil {
			return err
		}
		return mutationError(opt, file.Set(opt.configPath(), value, force))
	}
	return fmt.Errorf("unknown configuration action %q", action)
}

func parseSetting(o *Option, text string) (any, error) {
	var value any = text
	switch o.Spec.Kind {
	case BoolOption:
		parsed, err := strconv.ParseBool(text)
		if err != nil {
			return nil, fmt.Errorf("expected a boolean for --%s", o.Name())
		}
		value = parsed
	case StringsOption:
		value = normalizeStringSlice(strings.Split(text, ","))
	}
	copy := *o
	copy.State = OptionState{Value: value, Source: OptionSourceArgument}
	return value, copy.validateValue()
}

func mutationError(o *Option, err error) error {
	var protected *config.StructureError
	if errors.As(err, &protected) {
		return fmt.Errorf("%v, but found %s; use --force to override", o.configTypeError(), protected.Existing)
	}
	return err
}

func display(value any, present bool) string {
	if !present {
		return "<nil>"
	}
	raw, _ := json.Marshal(value) // only decoded JSON or validated option values
	return string(raw)
}

func printValue(w io.Writer, value any) error {
	if s, ok := value.(string); ok {
		_, err := fmt.Fprintln(w, s)
		return err
	}
	return WriteJSON(w, value)
}

func inspect(e *Execution, file *config.File, o *Option, trace *resolutionTrace) error {
	if err := resolveOption(o, e, file, trace); err != nil {
		return err
	}
	return o.validateValue()
}

func getSetting(e *Execution, file *config.File, o *Option) error {
	only := e.Options.BoolValue("saved")
	verbose := e.Options.BoolValue("verbose")
	if only && !verbose {
		value, present, err := saved(o, file)
		if err != nil || !present {
			return err
		}
		return printValue(e.Stdout, value)
	}
	var trace *resolutionTrace
	if verbose {
		if e.Stderr == nil {
			return fmt.Errorf("--verbose requires stderr")
		}
		trace = &resolutionTrace{}
	}
	var err error
	if only {
		// Explain lookups without invoking application validators on raw inspection.
		err = resolveOption(o, e, file, trace)
	} else {
		err = inspect(e, file, o, trace)
	}
	if verbose {
		stored := display(trace.stored, trace.hasStored)
		if trace.storageErr != nil {
			stored = fmt.Sprintf("<error: %v>", trace.storageErr)
		}
		if _, writeErr := fmt.Fprintf(e.Stderr, "default value: %s\nconfig value: %s\nenvironment value: %s\nresolved value: %s\n",
			display(o.Meta.Default, o.Meta.Default != nil), stored, display(trace.env, trace.hasEnv), display(o.State.Value, err == nil)); writeErr != nil {
			return writeErr
		}
		if only {
			if trace.storageErr != nil {
				return trace.storageErr
			}
			if err != nil {
				if _, writeErr := fmt.Fprintln(e.Stderr, err); writeErr != nil {
					return writeErr
				}
			}
			if !trace.hasStored {
				return nil
			}
			return printValue(e.Stdout, trace.stored)
		}
	}
	if err != nil {
		return err
	}
	return printValue(e.Stdout, o.State.Value)
}

func (entries settings) list(e *Execution, file *config.File, resolved bool) error {
	fields := []Field{{"setting", "Setting"}, {"type", "Type"}, {"default", "Default"}}
	if resolved {
		fields = append(fields, Field{"saved", "Saved"}, Field{"resolved", "Resolved"})
	} else {
		fields = append(fields, Field{"description", "Description"})
	}
	columns := make(FieldValues, len(fields))
	for _, address := range slices.Sorted(maps.Keys(entries)) {
		entry := entries[address]
		o := entry.option
		kind := []string{"string", "bool", "strings"}[o.Spec.Kind]
		columns[0] = append(columns[0], address)
		columns[1] = append(columns[1], kind)
		columns[2] = append(columns[2], display(o.Meta.Default, o.Meta.Default != nil))
		if resolved {
			var trace resolutionTrace
			if err := inspect(e, file, o, &trace); err != nil {
				return fmt.Errorf("%s: %w", address, err)
			}
			if trace.storageErr != nil {
				return fmt.Errorf("%s: %w", address, trace.storageErr)
			}
			columns[3] = append(columns[3], display(trace.stored, trace.hasStored))
			columns[4] = append(columns[4], display(o.State.Value, true))
		} else {
			meta, err := o.Meta.Render(entry.context)
			if err != nil {
				return err
			}
			columns[3] = append(columns[3], meta.Description)
		}
	}
	return writeColumnarList(e.Stdout, fields, columns)
}
