package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// newSkillHarness wires a harness to a fake home with hermetic agent
// detection (no PATH lookups).
func newSkillHarness(t *testing.T, home, stdin string) *storageHarness {
	t.Helper()
	h := newStorageHarness(t, stdin)
	t.Setenv("HOME", home)
	h.app.LookPath = noLookPath
	return h
}

// skillPathIn is the file an install writes under dir.
func skillPathIn(dir string) string { return filepath.Join(dir, "crawlclimb", "SKILL.md") }

// ---- scope handling ----

func TestInstallScopeArgument(t *testing.T) {
	for _, args := range [][]string{
		{"install"},
		{"install", "sideways"},
		{"install", "global", "extra"},
	} {
		h := newSkillHarness(t, mkHome(t, ".claude"), "")
		if code := h.run(args...); code != ExitUsage {
			t.Errorf("%v: exit = %d, want %d", args, code, ExitUsage)
		}
	}
}

func TestInstallUserAlias(t *testing.T) {
	home := mkHome(t, ".claude")
	h := newSkillHarness(t, home, "")
	if code := h.run("install", "user"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if _, err := os.Stat(skillPathIn(filepath.Join(home, ".claude", "skills"))); err != nil {
		t.Fatalf("not installed: %v", err)
	}
}

// ---- global scope ----

func TestInstallGlobalDir(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	dir := t.TempDir()

	if code := h.run("install", "global", "--dir", dir); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	target := skillPathIn(dir)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != testSkillMD {
		t.Errorf("file = %q", data)
	}
	if got := h.stdout.String(); got != "Installed skill to "+target+"\n" {
		t.Errorf("stdout = %q", got)
	}
	info, err := os.Stat(filepath.Dir(target))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o755 {
		t.Errorf("dir perm = %o, want 755", perm)
	}
}

func TestInstallGlobalJSON(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	dir := t.TempDir()

	if code := h.run("--json", "install", "global", "--dir", dir); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["scope"] != "global" || m["path"] != skillPathIn(dir) {
		t.Errorf("envelope = %v", m)
	}
}

func TestInstallRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	target := skillPathIn(dir)
	writeExisting(t, target)

	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "global", "--dir", dir); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "--force") || !strings.Contains(h.stderr.String(), target) {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if data, _ := os.ReadFile(target); string(data) != "old\n" {
		t.Errorf("file was overwritten: %q", data)
	}
}

func TestInstallForce(t *testing.T) {
	dir := t.TempDir()
	target := skillPathIn(dir)
	writeExisting(t, target)

	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "global", "--dir", dir, "--force"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if data, _ := os.ReadFile(target); string(data) != testSkillMD {
		t.Errorf("file = %q", data)
	}
}

