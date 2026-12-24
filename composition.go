package clic

import (
	"fmt"
	"maps"
	"strings"
)

type setting struct {
	option  *Option
	context MetadataTemplateData
}

type settings map[string]setting

type management struct {
	entries  settings
	listPath string
}

// Canonical mounted paths work for aliases and deep links as well.
type managementIndex map[string]management

type composition struct {
	root             string
	management       managementIndex
	leaves           map[string]setting
	parents          map[string]string
	selectorConflict string
}

// prepare is shared by Validate and Run. Validate authored declarations first,
// then check the generated commands against the same effective-option rules.
func (cli CLI) prepare() (CLI, managementIndex, error) {
	if cli.IsAutoConfig() {
		return cli, nil, fmt.Errorf("AutoConfigCommand must be mounted as a child command")
	}
	if err := validateCommandTree(cli.Command, "entrypoint"); err != nil {
		return cli, nil, err
	}
	for i, candidate := range cli.ConfigFiles {
		if _, err := parseConfigPath(candidate); err != nil {
			return cli, nil, fmt.Errorf("CLI.ConfigFiles[%d] %q: %w", i, candidate, err)
		}
	}
	index := composition{
		root:       cli.Name(),
		management: managementIndex{},
		leaves:     map[string]setting{},
		parents:    map[string]string{},
	}
	root, _, err := index.visit(&cli.Command, cli.Name(), "", "", nil)
	if err != nil {
		return cli, nil, err
	}
	if len(index.management) > 0 {
		if len(cli.ConfigFiles) == 0 {
			return cli, nil, fmt.Errorf("AutoConfigCommand requires a nonempty default filename in CLI.ConfigFiles")
		}
		if index.selectorConflict != "" {
			return cli, nil, fmt.Errorf("option key or name config is reserved by AutoConfigCommand in %q", index.selectorConflict)
		}
		opts := maps.Clone(root.Spec.Options)
		if opts == nil {
			opts = Options{}
		}
		selector := &Option{Spec: OptionSpec{Key: "config", Kind: StringOption}, Meta: OptionMeta{Global: true, Description: "Select a configuration file."}}
		if root.Meta.EnvPrefix != "" {
			selector.Meta.EnvName = "{{ .EnvPrefix }}CONFIG"
		}
		opts["config"] = selector
		root.Spec.Options = opts
		if err := validateCommandTree(*root, "entrypoint"); err != nil {
			return cli, nil, err
		}
	}
	cli.Command = *root
	return cli, index.management, validateOptionTree(cli.Command, nil)
}

func checkID(id string) error {
	if id == "" || strings.Contains(id, ".") {
		return fmt.Errorf("invalid identifier %q: expected a nonempty segment without dots", id)
	}
	return nil
}

