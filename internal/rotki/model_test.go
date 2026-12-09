package rotki

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutDetection(t *testing.T) {
	umbrella := t.TempDir()
	if err := os.Mkdir(filepath.Join(umbrella, "develop"), 0o755); err != nil {
		t.Fatal(err)
	}
	clone := t.TempDir()
	if err := os.Mkdir(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A .git file marks a linked worktree, which is not a main clone.
	linked := t.TempDir()
	if err := os.WriteFile(filepath.Join(linked, ".git"), []byte("gitdir: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for root, want := range map[string]Layout{
		umbrella: LayoutUmbrella, clone: LayoutNested, linked: LayoutUmbrella,
		"": LayoutUmbrella, filepath.Join(umbrella, "missing"): LayoutUmbrella,
	} {
		if got := LayoutOf(root); got != want {
			t.Errorf("LayoutOf(%q) = %v, want %v", root, got, want)
		}
	}

	t.Setenv("RWT_UMBRELLA", umbrella)
	if got, want := HostWorktreePath(), filepath.Join(umbrella, "develop"); got != want {
		t.Errorf("umbrella host = %q, want %q", got, want)
	}
	if got, want := WorktreePath("feat", "x"), filepath.Join(umbrella, "feat-x"); got != want {
		t.Errorf("umbrella worktree = %q, want %q", got, want)
	}
	if got, want := BasePath("bugfixes"), filepath.Join(umbrella, "bugfixes"); got != want {
		t.Errorf("umbrella bugfixes = %q, want %q", got, want)
	}

	t.Setenv("RWT_UMBRELLA", clone)
	if got := HostWorktreePath(); got != clone {
		t.Errorf("nested host = %q, want %q", got, clone)
	}
	if got, want := WorktreePath("feat", "x"), filepath.Join(clone, ".claude", "worktrees", "feat-x"); got != want {
		t.Errorf("nested worktree = %q, want %q", got, want)
	}
	if got, want := BasePath("master"), filepath.Join(clone, ".claude", "worktrees", "master"); got != want {
		t.Errorf("nested master = %q, want %q", got, want)
	}
	if got := BasePath("develop"); got != clone {
		t.Errorf("nested develop = %q, want %q", got, clone)
	}
	if got := Label(clone); got != "develop" {
		t.Errorf("Label(host) = %q, want develop", got)
	}
}

func TestIsClaudeWorktree(t *testing.T) {
	for p, want := range map[string]bool{
		"/r/rotki/.claude/worktrees/happy-fox":         true,
		"/r/rotki/develop/.claude/worktrees/feat-x":    true,
		"/r/rotki/feat-x":                              false,
		"/r/rotki/.claude/other/x":                     false,
		"/r/rotki/worktrees/x":                         false,
		"/r/rotki/.claude/worktrees/happy-fox/nested/": false,
	} {
		if got := IsClaudeWorktree(p); got != want {
			t.Errorf("IsClaudeWorktree(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestPortsForSlot(t *testing.T) {
	if got := PortsForSlot(0); got != DefaultPorts {
		t.Errorf("slot 0 = %+v, want DefaultPorts %+v", got, DefaultPorts)
	}
	// slot 1 packs from InstanceBasePort (13000), dev on the base.
	got := PortsForSlot(1)
	want := Ports{Dev: 13000, RestAPI: 13001, Proxy: 13002, Colibri: 13003}
	if got != want {
		t.Errorf("slot 1 = %+v, want %+v", got, want)
	}
	// slot 2 steps by InstanceSlotStep (10).
	if got := PortsForSlot(2); got.Dev != 13010 {
		t.Errorf("slot 2 dev = %d, want 13010", got.Dev)
	}
}

func TestBranchAndDir(t *testing.T) {
	if b := Branch("feat", "accounting-overlay"); b != "feat/accounting-overlay" {
		t.Errorf("Branch = %q", b)
	}
	if d := WorktreeDir("fix", "broken-thing"); d != "fix-broken-thing" {
		t.Errorf("WorktreeDir = %q", d)
	}
}

func TestIsPrefix(t *testing.T) {
	// Defaults derived from --from must also be valid --type values.
	for _, p := range BranchPrefix {
		if !IsPrefix(p) {
			t.Errorf("default prefix %q not in Prefixes", p)
		}
	}
	for _, p := range []string{"chore", "refactor", "docs", "perf"} {
		if !IsPrefix(p) {
			t.Errorf("IsPrefix(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"", "feature", "bugfix", "wip"} {
		if IsPrefix(p) {
			t.Errorf("IsPrefix(%q) = true, want false", p)
		}
	}
}
