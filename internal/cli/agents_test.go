package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// noLookPath is a PATH lookup that never finds anything, so detection
// depends only on the fake directories.
func noLookPath(string) (string, error) { return "", errors.New("not found") }

// mkDir builds a temp directory containing the given relative dirs.
func mkDir(t *testing.T, dirs ...string) string {
	t.Helper()
	base := t.TempDir()
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(base, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

// mkHome is mkDir named for its use as a fake $HOME.
func mkHome(t *testing.T, dirs ...string) string {
	t.Helper()
	return mkDir(t, dirs...)
}

// withGlobalOnlyAgent appends an agent that documents no project-level
// directory, so the global-only path stays covered even while every real
// agent documents both scopes.
func withGlobalOnlyAgent(t *testing.T) {
	t.Helper()
	orig := agentDefs
	agentDefs = append(append([]agentDef(nil), orig...), agentDef{
		id:           "globalonly",
		name:         "Global Only",
		dirs:         [][]string{{".globalonly"}},
		globalSkills: []string{".globalonly", "skills"},
		doc:          "test-only entry",
	})
	t.Cleanup(func() { agentDefs = orig })
}

func TestAgentTargetsGlobalPaths(t *testing.T) {
	base := mkDir(t)
	want := map[string]string{
		"claude":   ".claude/skills",
		"codex":    ".agents/skills",
		"gemini":   ".gemini/skills",
		"cursor":   ".cursor/skills",
		"windsurf": ".codeium/windsurf/skills",
		"copilot":  ".copilot/skills",
		"opencode": ".config/opencode/skills",
		"agents":   ".agents/skills",
	}
	assertAgentPaths(t, scopeGlobal, base, want)
}

func TestAgentTargetsProjectPaths(t *testing.T) {
	base := mkDir(t)
	want := map[string]string{
		"claude":   ".claude/skills",
		"codex":    ".agents/skills",
		"gemini":   ".gemini/skills",
		"cursor":   ".cursor/skills",
		"windsurf": ".windsurf/skills",
		"copilot":  ".github/skills",
		"opencode": ".opencode/skills",
		"agents":   ".agents/skills",
	}
	assertAgentPaths(t, scopeLocal, base, want)
}

func assertAgentPaths(t *testing.T, scope skillScope, base string, want map[string]string) {
	t.Helper()
	targets := agentTargets(scope, base, noLookPath)
	if len(targets) != len(want) {
		t.Fatalf("got %d agents, want %d", len(targets), len(want))
	}
	for _, tgt := range targets {
		rel, ok := want[tgt.ID]
		if !ok {
			t.Errorf("unexpected agent %q", tgt.ID)
			continue
		}
		if got := filepath.Join(base, filepath.FromSlash(rel)); tgt.SkillsDir != got {
			t.Errorf("%s %s dir = %q, want %q", tgt.ID, scope, tgt.SkillsDir, got)
		}
		if !tgt.Supported || tgt.Doc == "" || tgt.Name == "" || tgt.Scope != scope {
			t.Errorf("%s = %+v", tgt.ID, tgt)
		}
		if tgt.Detected {
			t.Errorf("%s detected in an empty directory", tgt.ID)
		}
	}
}

func TestDetectAgentsGlobalByDirectory(t *testing.T) {
	home := mkHome(t, ".claude", ".config/opencode", ".codeium/windsurf")
	if ids := joinAgentIDs(detectAgents(scopeGlobal, home, noLookPath)); ids != "claude, windsurf, opencode" {
		t.Errorf("detected = %q, want table order claude, windsurf, opencode", ids)
	}
}

func TestDetectAgentsGlobalByBinary(t *testing.T) {
	look := func(name string) (string, error) {
		if name == "gemini" {
			return "/usr/local/bin/gemini", nil
		}
		return "", errors.New("not found")
	}
	got := detectAgents(scopeGlobal, mkHome(t), look)
	if len(got) != 1 || got[0].ID != "gemini" {
		t.Fatalf("detected = %q, want gemini", joinAgentIDs(got))
	}
}

func TestDetectAgentsLocalUsesProjectMarkers(t *testing.T) {
	root := mkDir(t, ".cursor", ".github")
	if ids := joinAgentIDs(detectAgents(scopeLocal, root, noLookPath)); ids != "cursor, copilot" {
		t.Errorf("detected = %q, want cursor, copilot", ids)
	}
}

func TestDetectAgentsLocalIgnoresPATH(t *testing.T) {
	look := func(string) (string, error) { return "/usr/local/bin/claude", nil }
	if got := detectAgents(scopeLocal, mkDir(t), look); len(got) != 0 {
		t.Errorf("a binary on PATH must not mark a project: %q", joinAgentIDs(got))
	}
}

func TestGlobalOnlyAgentIsUnsupportedLocally(t *testing.T) {
	withGlobalOnlyAgent(t)
	local, ok := findAgent(agentTargets(scopeLocal, mkDir(t), noLookPath), "globalonly")
	if !ok {
		t.Fatal("globalonly missing from the local table")
	}
	if local.Supported || local.SkillsDir != "" {
		t.Errorf("global-only agent = %+v, want unsupported with no directory", local)
	}
	global, _ := findAgent(agentTargets(scopeGlobal, mkDir(t), noLookPath), "globalonly")
	if !global.Supported {
		t.Errorf("global-only agent must still be supported globally")
	}
}

func TestDetectAgentsIgnoresFiles(t *testing.T) {
	home := mkHome(t)
	if err := os.WriteFile(filepath.Join(home, ".claude"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectAgents(scopeGlobal, home, noLookPath); len(got) != 0 {
		t.Errorf("a plain file must not count as a marker: %q", joinAgentIDs(got))
	}
}

func TestParseScope(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want skillScope
	}{{"global", scopeGlobal}, {"user", scopeGlobal}, {"GLOBAL", scopeGlobal}, {"local", scopeLocal}, {"project", scopeLocal}} {
		got, err := parseScope(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("parseScope(%q) = %q, %v", tc.in, got, err)
		}
	}
	if _, err := parseScope("sideways"); err == nil || ExitCode(err) != ExitUsage {
		t.Errorf("bad scope err = %v", err)
	}
}

func TestIsProjectRoot(t *testing.T) {
	if isProjectRoot(mkDir(t)) {
		t.Errorf("a bare directory is not a project root")
	}
	if !isProjectRoot(mkDir(t, ".git")) {
		t.Errorf("a .git directory marks a project root")
	}
}

func TestAgentByIDAndSplit(t *testing.T) {
	targets := agentTargets(scopeGlobal, mkHome(t), noLookPath)
	if _, ok := findAgent(targets, "nope"); ok {
		t.Errorf("unknown id resolved")
	}
	if got, ok := findAgent(targets, "copilot"); !ok || got.Name != "GitHub Copilot CLI" {
		t.Errorf("copilot = %+v", got)
	}
	got := splitAgentIDs([]string{"claude,codex", " gemini ", "", ","})
	want := []string{"claude", "codex", "gemini"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestAgentTargetsNilLookPathUsesPATH(t *testing.T) {
	bin := t.TempDir()
	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, tg := range agentTargets(scopeGlobal, mkDir(t), nil) {
		if want := tg.ID == "claude"; tg.Detected != want {
			t.Errorf("%s: detected = %v, want %v", tg.ID, tg.Detected, want)
		}
	}
}
