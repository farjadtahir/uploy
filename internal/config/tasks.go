package config

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// Task is a named list of commands. One command may be written as plain text.
type Task []string

// UnmarshalYAML accepts a single command or a list of them.
func (t *Task) UnmarshalYAML(data []byte) error {
	var one string
	if err := yaml.Unmarshal(data, &one); err == nil {
		*t = Task{one}
		return nil
	}
	var many []string
	if err := yaml.Unmarshal(data, &many); err != nil {
		return fmt.Errorf("a task is a command or a list of commands")
	}
	*t = many
	return nil
}

// imported is all that another file may set. Where to deploy and where messages
// go are only ever read from uploy.yaml itself.
type imported struct {
	Tasks   map[string]Task `yaml:"tasks,omitempty"`
	Hooks   Hooks           `yaml:"hooks,omitempty"`
	Shared  []string        `yaml:"shared,omitempty"`
	Exclude []string        `yaml:"exclude,omitempty"`
}

func importPath(name string) error {
	if name == "" || filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\n\r\x00") ||
		path.Clean(name) != strings.TrimPrefix(name, "./") || name == ".." || strings.HasPrefix(path.Clean(name), "../") {
		return fmt.Errorf("import %q must be a file inside the project, such as deploy/shared.yaml", name)
	}
	return nil
}

// ImportedFiles lists the files that file imports, as paths on this computer.
func ImportedFiles(file string) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var head struct {
		Import []string `yaml:"import"`
	}
	// A file that cannot be read this way cannot be loaded either.
	if yaml.Unmarshal(data, &head) != nil {
		return nil, nil
	}
	var out []string
	for _, name := range head.Import {
		full, err := importFile(filepath.Dir(file), name)
		if err != nil {
			return nil, err
		}
		out = append(out, full)
	}
	return out, nil
}

// importFile finds an import, which a link must not lead out of the project.
func importFile(dir, name string) (string, error) {
	if err := importPath(name); err != nil {
		return "", err
	}
	full := filepath.Join(dir, filepath.FromSlash(name))
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("import %s: %w", name, err)
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("import %s leads outside the project", name)
	}
	return full, nil
}

// assemble adds what is imported and replaces @task with its commands. What the
// file itself says is kept aside, so that saving never copies either into it.
func (c *Config) assemble(file string) error {
	own := *c
	own.Hooks = c.Hooks
	c.written = &own

	tasks := map[string]Task{}
	var hooks Hooks
	var shared, exclude []string
	for _, name := range c.Import {
		full, err := importFile(filepath.Dir(file), name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		var in imported
		if len(bytes.TrimSpace(data)) > 0 {
			if err := yaml.UnmarshalWithOptions(data, &in, yaml.Strict()); err != nil {
				return fmt.Errorf("%s has a mistake (an imported file may set tasks, hooks, shared and exclude):\n%s", name, yaml.FormatError(err, false, true))
			}
		}
		for k, v := range in.Tasks {
			tasks[k] = v
		}
		for _, hook := range HookNames {
			if list := *in.Hooks.List(hook); list != nil {
				*hooks.List(hook) = list
			}
		}
		if in.Shared != nil {
			shared = in.Shared
		}
		exclude = append(exclude, in.Exclude...)
		exclude = append(exclude, "/"+strings.TrimPrefix(name, "./")) // not part of the site
	}
	// What uploy.yaml says itself always wins.
	for k, v := range c.Tasks {
		tasks[k] = v
	}
	for _, hook := range HookNames {
		if list := *c.Hooks.List(hook); list != nil {
			*hooks.List(hook) = list
		}
	}
	if len(tasks) > 0 {
		c.Tasks = tasks
	}
	c.Hooks = hooks
	if c.Shared == nil {
		c.Shared = shared
	}
	if len(exclude) > 0 {
		c.Exclude = append(exclude, c.Exclude...)
	}
	return c.expand()
}

func (c *Config) expand() error {
	for name, task := range c.Tasks {
		if err := ValidName(name); err != nil {
			return fmt.Errorf("task name %q: %w", name, err)
		}
		if len(task) == 0 {
			return fmt.Errorf("task %s has no commands", name)
		}
		for _, command := range task {
			if strings.TrimSpace(command) == "" || strings.HasPrefix(strings.TrimSpace(command), "@") {
				return fmt.Errorf("task %s: each line must be a command; a task cannot call another", name)
			}
		}
	}
	replace := func(where string, list []string) ([]string, error) {
		if !slices.ContainsFunc(list, func(s string) bool { return strings.HasPrefix(s, "@") }) {
			return list, nil
		}
		var out []string
		for _, command := range list {
			if name, ok := strings.CutPrefix(command, "@"); ok {
				task, found := c.Tasks[strings.TrimSpace(name)]
				if !found {
					return nil, fmt.Errorf("%s uses %s, and there is no task with that name", where, command)
				}
				out = append(out, task...)
			} else {
				out = append(out, command)
			}
		}
		return out, nil
	}
	var err error
	for _, hook := range HookNames {
		list := c.Hooks.List(hook)
		if *list, err = replace(hook, *list); err != nil {
			return err
		}
	}
	// Targets are copied, so that the ones to be saved keep @task.
	targets := map[string]*Target{}
	for name, t := range c.Targets {
		if t == nil {
			targets[name] = nil
			continue
		}
		copied := *t
		if t.Hooks != nil {
			copied.Hooks = map[string][]string{}
			for hook, list := range t.Hooks {
				if copied.Hooks[hook], err = replace("target "+name+", "+hook, list); err != nil {
					return err
				}
			}
		}
		targets[name] = &copied
	}
	if c.Targets != nil {
		c.Targets = targets
	}
	return nil
}

// forSaving is the file as a person wrote it, with any change to its targets.
func (c *Config) forSaving() *Config {
	if c.written == nil {
		return c
	}
	out := *c.written
	out.comments = c.comments
	if c.Targets != nil {
		out.Targets = map[string]*Target{}
		for name, t := range c.Targets {
			if original, ok := c.written.Targets[name]; ok && original != nil {
				kept := *t
				kept.Hooks = original.Hooks
				t = &kept
			}
			out.Targets[name] = t
		}
	}
	return &out
}