func (c *composition) validateIdentifiers(cmd *Command, path string) error {
	for _, id := range append([]string{cmd.Spec.Key, cmd.Name()}, cmd.Meta.Aliases...) {
		if err := checkID(id); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	for _, link := range cmd.Links {
		if err := checkID(link.From); err != nil {
			return err
		}
	}
	for _, opt := range cmd.Spec.Options.Sorted() {
		for _, id := range []string{opt.Spec.Key, opt.Name(), opt.Spec.ConfigKey, opt.Meta.ShortName} {
			if id == "" {
				continue
			}
			if err := checkID(id); err != nil {
				return err
			}
		}
		for _, seg := range opt.Spec.ConfigNamespace {
			if err := checkID(seg); err != nil {
				return err
			}
		}
		if opt.Spec.Key == "config" || opt.Name() == "config" {
			c.selectorConflict = path
		}
	}
	return nil
}

func (c *composition) indexOptions(cmd *Command, path, prefix, relative string, owner settings) (int, error) {
	count := 0
	for _, opt := range cmd.Spec.Options.Sorted() {
		if !opt.Spec.Configurable {
			continue
		}
		count++
		copy, err := copyOptionWithEnvPrefix(opt, prefix)
		if err != nil {
			return 0, err
		}
		entry := setting{option: copy, context: MetadataTemplateData{CLI: c.root, Command: strings.ReplaceAll(path, ".", " ")}}
		if err := c.register(entry); err != nil {
			return 0, err
		}
		if owner != nil {
			address := relative + opt.Name()
			if _, ok := owner[address]; ok {
				return 0, fmt.Errorf("duplicate configuration address %q", address)
			}
			owner[address] = entry
		}
	}
	return count, nil
}

func (c *composition) visit(cmd *Command, path, prefix, relative string, owner settings) (*Command, int, error) {
	if err := c.validateIdentifiers(cmd, path); err != nil {
		return nil, 0, err
	}
	if cmd.Meta.EnvPrefix != "" {
		prefix = cmd.Meta.EnvPrefix
	}
	children := cmd.Commands.Sorted()
	manager, err := c.findManager(children, path)
	if err != nil {
		return nil, 0, err
	}
	active := manager != nil && owner == nil
	if active {
		owner = settings{}
		relative = ""
	}
	count, err := c.indexOptions(cmd, path, prefix, relative, owner)
	if err != nil {
		return nil, 0, err
	}
	// Copy only branches whose mounted children change.
	result := cmd
	clone := func() {
		if result != cmd {
			return
		}
		copy := *cmd
		copy.Commands = maps.Clone(cmd.Commands)
		result = &copy
	}
	for _, child := range children {
		if child == manager {
			if !active {
				clone()
				delete(result.Commands, child.Spec.Key)
			}
			continue
		}
		mounted, n, err := c.visit(child, path+"."+child.Name(), prefix, relative+child.Name()+".", owner)
		if err != nil {
			return nil, 0, err
		}
		count += n
		if mounted != child {
			clone()
			result.Commands[child.Spec.Key] = mounted
		}
	}
	if manager != nil && count == 0 {
		return nil, 0, fmt.Errorf("%s: AutoConfigCommand requires a configurable option in its subtree", path)
	}
	if active {
		base := path + "." + manager.Name()
		m := management{entries: owner, listPath: manager.Name() + " " + manager.Commands["list"].Name()}
		c.management[base] = m
		for _, action := range manager.Commands {
			c.management[base+"."+action.Name()] = m
		}
	}
	if result != cmd {
		result.Links = reachableLinks(result)
	}
	return result, count, nil
}

// Links were validated before composition. Remove only those that lost
// their target when a nested management command was suppressed.
func reachableLinks(cmd *Command) Links {
	var links Links
	for _, link := range cmd.Links {
		target := cmd
		for _, part := range link.To {
			target, _ = target.SubCommand(part)
			if target == nil {
				break
			}
		}
		if target != nil {
			links = append(links, link)
		}
	}
	return links
}

func (c *composition) findManager(children []*Command, path string) (*Command, error) {
	var manager *Command
	for _, child := range children {
		if !child.IsAutoConfig() {
			continue
		}
		if manager != nil {
			return nil, fmt.Errorf("%s: multiple auto-config commands", path)
		}
		manager = child
	}
	if manager == nil {
		return nil, nil
	}
	if manager.Spec.Key != "config" || len(manager.Commands) != 4 {
		return nil, fmt.Errorf("%s: preserve the auto-config command key and its four actions", path)
	}
	if err := c.validateIdentifiers(manager, path); err != nil {
		return nil, err
	}
	for _, key := range []string{"get", "list", "set", "unset"} {
		action := manager.Commands[key]
		if action == nil || action.IsAutoConfig() || len(action.Commands) > 0 {
			return nil, fmt.Errorf("%s: expected auto-config action %q", path, key)
		}
		if err := c.validateIdentifiers(action, path); err != nil {
			return nil, err
		}
	}
	return manager, nil
}

func (c *composition) register(s setting) error {
	parts := s.option.configPath()
	path := strings.Join(parts, ".")
	if prev, ok := c.leaves[path]; ok && prev.option.Spec.Kind != s.option.Spec.Kind {
		return fmt.Errorf("configuration path %q has conflicting types in %s --%s and %s --%s", path, prev.context.Command, prev.option.Name(), s.context.Command, s.option.Name())
	}
	if child, ok := c.parents[path]; ok {
		return fmt.Errorf("configuration leaf %q conflicts with %q", path, child)
	}
	for i := 1; i < len(parts); i++ {
		parent := strings.Join(parts[:i], ".")
		if _, ok := c.leaves[parent]; ok {
			return fmt.Errorf("configuration leaf %q conflicts with %q", parent, path)
		}
		c.parents[parent] = path
	}
	c.leaves[path] = s
	return nil
}
