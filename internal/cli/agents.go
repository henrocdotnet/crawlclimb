package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// skillScope selects where a skill is installed: the user's home
// directory, or a project root that is committed with the repository.
type skillScope string

const (
	scopeGlobal skillScope = "global"
	scopeLocal  skillScope = "local"
)

// parseScope reads the scope positional, accepting the obvious aliases.
func parseScope(arg string) (skillScope, error) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "global", "user":
		return scopeGlobal, nil
	case "local", "project":
		return scopeLocal, nil
	}
	return "", usageErrorf("scope must be global or local (aliases: user, project), got %q", arg)
}

// agentDef describes one chat agent that loads "Agent Skills"
// (a <name>/SKILL.md folder).
//
// To add an agent: append an entry whose skills paths are the ones that
// vendor's own documentation names — never guess — and record the URL they
// were read from in doc. globalSkills is relative to $HOME, projectSkills
// to the project root; an agent with no documented project location leaves
// projectSkills nil and is then global-only. dirs/projectDirs are the
// markers that prove the agent is in use, bins the executables it puts on
// PATH. Paths are segments so they join correctly on every OS.
type agentDef struct {
	id            string
	name          string
	dirs          [][]string // home-relative markers (global detection)
	bins          []string   // executables on PATH (global detection)
	projectDirs   [][]string // root-relative markers (local detection)
	globalSkills  []string   // home-relative user-level skills directory
	projectSkills []string   // root-relative project-level skills directory
	doc           string     // vendor documentation both paths came from
}

// Agent home directories named by more than one path in agentDefs.
const (
	dirClaude = ".claude"
	dirAgents = ".agents"
	dirGemini = ".gemini"
	dirCursor = ".cursor"
)

// agentDefs is the single source of truth for agent detection. Every path
// below was confirmed against the vendor documentation in doc.
var agentDefs = []agentDef{
	{
		id:            "claude",
		name:          "Claude Code",
		dirs:          [][]string{{dirClaude}},
		bins:          []string{"claude"},
		projectDirs:   [][]string{{dirClaude}},
		globalSkills:  []string{dirClaude, "skills"},
		projectSkills: []string{dirClaude, "skills"},
		doc:           "https://code.claude.com/docs/en/skills",
	},
	{
		id:          "codex",
		name:        "Codex CLI",
		dirs:        [][]string{{".codex"}},
		bins:        []string{"codex"},
		projectDirs: [][]string{{dirAgents}},
		// OpenAI documents both the user-level and the repository-level
		// location as .agents/skills, so Codex shares the cross-agent tree.
		globalSkills:  []string{dirAgents, "skills"},
		projectSkills: []string{dirAgents, "skills"},
		doc:           "https://learn.chatgpt.com/docs/build-skills",
	},
	{
		id:            "gemini",
		name:          "Gemini CLI",
		dirs:          [][]string{{dirGemini}},
		bins:          []string{"gemini"},
		projectDirs:   [][]string{{dirGemini}},
		globalSkills:  []string{dirGemini, "skills"},
		projectSkills: []string{dirGemini, "skills"},
		doc:           "https://github.com/google-gemini/gemini-cli/blob/main/docs/cli/skills.md",
	},
	{
		id:            "cursor",
		name:          "Cursor",
		dirs:          [][]string{{dirCursor}},
		bins:          []string{"cursor"},
		projectDirs:   [][]string{{dirCursor}},
		globalSkills:  []string{dirCursor, "skills"},
		projectSkills: []string{dirCursor, "skills"},
		doc:           "https://cursor.com/docs/skills",
	},
	{
		id:            "windsurf",
		name:          "Windsurf",
		dirs:          [][]string{{".codeium", "windsurf"}},
		bins:          []string{"windsurf"},
		projectDirs:   [][]string{{".windsurf"}},
		globalSkills:  []string{".codeium", "windsurf", "skills"},
		projectSkills: []string{".windsurf", "skills"},
		doc:           "https://docs.devin.ai/desktop/cascade/skills",
	},
	{
		id:            "copilot",
		name:          "GitHub Copilot CLI",
		dirs:          [][]string{{".copilot"}},
		bins:          []string{"copilot"},
		projectDirs:   [][]string{{".github"}},
		globalSkills:  []string{".copilot", "skills"},
		projectSkills: []string{".github", "skills"},
		doc:           "https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-skills",
	},
	{
		id:            "opencode",
		name:          "OpenCode",
		dirs:          [][]string{{".config", "opencode"}},
		bins:          []string{"opencode"},
		projectDirs:   [][]string{{".opencode"}},
		globalSkills:  []string{".config", "opencode", "skills"},
		projectSkills: []string{".opencode", "skills"},
		doc:           "https://opencode.ai/docs/skills",
	},
	{
		id:          "agents",
		name:        "Cross-agent (.agents)",
		dirs:        [][]string{{dirAgents}},
		projectDirs: [][]string{{dirAgents}},
		// No binary: this is the shared convention Codex, Cursor, Gemini
		// CLI, Copilot CLI and OpenCode all read as a fallback.
		globalSkills:  []string{dirAgents, "skills"},
		projectSkills: []string{dirAgents, "skills"},
		doc:           "https://cursor.com/docs/skills",
	},
}

