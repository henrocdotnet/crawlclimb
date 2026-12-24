package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// skillDirName is the folder created inside a skills directory.
const skillDirName = "crawlclimb"

// skillFileName is the file chat agents load.
const skillFileName = "SKILL.md"

// skillOpts are the target-selection flags shared by install, skill path
// and skill list.
type skillOpts struct {
	dir    string
	root   string
	agents []string
	all    bool
	force  bool
}

// bindTargets registers the agent-selection flags. The backquoted word is
// the value name pflag prints, so it must come first in the usage string.
func (o *skillOpts) bindTargets(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&o.dir, "dir", "", "explicit skills directory (wins over --agent/--all)")
	f.StringArrayVar(&o.agents, "agent", nil, "agent `id`, repeatable or comma-separated (see: crawlclimb skill list)")
	f.BoolVar(&o.all, "all", false, "every detected agent")
	f.StringVar(&o.root, "root", "", "project root for local scope (default: the current directory)")
}

func newInstallCmd(app *App) *cobra.Command {
	var o skillOpts
	cmd := &cobra.Command{
		Use:   "install <global|local>",
		Short: "Install the agent skill for the chat agents on this machine",
		Long: `Write the embedded Agent Skill (SKILL.md) where chat agents look for it.

The scope is required:
  global   the user's own directories, e.g. ~/.claude/skills (alias: user)
  local    the project, e.g. .claude/skills under --root, committed with
           the repository so the team gets it too (alias: project)

Target selection, in order:
  --dir DIR        install exactly there
  --agent ID       those agents; repeatable and comma-separated
  --all            every detected agent
  (nothing)        detect agents: exactly one is used directly, several
                   prompt on a terminal, and with --json or a non-terminal
                   stdin the command exits 2 asking for --agent or --all.
                   In local scope inside a repository the prompt also
                   appears when nothing is detected yet, because the folder
                   is about to be created.

An existing file asks "Overwrite? [y/N]" on a terminal; off a terminal or
with --json it is kept unless --force. Every target is attempted and the
run exits 1 if any of them failed. Targets sharing a directory (Codex and
the .agents convention) are written once. Needs no Crawlbase token.

Examples:
  crawlclimb install global
  crawlclimb install global --agent claude --agent codex --force
  crawlclimb install local
  crawlclimb install local --root ../myrepo --agent cursor --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			scope, err := parseScope(args[0])
			if err != nil {
				return err
			}
			return app.runInstall(scope, o)
		},
	}
	o.bindTargets(cmd)
	cmd.Flags().BoolVar(&o.force, "force", false, "overwrite an existing SKILL.md")
	return cmd
}

// runInstall resolves the targets for scope and writes the skill to each.
func (app *App) runInstall(scope skillScope, o skillOpts) error {
	if len(app.SkillMD) == 0 {
		return requestErrorf("no skill embedded in this binary")
	}
	targets, err := app.skillTargets(scope, o, true)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		app.Summaryf("nothing installed")
		return nil
	}
	seen := map[string]bool{}
	failures, attempted := 0, 0
	for _, t := range targets {
		path := skillTargetPath(t.SkillsDir)
		if seen[path] {
			continue
		}
		seen[path] = true
		attempted++
		force, skip := app.overwriteDecision(path, o.force)
		if skip {
			continue
		}
		ok, err := app.installOne(scope, t.ID, path, force)
		if err != nil {
			return err
		}
		if !ok {
			failures++
		}
	}
	if failures > 0 {
		return silentExit(ExitRequest, fmt.Errorf("%d of %d skill targets failed", failures, attempted))
	}
	return nil
}

// overwriteDecision asks before replacing an existing SKILL.md when a
// person is at the terminal. It returns the force to write with, and skip
// when the answer was no.
func (app *App) overwriteDecision(path string, force bool) (bool, bool) {
	if force || !fileExists(path) || app.JSON || !app.interactive() {
		return force, false
	}
	switch app.confirm(fmt.Sprintf("%s already exists. Overwrite? [y/N]: ", path)) {
	case answerYes:
		return true, false
	case answerNo:
		app.Summaryf("skipped %s", path)
		return false, true
	case answerNoInput:
		// stdin looked like a terminal but carries nothing (/dev/null);
		// fall through to the non-interactive refusal.
	}
	return false, false
}

// installOne writes the skill to path and reports it. ok is false when
// the write failed (already reported); err is a failed stdout write.
func (app *App) installOne(scope skillScope, agent, path string, force bool) (bool, error) {
	if err := writeSkillDir(path, app.SkillMD, app.SkillFiles, force); err != nil {
		app.Errorf("%v", err)
		if app.JSON {
			_ = app.WriteJSON(skillInstallJSON{OK: false, Agent: agent, Scope: string(scope), Path: path, Error: err.Error()})
		}
		return false, nil
	}
	if app.JSON {
		return true, app.WriteJSON(skillInstallJSON{OK: true, Agent: agent, Scope: string(scope), Path: path})
	}
	fmt.Fprintf(app.Stdout, "Installed skill to %s\n", path)
	return true, nil
}

// skillInstallJSON is one --json line of an install run.
type skillInstallJSON struct {
	OK    bool   `json:"ok"`
	Agent string `json:"agent,omitempty"`
	Scope string `json:"scope"`
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
}

// answer is the outcome of a yes/no prompt.
type answer int

const (
	answerNo      answer = iota // anything but y/yes
	answerYes                   // y or yes
	answerNoInput               // stdin yielded nothing at all (EOF)
)

// confirm asks a yes/no question on stderr and reads the answer from
// stdin. Anything but y/yes is "no"; an immediate EOF is reported
// separately so the caller can treat stdin as non-interactive.
func (app *App) confirm(question string) answer {
	fmt.Fprint(app.Stderr, question)
	line, err := app.readLine()
	text := strings.ToLower(strings.TrimSpace(line))
	if err != nil && text == "" {
		fmt.Fprintln(app.Stderr)
		return answerNoInput
	}
	if text == "y" || text == "yes" {
		return answerYes
	}
	return answerNo
}

// fileExists reports whether path names an existing file.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writeSkillDir writes SKILL.md to path and every companion file beside
// it. The clobber check applies to SKILL.md only: companions are always
// refreshed together with it, because they document the same version.
func writeSkillDir(path string, md []byte, files map[string][]byte, force bool) error {
	if err := writeSkillFile(path, md, force); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), files[name], 0o644); err != nil {
			return fmt.Errorf("write %s: %w", filepath.Join(dir, name), err)
		}
	}
	return nil
}

// writeSkillFile writes data to path, refusing to clobber unless force.
func writeSkillFile(path string, data []byte, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists: pass --force to overwrite it", path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// scopeBase resolves the directory a scope's paths hang off: $HOME for
// global, the project root (--root, default the working directory) for
// local.
func (app *App) scopeBase(scope skillScope, root string) (string, error) {
	if scope == scopeLocal {
		if root == "" {
			root = "."
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return "", usageErrorf("cannot resolve --root %q: %v", root, err)
		}
		if info, err := os.Stat(abs); err != nil || !info.IsDir() {
			return "", usageErrorf("--root %s is not a directory", abs)
		}
		return abs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", usageErrorf("cannot determine the home directory (%v): pass --dir", err)
	}
	return home, nil
}

// skillTargets resolves which directories to act on. prompt enables the
// interactive picker (install only); path and list never prompt.
func (app *App) skillTargets(scope skillScope, o skillOpts, prompt bool) ([]agentTarget, error) {
	if o.dir != "" {
		return []agentTarget{{ID: "", Name: "directory", Scope: scope, SkillsDir: o.dir, Supported: true}}, nil
	}
	base, err := app.scopeBase(scope, o.root)
	if err != nil {
		return nil, err
	}
	all := agentTargets(scope, base, app.lookPath())
	if ids := splitAgentIDs(o.agents); len(ids) > 0 {
		return namedTargets(all, ids, scope)
	}
	detected := detectAgents(scope, base, app.lookPath())
	switch {
	case len(detected) == 0 && o.all:
		return nil, app.noAgentsError(scope, base)
	case len(detected) == 0:
		return app.undetectedTargets(scope, base, all, prompt)
	case len(detected) == 1 || o.all || !prompt:
		return detected, nil
	case app.JSON || !app.interactive():
		return nil, usageErrorf("several agents detected (%s): pass --agent <id> or --all", joinAgentIDs(detected))
	}
	return app.pickAgents(detected)
}

// namedTargets resolves --agent ids, rejecting unknown ones and agents
// with no skills directory in this scope.
func namedTargets(all []agentTarget, ids []string, scope skillScope) ([]agentTarget, error) {
	out := make([]agentTarget, 0, len(ids))
	for _, id := range ids {
		t, ok := findAgent(all, id)
		if !ok {
			return nil, usageErrorf("unknown agent %q: valid ids are %s", id, agentIDs())
		}
		if !t.Supported {
			return nil, usageErrorf("agent %q documents no %s skills directory: install it with `crawlclimb install global --agent %s`", id, scope, id)
		}
		out = append(out, t)
	}
	return out, nil
}

// undetectedTargets handles a scope where no agent was found: path and
// list fall back to Claude Code; install offers a picker inside a
// repository and otherwise refuses.
func (app *App) undetectedTargets(scope skillScope, base string, all []agentTarget, prompt bool) ([]agentTarget, error) {
	if !prompt {
		if t, ok := findAgent(all, "claude"); ok {
			return []agentTarget{t}, nil
		}
		return nil, app.noAgentsError(scope, base)
	}
	// In a repository the local folder does not exist yet by definition, so
	// offer the choice of where to create it instead of refusing.
	if scope == scopeLocal && isProjectRoot(base) && !app.JSON && app.interactive() {
		return app.pickAgents(supportedAgents(all))
	}
	return nil, app.noAgentsError(scope, base)
}

// noAgentsError explains that detection came up empty.
func (app *App) noAgentsError(scope skillScope, base string) error {
	if scope == scopeLocal {
		return requestErrorf("no agent folder found in %s: pass --agent <id> (one of %s), or --dir <skills directory>", base, agentIDs())
	}
	return requestErrorf("no chat agent detected: pass --dir <skills directory>, or --agent with one of %s", agentIDs())
}

// pickAgents renders the numbered menu on stderr (stdout stays payload)
// and parses the answer. A nil slice with a nil error means "aborted".
func (app *App) pickAgents(choices []agentTarget) ([]agentTarget, error) {
	for i, t := range choices {
		fmt.Fprintf(app.Stderr, "%d) %-22s %s\n", i+1, t.Name, t.SkillsDir)
	}
	fmt.Fprint(app.Stderr, "Install to [1,2 | all | q]: ")
	line, err := app.readLine()
	if err != nil && strings.TrimSpace(line) == "" {
		// stdin looked like a terminal (a character device) but carries
		// nothing — /dev/null, for instance. Treat it as non-interactive.
		return nil, usageErrorf("several agents available (%s): pass --agent <id> or --all", joinAgentIDs(choices))
	}
	choice := strings.TrimSpace(line)
	switch strings.ToLower(choice) {
	case "", "q", "quit", "n", "no":
		return nil, nil
	case "all", "a", "*":
		return choices, nil
	}
	var out []agentTarget
	for _, field := range strings.FieldsFunc(choice, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > len(choices) {
			return nil, usageErrorf("invalid selection %q: enter numbers from 1 to %d, all, or q", field, len(choices))
		}
		out = append(out, choices[n-1])
	}
	return out, nil
}

// splitAgentIDs flattens repeated and comma-separated --agent values.
func splitAgentIDs(values []string) []string {
	var out []string
	for _, v := range values {
		for _, id := range strings.Split(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

// joinAgentIDs lists target ids for messages.
func joinAgentIDs(targets []agentTarget) string {
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, ", ")
}

// skillTargetPath resolves <dir>/crawlclimb/SKILL.md to an absolute path,
// keeping the relative one if the working directory cannot be read.
func skillTargetPath(dir string) string {
	target := filepath.Join(dir, skillDirName, skillFileName)
	if abs, err := filepath.Abs(target); err == nil {
		return abs
	}
	return target
}

// scopeArg reads the optional scope positional, defaulting to global.
func scopeArg(args []string) (skillScope, error) {
	if len(args) == 0 {
		return scopeGlobal, nil
	}
	return parseScope(args[0])
}