func writeExisting(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallGlobalSingleDetectedAgent(t *testing.T) {
	home := mkHome(t, ".claude")
	h := newSkillHarness(t, home, "")

	if code := h.run("install", "global"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	target := skillPathIn(filepath.Join(home, ".claude", "skills"))
	if got := h.stdout.String(); got != "Installed skill to "+target+"\n" {
		t.Errorf("stdout = %q", got)
	}
}

func TestInstallGlobalNamedAgents(t *testing.T) {
	home := mkHome(t)
	h := newSkillHarness(t, home, "")

	if code := h.run("--json", "install", "global", "--agent", "claude,gemini"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	lines := decodeLines(t, h.stdout.String())
	if len(lines) != 2 || lines[0]["agent"] != "claude" || lines[1]["agent"] != "gemini" {
		t.Fatalf("lines = %v", lines)
	}
	for _, rel := range []string{".claude/skills", ".gemini/skills"} {
		if _, err := os.Stat(skillPathIn(filepath.Join(home, filepath.FromSlash(rel)))); err != nil {
			t.Errorf("not installed under %s: %v", rel, err)
		}
	}
}

func TestInstallUnknownAgent(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "global", "--agent", "emacs"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(h.stderr.String(), "unknown agent \"emacs\"") || !strings.Contains(h.stderr.String(), "claude") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallAll(t *testing.T) {
	h := newSkillHarness(t, mkHome(t, ".claude", ".gemini"), "")
	if code := h.run("install", "global", "--all"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if n := strings.Count(h.stdout.String(), "Installed skill to "); n != 2 {
		t.Errorf("stdout = %q, want 2 install lines", h.stdout.String())
	}
}

func TestInstallSharedDirectoryWrittenOnce(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "global", "--agent", "codex,agents"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	// Codex's documented user-level directory is the shared ~/.agents/skills.
	if n := strings.Count(h.stdout.String(), "Installed skill to "); n != 1 {
		t.Errorf("stdout = %q, want a single install line", h.stdout.String())
	}
}

func TestInstallSeveralDetectedNonInteractive(t *testing.T) {
	h := newSkillHarness(t, mkHome(t, ".claude", ".cursor"), "")
	if code := h.run("install", "global"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(h.stderr.String(), "--agent") || !strings.Contains(h.stderr.String(), "claude, cursor") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallSeveralDetectedJSONNeverPrompts(t *testing.T) {
	h := newSkillHarness(t, mkHome(t, ".claude", ".cursor"), "1\n")
	h.app.IsTerminal = func() bool { return true }
	if code := h.run("--json", "install", "global"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if strings.Contains(h.stderr.String(), "Install to [") {
		t.Errorf("--json must not prompt: %q", h.stderr.String())
	}
}

func TestInstallPicker(t *testing.T) {
	home := mkHome(t, ".claude", ".cursor")
	h := newSkillHarness(t, home, "2\n")
	h.app.IsTerminal = func() bool { return true }

	if code := h.run("install", "global"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "1) Claude Code") || !strings.Contains(h.stderr.String(), "Install to [1,2 | all | q]: ") {
		t.Errorf("menu = %q", h.stderr.String())
	}
	if _, err := os.Stat(skillPathIn(filepath.Join(home, ".cursor", "skills"))); err != nil {
		t.Errorf("selection 2 was not installed: %v", err)
	}
	if _, err := os.Stat(skillPathIn(filepath.Join(home, ".claude", "skills"))); err == nil {
		t.Errorf("selection 1 was installed although it was not chosen")
	}
}

func TestInstallPickerAll(t *testing.T) {
	h := newSkillHarness(t, mkHome(t, ".claude", ".cursor"), "all\n")
	h.app.IsTerminal = func() bool { return true }

	if code := h.run("install", "global"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if n := strings.Count(h.stdout.String(), "Installed skill to "); n != 2 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestInstallPickerQuit(t *testing.T) {
	home := mkHome(t, ".claude", ".cursor")
	h := newSkillHarness(t, home, "q\n")
	h.app.IsTerminal = func() bool { return true }

	if code := h.run("install", "global"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if h.stdout.String() != "" {
		t.Errorf("stdout = %q, want nothing installed", h.stdout.String())
	}
}

func TestInstallPickerInvalidSelection(t *testing.T) {
	h := newSkillHarness(t, mkHome(t, ".claude", ".cursor"), "7\n")
	h.app.IsTerminal = func() bool { return true }

	if code := h.run("install", "global"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(h.stderr.String(), "invalid selection") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallNoAgentDetected(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "global"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "--dir") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallPartialFailure(t *testing.T) {
	home := mkHome(t, ".claude", ".gemini")
	blocked := skillPathIn(filepath.Join(home, ".claude", "skills"))
	writeExisting(t, blocked)

	h := newSkillHarness(t, home, "")
	if code := h.run("install", "global", "--all"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "--force") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if _, err := os.Stat(skillPathIn(filepath.Join(home, ".gemini", "skills"))); err != nil {
		t.Errorf("gemini was skipped after the claude failure: %v", err)
	}
	if data, _ := os.ReadFile(blocked); string(data) != "old\n" {
		t.Errorf("blocked file = %q", data)
	}
}

func TestInstallNoEmbeddedSkill(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	h.app.SkillMD = nil
	if code := h.run("install", "global", "--dir", t.TempDir()); code != ExitRequest {
		t.Errorf("exit = %d, want %d", code, ExitRequest)
	}
}

// ---- local scope ----

func TestInstallLocalDetectedAgent(t *testing.T) {
	root := mkDir(t, ".cursor")
	h := newSkillHarness(t, mkHome(t, ".claude"), "")

	if code := h.run("--json", "install", "local", "--root", root); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["agent"] != "cursor" || m["scope"] != "local" {
		t.Fatalf("envelope = %v", m)
	}
	if m["path"] != skillPathIn(filepath.Join(root, ".cursor", "skills")) {
		t.Errorf("path = %v", m["path"])
	}
}

func TestInstallLocalNamedAgentUsesProjectPath(t *testing.T) {
	root := mkDir(t)
	h := newSkillHarness(t, mkHome(t), "")

	if code := h.run("install", "local", "--root", root, "--agent", "copilot"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	// Copilot's project directory is .github/skills, not ~/.copilot/skills.
	want := skillPathIn(filepath.Join(root, ".github", "skills"))
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("not installed at %s: %v", want, err)
	}
}

func TestInstallLocalGlobalOnlyAgentRefused(t *testing.T) {
	withGlobalOnlyAgent(t)
	root := mkDir(t)
	h := newSkillHarness(t, mkHome(t), "")

	if code := h.run("install", "local", "--root", root, "--agent", "globalonly"); code != ExitUsage {
		t.Fatalf("exit = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(h.stderr.String(), "documents no local skills directory") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallLocalGlobalOnlyAgentOmittedFromAll(t *testing.T) {
	withGlobalOnlyAgent(t)
	root := mkDir(t, ".globalonly", ".cursor")
	h := newSkillHarness(t, mkHome(t), "")

	if code := h.run("install", "local", "--root", root, "--all"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if n := strings.Count(h.stdout.String(), "Installed skill to "); n != 1 {
		t.Errorf("stdout = %q, want only the cursor install", h.stdout.String())
	}
}

func TestInstallLocalGitFallbackPicker(t *testing.T) {
	root := mkDir(t, ".git")
	h := newSkillHarness(t, mkHome(t), "1\n")
	h.app.IsTerminal = func() bool { return true }

	if code := h.run("install", "local", "--root", root); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "1) Claude Code") {
		t.Errorf("menu = %q", h.stderr.String())
	}
	if _, err := os.Stat(skillPathIn(filepath.Join(root, ".claude", "skills"))); err != nil {
		t.Errorf("first choice not installed: %v", err)
	}
}

func TestInstallLocalGitFallbackNeedsTerminal(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "local", "--root", mkDir(t, ".git")); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "--agent") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallLocalNoProjectNoAgents(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	h.app.IsTerminal = func() bool { return true }
	if code := h.run("install", "local", "--root", mkDir(t)); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
}

func TestInstallLocalBadRoot(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "local", "--root", filepath.Join(t.TempDir(), "nope")); code != ExitUsage {
		t.Errorf("exit = %d, want %d", code, ExitUsage)
	}
}

// ---- skill list / show / path ----

func TestSkillList(t *testing.T) {
	home := mkHome(t, ".claude")
	installed := skillPathIn(filepath.Join(home, ".claude", "skills"))
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, []byte(testSkillMD), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newSkillHarness(t, home, "")
	if code := h.run("skill", "list"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	for _, col := range []string{"ID", "NAME", "SCOPE", "SKILLS_DIR", "DETECTED", "INSTALLED"} {
		if !strings.Contains(out, col) {
			t.Errorf("header missing %s: %q", col, out)
		}
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != len(agentDefs)+1 {
		t.Fatalf("want a row per agent, got %d lines", len(lines))
	}
	if !strings.HasPrefix(lines[1], "claude") || strings.Count(lines[1], "yes") != 2 {
		t.Errorf("claude row = %q, want detected yes and installed yes", lines[1])
	}
	if !strings.Contains(lines[1], "global") {
		t.Errorf("scope column missing: %q", lines[1])
	}
}

func TestSkillListLocal(t *testing.T) {
	withGlobalOnlyAgent(t)
	root := mkDir(t, ".windsurf")
	h := newSkillHarness(t, mkHome(t), "")

	if code := h.run("skill", "list", "local", "--root", root); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.Contains(out, filepath.Join(root, ".windsurf", "skills")) {
		t.Errorf("windsurf project path missing: %q", out)
	}
	if !strings.Contains(out, "(unsupported)") {
		t.Errorf("global-only agent must be marked unsupported: %q", out)
	}
}

func TestSkillListLocalJSON(t *testing.T) {
	root := mkDir(t, ".cursor")
	h := newSkillHarness(t, mkHome(t), "")

	if code := h.run("--json", "skill", "list", "local", "--root", root); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	lines := decodeLines(t, h.stdout.String())
	if len(lines) != len(agentDefs) {
		t.Fatalf("want %d lines, got %d", len(agentDefs), len(lines))
	}
	found := false
	for _, m := range lines {
		if m["agent"] != "cursor" {
			continue
		}
		found = true
		if m["scope"] != "local" || m["detected"] != true || m["installed"] != false || m["doc"] == "" {
			t.Errorf("cursor line = %v", m)
		}
		if m["skills_dir"] != filepath.Join(root, ".cursor", "skills") {
			t.Errorf("skills_dir = %v", m["skills_dir"])
		}
	}
	if !found {
		t.Errorf("no cursor line in %v", lines)
	}
}

func TestSkillShow(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("skill", "show"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != testSkillMD {
		t.Errorf("stdout = %q, want verbatim skill", got)
	}
}

func TestSkillShowJSON(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("--json", "skill", "show"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	m := decodeLines(t, h.stdout.String())[0]
	if m["ok"] != true || m["skill"] != testSkillMD {
		t.Errorf("envelope = %v", m)
	}
}

func TestSkillShowWithoutEmbeddedSkill(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	h.app.SkillMD = nil
	if code := h.run("skill", "show"); code != ExitRequest {
		t.Errorf("exit = %d, want %d", code, ExitRequest)
	}
}

func TestSkillPathFallback(t *testing.T) {
	home := mkHome(t)
	h := newSkillHarness(t, home, "")

	if code := h.run("skill", "path"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	want := skillPathIn(filepath.Join(home, ".claude", "skills")) + "\n"
	if got := h.stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if _, err := os.Stat(strings.TrimSpace(want)); err == nil {
		t.Errorf("skill path must not write anything")
	}
}

func TestSkillPathDetectedAndAgent(t *testing.T) {
	home := mkHome(t, ".claude", ".gemini")
	h := newSkillHarness(t, home, "")
	if code := h.run("skill", "path"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n"); len(lines) != 2 {
		t.Fatalf("want one path per detected agent, got %q", h.stdout.String())
	}

	h2 := newSkillHarness(t, home, "")
	if code := h2.run("--json", "skill", "path", "global", "--agent", "opencode"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	m := decodeLines(t, h2.stdout.String())[0]
	if m["agent"] != "opencode" || m["scope"] != "global" || m["path"] != skillPathIn(filepath.Join(home, ".config", "opencode", "skills")) {
		t.Errorf("envelope = %v", m)
	}
}

func TestSkillPathLocal(t *testing.T) {
	root := mkDir(t)
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("skill", "path", "local", "--root", root, "--agent", "cursor"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	want := skillPathIn(filepath.Join(root, ".cursor", "skills")) + "\n"
	if got := h.stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestSkillPathDir(t *testing.T) {
	dir := t.TempDir()
	h := newSkillHarness(t, mkHome(t, ".claude"), "")
	if code := h.run("skill", "path", "--dir", dir); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if got := h.stdout.String(); got != skillPathIn(dir)+"\n" {
		t.Errorf("stdout = %q", got)
	}
}

func TestSkillWithoutSubcommand(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("skill"); code != ExitUsage {
		t.Errorf("exit = %d, want %d", code, ExitUsage)
	}
}

func TestSkillHelpHasExamples(t *testing.T) {
	for _, args := range [][]string{{"install"}, {"skill", "list"}, {"skill", "show"}, {"skill", "path"}} {
		h := newSkillHarness(t, mkHome(t), "")
		if code := h.run(append(args, "--help")...); code != ExitOK {
			t.Fatalf("%v --help: exit = %d", args, code)
		}
		out := h.stdout.String()
		if !strings.Contains(out, "Examples:") {
			t.Errorf("%v help has no examples", args)
		}
		if strings.Contains(out, "--agent skill") {
			t.Errorf("%v help renders a broken --agent value name: %q", args, out)
		}
	}
}

func TestInstallWritesCompanionFiles(t *testing.T) {
	h := newStorageHarness(t, "")
	h.app.SkillFiles = map[string][]byte{"TEST-PROMPT.md": []byte("prompt body\n")}
	dir := t.TempDir()
	if code := Execute(context.Background(), h.app, []string{"install", "global", "--dir", dir}); code != ExitOK {
		t.Fatalf("exit %d, stderr=%s", code, h.stderr.String())
	}
	got, err := os.ReadFile(filepath.Join(dir, "crawlclimb", "TEST-PROMPT.md"))
	if err != nil || string(got) != "prompt body\n" {
		t.Fatalf("companion file: %q, %v", got, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "crawlclimb", "SKILL.md")); string(data) != testSkillMD {
		t.Fatalf("SKILL.md not written")
	}
}

func TestSkillShowCompanionFile(t *testing.T) {
	h := newStorageHarness(t, "")
	h.app.SkillFiles = map[string][]byte{"TEST-PROMPT.md": []byte("prompt body\n")}
	if code := Execute(context.Background(), h.app, []string{"skill", "show", "TEST-PROMPT.md"}); code != ExitOK {
		t.Fatalf("exit %d, stderr=%s", code, h.stderr.String())
	}
	if h.stdout.String() != "prompt body\n" {
		t.Fatalf("stdout=%q", h.stdout.String())
	}
	h = newStorageHarness(t, "")
	if code := Execute(context.Background(), h.app, []string{"skill", "show", "nope.md"}); code != ExitUsage {
		t.Fatalf("unknown file: exit %d, want %d", code, ExitUsage)
	}
}

func TestLoadSkillFromFS(t *testing.T) {
	fsys := fstest.MapFS{
		"SKILL.md":       {Data: []byte("skill")},
		"TEST-PROMPT.md": {Data: []byte("prompt")},
		"sub/ignored.md": {Data: []byte("x")},
	}
	md, files := loadSkill(fsys)
	if string(md) != "skill" || string(files["TEST-PROMPT.md"]) != "prompt" || len(files) != 1 {
		t.Fatalf("loadSkill = %q, %v", md, files)
	}
	if md, files := loadSkill(nil); md != nil || files != nil {
		t.Fatalf("nil FS should yield nil values")
	}
}

func TestInstallOverwritePromptYes(t *testing.T) {
	dir := t.TempDir()
	target := skillPathIn(dir)
	writeExisting(t, target)

	h := newSkillHarness(t, mkHome(t), "y\n")
	h.app.IsTerminal = func() bool { return true }
	if code := h.run("install", "global", "--dir", dir); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "already exists. Overwrite? [y/N]: ") {
		t.Errorf("prompt missing: %q", h.stderr.String())
	}
	if data, _ := os.ReadFile(target); string(data) != testSkillMD {
		t.Errorf("file = %q, want overwritten", data)
	}
	if !strings.Contains(h.stdout.String(), "Installed skill to "+target) {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestInstallOverwritePromptNo(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", "whatever\n"} {
		dir := t.TempDir()
		target := skillPathIn(dir)
		writeExisting(t, target)

		h := newSkillHarness(t, mkHome(t), answer)
		h.app.IsTerminal = func() bool { return true }
		if code := h.run("install", "global", "--dir", dir); code != ExitOK {
			t.Fatalf("answer %q: exit = %d, stderr = %s", answer, code, h.stderr.String())
		}
		if data, _ := os.ReadFile(target); string(data) != "old\n" {
			t.Errorf("answer %q: file was overwritten: %q", answer, data)
		}
		if !strings.Contains(h.stderr.String(), "skipped "+target) || strings.Contains(h.stdout.String(), "Installed") {
			t.Errorf("answer %q: stdout=%q stderr=%q", answer, h.stdout.String(), h.stderr.String())
		}
	}
}

func TestInstallOverwritePromptSkippedWhenNotInteractiveOrJSON(t *testing.T) {
	// --json on a terminal must not prompt: the refusal is reported as data.
	dir := t.TempDir()
	target := skillPathIn(dir)
	writeExisting(t, target)
	h := newSkillHarness(t, mkHome(t), "y\n")
	h.app.IsTerminal = func() bool { return true }
	if code := h.run("--json", "install", "global", "--dir", dir); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if strings.Contains(h.stderr.String(), "Overwrite?") {
		t.Errorf("--json must not prompt: %q", h.stderr.String())
	}
	if data, _ := os.ReadFile(target); string(data) != "old\n" {
		t.Errorf("file was overwritten: %q", data)
	}
}

func TestInstallPickerThenOverwritePromptSharesStdin(t *testing.T) {
	// Two prompts in one run must both read their own line.
	home := mkHome(t, ".claude", ".cursor")
	claude := filepath.Join(home, ".claude", "skills", "crawlclimb", "SKILL.md")
	writeExisting(t, claude)
	h := newSkillHarness(t, home, "1\ny\n")
	h.app.IsTerminal = func() bool { return true }
	if code := h.run("install", "global"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, h.stderr.String())
	}
	if data, _ := os.ReadFile(claude); string(data) != testSkillMD {
		t.Errorf("file = %q, want overwritten", data)
	}
}

func TestInstallAllNothingDetected(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("install", "global", "--all"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "no chat agent detected") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestInstallOverwritePromptEOFRefuses(t *testing.T) {
	// A terminal-looking stdin that yields nothing must not count as "no"
	// (skip, exit 0): it falls through to the non-interactive refusal.
	dir := t.TempDir()
	target := skillPathIn(dir)
	writeExisting(t, target)
	h := newSkillHarness(t, mkHome(t), "")
	h.app.IsTerminal = func() bool { return true }
	if code := h.run("install", "global", "--dir", dir); code != ExitRequest {
		t.Fatalf("exit = %d, want %d", code, ExitRequest)
	}
	if !strings.Contains(h.stderr.String(), "Overwrite?") || !strings.Contains(h.stderr.String(), "--force") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if strings.Contains(h.stderr.String(), "skipped") {
		t.Errorf("EOF must not be treated as an explicit no: %q", h.stderr.String())
	}
	if data, _ := os.ReadFile(target); string(data) != "old\n" {
		t.Errorf("file was overwritten: %q", data)
	}
}

func TestInstallJSONWriteError(t *testing.T) {
	h := newSkillHarness(t, mkHome(t), "")
	h.app.Stdout = errWriter{}
	if code := h.run("--json", "install", "global", "--dir", t.TempDir()); code == ExitOK {
		t.Fatalf("a failed stdout write must not exit 0")
	}
	if !strings.Contains(h.stderr.String(), errBrokenPipe.Error()) {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestSkillPathNothingDetectedWithoutClaudeEntry(t *testing.T) {
	// path falls back to Claude Code when nothing is detected; with no such
	// entry in the table it must fail rather than guess.
	orig := agentDefs
	agentDefs = nil
	for _, d := range orig {
		if d.id != "claude" {
			agentDefs = append(agentDefs, d)
		}
	}
	t.Cleanup(func() { agentDefs = orig })
	h := newSkillHarness(t, mkHome(t), "")
	if code := h.run("skill", "path", "global"); code != ExitRequest {
		t.Fatalf("exit = %d, want %d (stderr %q)", code, ExitRequest, h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "no chat agent detected") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}