// agentTarget is a known agent resolved against one scope and base
// directory ($HOME for global, the project root for local).
type agentTarget struct {
	ID        string
	Name      string
	Scope     skillScope
	SkillsDir string
	Doc       string
	Detected  bool
	// Supported is false when the agent documents no skills directory for
	// this scope; such an agent is skipped rather than guessed at.
	Supported bool
}

// agentTargets resolves every known agent against base for scope and
// marks the ones in use. lookPath is injectable for tests; nil means
// exec.LookPath. It is consulted for global scope only — a binary on PATH
// says nothing about this project.
func agentTargets(scope skillScope, base string, lookPath func(string) (string, error)) []agentTarget {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	out := make([]agentTarget, 0, len(agentDefs))
	for _, def := range agentDefs {
		skills, markers := def.globalSkills, def.dirs
		if scope == scopeLocal {
			skills, markers = def.projectSkills, def.projectDirs
		}
		t := agentTarget{ID: def.id, Name: def.name, Scope: scope, Doc: def.doc, Supported: len(skills) > 0}
		if t.Supported {
			t.SkillsDir = joinUnder(base, skills)
			t.Detected = anyDirExists(base, markers) || (scope == scopeGlobal && anyOnPath(def.bins, lookPath))
		}
		out = append(out, t)
	}
	return out
}

// joinUnder joins path segments below base.
func joinUnder(base string, segs []string) string {
	return filepath.Join(append([]string{base}, segs...)...)
}

// anyDirExists reports whether any marker names a directory under base.
func anyDirExists(base string, markers [][]string) bool {
	for _, seg := range markers {
		if info, err := os.Stat(joinUnder(base, seg)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// anyOnPath reports whether lookPath finds any of bins.
func anyOnPath(bins []string, lookPath func(string) (string, error)) bool {
	for _, bin := range bins {
		if _, err := lookPath(bin); err == nil {
			return true
		}
	}
	return false
}

// detectAgents returns only the agents present for this scope, in table
// order.
func detectAgents(scope skillScope, base string, lookPath func(string) (string, error)) []agentTarget {
	var out []agentTarget
	for _, t := range agentTargets(scope, base, lookPath) {
		if t.Detected && t.Supported {
			out = append(out, t)
		}
	}
	return out
}

// supportedAgents returns the agents that have a skills directory in this
// scope, detected or not.
func supportedAgents(targets []agentTarget) []agentTarget {
	var out []agentTarget
	for _, t := range targets {
		if t.Supported {
			out = append(out, t)
		}
	}
	return out
}

// findAgent looks one agent up by id in a resolved set.
func findAgent(targets []agentTarget, id string) (agentTarget, bool) {
	for _, t := range targets {
		if t.ID == id {
			return t, true
		}
	}
	return agentTarget{}, false
}

// agentIDs lists every known agent id, for error messages.
func agentIDs() string {
	ids := make([]string, 0, len(agentDefs))
	for _, def := range agentDefs {
		ids = append(ids, def.id)
	}
	return strings.Join(ids, ", ")
}

// isProjectRoot reports whether dir looks like a repository, which is the
// signal that creating a project skills folder there makes sense.
func isProjectRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}
