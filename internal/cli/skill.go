package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func newSkillCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Inspect the bundled agent skill",
		Long: `The crawlclimb binary embeds an Agent Skill (a SKILL.md document)
describing when and how to reach for these commands. Every chat agent that
reads the SKILL.md format can load it.

  list      the known agents, where their skills live, what is installed
  show      print the document to stdout
  path      print an install target without writing anything

Installing is a top-level command: see "crawlclimb install --help".

Examples:
  crawlclimb skill list
  crawlclimb skill list local --json
  crawlclimb skill show > SKILL.md
  crawlclimb skill path global --agent codex`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return usageErrorf("skill needs a subcommand: list, show, path (to install, run `crawlclimb install global`)")
		},
	}
	cmd.AddCommand(newSkillListCmd(app), newSkillShowCmd(app), newSkillPathCmd(app))
	return cmd
}

func newSkillListCmd(app *App) *cobra.Command {
	var o skillOpts
	cmd := &cobra.Command{
		Use:   "list [global|local]",
		Short: "List the chat agents crawlclimb can install into",
		Long: `List every agent crawlclimb knows how to install into: its id (for
--agent), its name, the skills directory documented by that vendor for the
chosen scope, whether the agent was detected, and whether the skill is
installed there. The scope defaults to global; local resolves against
--root (default: the current directory). An agent that documents no
directory for the scope is listed as unsupported there.

Needs no Crawlbase token and writes nothing. --json emits one object per
agent, including the documentation URL the paths came from.

Examples:
  crawlclimb skill list
  crawlclimb skill list local
  crawlclimb skill list --json | jq -r 'select(.detected).agent'
  crawlclimb skill list local --root ../myrepo`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			scope, err := scopeArg(args)
			if err != nil {
				return err
			}
			base, err := app.scopeBase(scope, o.root)
			if err != nil {
				return err
			}
			targets := agentTargets(scope, base, app.lookPath())
			if app.JSON {
				for _, t := range targets {
					if err := app.WriteJSON(map[string]any{
						"ok": true, "agent": t.ID, "name": t.Name, "scope": string(scope),
						"supported": t.Supported, "skills_dir": t.SkillsDir,
						"detected": t.Detected, "installed": t.Supported && skillInstalled(t.SkillsDir),
						"doc": t.Doc,
					}); err != nil {
						return err
					}
				}
				return nil
			}
			var b strings.Builder
			w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tNAME\tSCOPE\tSKILLS_DIR\tDETECTED\tINSTALLED")
			for _, t := range targets {
				dir, detected, installed := t.SkillsDir, yesNo(t.Detected), yesNo(skillInstalled(t.SkillsDir))
				if !t.Supported {
					dir, detected, installed = "(unsupported)", "-", "-"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, scope, dir, detected, installed)
			}
			if err := w.Flush(); err != nil {
				return withCode(ExitRequest, err)
			}
			_, err = app.Stdout.Write([]byte(b.String()))
			return err
		},
	}
	cmd.Flags().StringVar(&o.root, "root", "", "project root for local scope (default: the current directory)")
	return cmd
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// skillInstalled reports whether dir already holds the crawlclimb skill.
func skillInstalled(dir string) bool {
	if dir == "" {
		return false
	}
	path, err := skillTargetPath(dir)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func newSkillShowCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "show [file]",
		Short: "Print the embedded skill or one of its companion files",
		Long: `Print the embedded SKILL.md verbatim on stdout, so it can be piped or
redirected without installing it. Name a companion file to print that
instead: TEST-PROMPT.md is a self-test prompt to paste into a chat agent
after installing. With --json the document is wrapped as
{"ok":true,"file":"…","skill":"…"} to keep the NDJSON contract.

Needs no Crawlbase token.

Examples:
  crawlclimb skill show
  crawlclimb skill show TEST-PROMPT.md
  crawlclimb skill show > .claude/skills/crawlclimb/SKILL.md
  crawlclimb skill show | head -5`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if len(app.SkillMD) == 0 {
				return requestErrorf("no skill embedded in this binary")
			}
			name, data := skillFileName, app.SkillMD
			if len(args) == 1 && args[0] != skillFileName {
				name = args[0]
				var ok bool
				if data, ok = app.SkillFiles[name]; !ok {
					return usageErrorf("no embedded skill file %q (available: %s)", name, strings.Join(skillFileNames(app), ", "))
				}
			}
			if app.JSON {
				return app.WriteJSON(map[string]any{"ok": true, "file": name, "skill": string(data)})
			}
			_, err := app.Stdout.Write(data)
			return err
		},
	}
}

// skillFileNames lists the embedded skill files, SKILL.md first.
func skillFileNames(app *App) []string {
	names := []string{skillFileName}
	extra := make([]string, 0, len(app.SkillFiles))
	for name := range app.SkillFiles {
		extra = append(extra, name)
	}
	sort.Strings(extra)
	return append(names, extra...)
}

func newSkillPathCmd(app *App) *cobra.Command {
	var o skillOpts
	cmd := &cobra.Command{
		Use:   "path [global|local]",
		Short: "Print where `install` would write",
		Long: `Print the absolute paths ` + "`crawlclimb install <scope>`" + ` would write
to, without touching the filesystem and without prompting: one line per
target. The scope defaults to global. Target selection follows --dir, then
--agent, then every detected agent, falling back to Claude Code's location
when nothing is detected.

Needs no Crawlbase token. --json emits {"ok":true,"agent":…,"scope":…,
"path":…} per target.

Examples:
  crawlclimb skill path
  crawlclimb skill path global --agent codex
  crawlclimb skill path local --agent cursor
  diff <(crawlclimb skill show) "$(crawlclimb skill path --agent claude)"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			scope, err := scopeArg(args)
			if err != nil {
				return err
			}
			targets, err := app.skillTargets(scope, o, false)
			if err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, t := range targets {
				path, err := skillTargetPath(t.SkillsDir)
				if err != nil {
					return err
				}
				if seen[path] {
					continue
				}
				seen[path] = true
				if app.JSON {
					if err := app.WriteJSON(map[string]any{"ok": true, "agent": t.ID, "scope": string(scope), "path": path}); err != nil {
						return err
					}
					continue
				}
				fmt.Fprintln(app.Stdout, path)
			}
			return nil
		},
	}
	o.bindTargets(cmd)
	return cmd
}
