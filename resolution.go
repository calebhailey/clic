package clic

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/calebhailey/clic/config"
)

func (o Option) configPath() []string {
	return append(append([]string(nil), o.Spec.ConfigNamespace...), o.ConfigKey())
}

// Resolve the selector independently. A custom --config remains application-owned.
func (cli CLI) selectFile(e *Execution, auto, mutation bool) (*config.File, error) {
	path := func(name string) string {
		if filepath.IsAbs(name) || e.WorkingDirectory == "" {
			return name
		}
		// Keep ".." after symlinks for the filesystem to resolve.
		return e.WorkingDirectory + string(filepath.Separator) + name
	}
	if auto {
		selector := e.Options["config"]
		if err := resolveOption(selector, e, nil, nil); err != nil {
			return nil, err
		}
		if selector.State.Source != OptionSourceUnset {
			if selector.StringValue() == "" {
				return nil, fmt.Errorf("empty --config path")
			}
			file := &config.File{Name: path(selector.StringValue())}
			if !mutation {
				if _, err := os.Stat(file.Name); err != nil {
					return nil, err
				}
			}
			return file, nil
		}
	}
	if !auto && !hasConfigurable(e.Options) {
		return nil, nil
	}
	for _, candidate := range cli.ConfigFiles {
		if candidate == "" {
			return nil, fmt.Errorf("empty configuration filename")
		}
		name := path(candidate)
		if _, err := os.Stat(name); err == nil {
			return &config.File{Name: name}, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if mutation {
		return &config.File{Name: path(cli.ConfigFiles[0])}, nil
	}
	return nil, nil
}

func hasConfigurable(options Options) bool {
	for _, o := range options {
		if o.Spec.Configurable {
			return true
		}
	}
	return false
}

func resolveOptionValues(options Options, e *Execution, file *config.File) error {
	for _, o := range options.Sorted() {
		if err := resolveOption(o, e, file, nil); err != nil {
			return err
		}
	}
	return nil
}

func environment(o *Option, e *Execution) (any, bool, error) {
	if o.Meta.EnvName != "" && e.LookupEnv != nil {
		if text, ok := e.LookupEnv(o.Meta.EnvName); ok {
			value, err := parseOptionValue(o, text)
			if err != nil {
				return text, true, err
			}
			return value, true, nil
		}
	}
	return nil, false, nil
}

func saved(o *Option, file *config.File) (any, bool, error) {
	if !o.Spec.Configurable || file == nil {
		return nil, false, nil
	}
	return file.Get(o.configPath())
}

// A trace collects lower-priority lookups for inspection. Only errors from
// the winning source affect the resolved value.
type resolutionTrace struct {
	env, stored       any
	hasEnv, hasStored bool
	storageErr        error
}

func resolveOption(o *Option, e *Execution, file *config.File, trace *resolutionTrace) error {
	if trace == nil && o.State.Value != nil {
		return nil
	}
	env, found, envErr := environment(o, e)
	var value any
	var present bool
	var err error
	if trace != nil || (!found && o.State.Value == nil) {
		value, present, err = saved(o, file)
	}
	if trace != nil {
		trace.env, trace.hasEnv = env, found
		trace.stored, trace.hasStored, trace.storageErr = value, present, err
	}
	if o.State.Value != nil {
		return nil
	}
	if envErr != nil {
		return envErr
	}
	if found {
		o.State = OptionState{Value: env, Source: OptionSourceEnvironment}
		return nil
	}
	if err != nil {
		return err
	}
	return resolveFallback(o, value, present)
}

func resolveFallback(o *Option, value any, present bool) error {
	if present {
		if items, ok := value.([]any); ok {
			list := make([]string, 0, len(items))
			for _, item := range items {
				s, ok := item.(string)
				if !ok {
					return o.configTypeError()
				}
				list = append(list, s)
			}
			value = list
		}
		if !defaultMatches(o.Spec.Kind, value) {
			return o.configTypeError()
		}
		o.State = OptionState{Value: value, Source: OptionSourceConfig}
	} else if o.Meta.Default != nil {
		v := o.Meta.Default
		if o.Spec.Kind == StringsOption {
			v = normalizeStringSlice(v.([]string))
		}
		o.State = OptionState{Value: v, Source: OptionSourceDefault}
	} else {
		switch o.Spec.Kind {
		case BoolOption:
			o.State.Value = false
		case StringsOption:
			o.State.Value = []string{}
		default:
			o.State.Value = ""
		}
	}
	return nil
}

func (o Option) configTypeError() error {
	return fmt.Errorf("expected configuration key %q to contain %s", strings.Join(o.configPath(), "."), o.expectedType())
}

func (o Option) expectedType() string {
	switch o.Spec.Kind {
	case BoolOption:
		return "a boolean"
	case StringsOption:
		return "an array of strings"
	default:
		return "a string"
	}
}
