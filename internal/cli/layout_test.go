package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kelsos/rwt/internal/git"
	"github.com/kelsos/rwt/internal/install"
	"github.com/kelsos/rwt/internal/rotki"
)

// stubHeavy replaces the env warmer and instance teardown for one test.
func stubHeavy(t *testing.T) {
	t.Helper()
	origInstall, origClean := installRun, devWebClean
	installRun = func(context.Context, string, install.Opts) error { return nil }
	devWebClean = func(context.Context, string, string) error { return nil }
	t.Cleanup(func() { installRun, devWebClean = origInstall, origClean })
}

// setupNested builds the nested layout: the configured path is the main clone
// (on develop, upstream wired), and worktrees go under its .claude/worktrees,
// which .git/info/exclude ignores just as the real repo does.
func setupNested(t *testing.T) (clone, upstream string) {
	t.Helper()
	root := t.TempDir()
	upstream = filepath.Join(root, "upstream.git")
	clone = filepath.Join(root, "rotki")

	gitRun(t, "", "init", "--bare", "-b", "develop", upstream)
	seed := filepath.Join(root, "seed")
	gitRun(t, "", "clone", "-q", upstream, seed)
	gitIdentity(t, seed)
	writeFile(t, filepath.Join(seed, "frontend/scripts/dev-instance/index.ts"), "// dev-instance\n")
	writeFile(t, filepath.Join(seed, "frontend/scripts/start-dev.ts"), "import './dev-instance';\n")
	writeFile(t, filepath.Join(seed, ".gitignore"), "frontend/app/.env.development.local\nnode_modules\n.venv\n")
	gitRun(t, seed, "add", "-A")
	gitRun(t, seed, "commit", "-q", "-m", "seed")
	gitRun(t, seed, "push", "-q", "origin", "develop", "develop:bugfixes")

	gitRun(t, "", "clone", "-q", upstream, clone)
	gitIdentity(t, clone)
	gitRun(t, clone, "remote", "rename", "origin", "upstream")
	gitRun(t, clone, "fetch", "-q", "upstream")
	exclude := filepath.Join(clone, ".git", "info", "exclude")
	writeFile(t, exclude, readFile(t, exclude)+".claude/worktrees/\n")
	return clone, upstream
}

// pushUpstream adds a commit to an upstream branch through a scratch clone.
func pushUpstream(t *testing.T, upstream, branch, file string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "pusher")
	gitRun(t, "", "clone", "-q", "-b", branch, upstream, dir)
	gitIdentity(t, dir)
	writeFile(t, filepath.Join(dir, file), file+"\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", file)
	gitRun(t, dir, "push", "-q", "origin", branch)
	return gitOut(t, dir, "rev-parse", "HEAD")
}

func listWorktrees(t *testing.T) map[string]git.Worktree {
	t.Helper()
	wts, err := git.List(context.Background(), rotki.HostWorktreePath())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]git.Worktree{}
	for _, w := range wts {
		out[rotki.Label(w.Path)] = w
	}
	return out
}

func samePath(t *testing.T, got, want string) {
	t.Helper()
	if !rotki.SamePath(got, want) {
		t.Errorf("path = %q, want %q", got, want)
	}
}

func TestNestedLayout(t *testing.T) {
	clearGitEnv(t)
	clone, upstream := setupNested(t)
	t.Setenv("RWT_UMBRELLA", clone)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubHeavy(t)
	ctx := context.Background()

	if got := rotki.CurrentLayout(); got != rotki.LayoutNested {
		t.Fatalf("layout = %v, want nested", got)
	}
	samePath(t, rotki.HostWorktreePath(), clone)
	worktrees := filepath.Join(clone, ".claude", "worktrees")

	// Long-lived bugfixes lives under .claude/worktrees like everything else.
	bugfixes := filepath.Join(worktrees, "bugfixes")
	gitRun(t, clone, "worktree", "add", "-q", "-b", "bugfixes", bugfixes, "upstream/bugfixes")
	// A Claude Code worktree: plain dir name, claude/ branch.
	claudeWt := filepath.Join(worktrees, "happy-fox")
	gitRun(t, clone, "worktree", "add", "-q", "-b", "claude/happy-fox", claudeWt, "upstream/develop")

	// --- new puts an rwt worktree next to them ---
	if err := runCLI(t, "new", "demo"); err != nil {
		t.Fatalf("new: %v", err)
	}
	demo := filepath.Join(worktrees, "feat-demo")
	if _, err := os.Stat(demo); err != nil {
		t.Fatalf("worktree not created under .claude/worktrees: %v", err)
	}
	if !strings.Contains(readFile(t, filepath.Join(demo, rotki.EnvFileRel)), "INSTANCE_NAME=demo") {
		t.Error("INSTANCE_NAME not written")
	}
	if status := gitOut(t, clone, "status", "--porcelain"); status != "" {
		t.Errorf("main clone not clean with worktrees inside it:\n%s", status)
	}

	// --- resolution: by dir, by bare name, by branch ---
	for arg, want := range map[string]string{
		"develop":          clone,
		"bugfixes":         bugfixes,
		"demo":             demo,
		"feat-demo":        demo,
		"feat/demo":        demo,
		"happy-fox":        claudeWt,
		"claude/happy-fox": claudeWt,
	} {
		got, err := resolveWorktree(ctx, arg)
		if err != nil {
			t.Errorf("resolveWorktree(%q): %v", arg, err)
			continue
		}
		if !rotki.SamePath(got, want) {
			t.Errorf("resolveWorktree(%q) = %q, want %q", arg, got, want)
		}
	}
	if _, err := resolveWorktree(ctx, "nope"); err == nil {
		t.Error("resolveWorktree(\"nope\") should fail")
	}

	// --- ls sees all four, each with the right kind ---
	wts := listWorktrees(t)
	for label, kind := range map[string]string{
		"develop": "base", "bugfixes": "base", "feat-demo": "rwt", "happy-fox": "claude",
	} {
		w, ok := wts[label]
		if !ok {
			t.Errorf("ls is missing %s (have %v)", label, wts)
			continue
		}
		if got := worktreeKind(w); got != kind {
			t.Errorf("kind of %s = %q, want %q", label, got, kind)
		}
	}
	if err := runCLI(t, "ls"); err != nil {
		t.Errorf("ls: %v", err)
	}

	// --- refresh fast-forwards the host and the nested bugfixes ---
	devTip := pushUpstream(t, upstream, "develop", "dev.txt")
	fixTip := pushUpstream(t, upstream, "bugfixes", "fix.txt")
	if err := runCLI(t, "refresh"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if got := gitOut(t, clone, "rev-parse", "HEAD"); got != devTip {
		t.Errorf("host not fast-forwarded: %s, want %s", got, devTip)
	}
	if got := gitOut(t, bugfixes, "rev-parse", "HEAD"); got != fixTip {
		t.Errorf("bugfixes not fast-forwarded: %s, want %s", got, fixTip)
	}

	// --- rm: refuses the bases, removes rwt and Claude worktrees ---
	for _, name := range []string{"develop", "bugfixes"} {
		if err := runCLI(t, "rm", name); err == nil {
			t.Errorf("rm %s should refuse a long-lived base", name)
		}
	}
	if err := runCLI(t, "rm", "demo"); err != nil {
		t.Fatalf("rm demo: %v", err)
	}
	if err := runCLI(t, "rm", "happy-fox"); err != nil {
		t.Fatalf("rm happy-fox: %v", err)
	}
	for _, p := range []string{demo, claudeWt} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still present after rm: %v", p, err)
		}
	}
	if _, err := os.Stat(clone); err != nil {
		t.Errorf("main clone gone: %v", err)
	}
}

// TestUmbrellaLayoutClaudeWorktrees covers the old layout: bases next to
// develop/, and a Claude Code worktree inside develop/.claude/worktrees that
// resolves through git rather than by path.
func TestUmbrellaLayoutClaudeWorktrees(t *testing.T) {
	clearGitEnv(t)
	umbrella := setupUmbrella(t)
	t.Setenv("RWT_UMBRELLA", umbrella)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubHeavy(t)
	ctx := context.Background()

	if got := rotki.CurrentLayout(); got != rotki.LayoutUmbrella {
		t.Fatalf("layout = %v, want umbrella", got)
	}
	develop := filepath.Join(umbrella, "develop")
	samePath(t, rotki.HostWorktreePath(), develop)
	samePath(t, rotki.BasePath("bugfixes"), filepath.Join(umbrella, "bugfixes"))

	gitRun(t, develop, "push", "-q", "upstream", "develop:bugfixes")
	gitRun(t, develop, "fetch", "-q", "upstream")
	bugfixes := filepath.Join(umbrella, "bugfixes")
	gitRun(t, develop, "worktree", "add", "-q", "-b", "bugfixes", bugfixes, "upstream/bugfixes")
	claudeWt := filepath.Join(develop, ".claude", "worktrees", "calm-owl")
	gitRun(t, develop, "worktree", "add", "-q", "-b", "claude/calm-owl", claudeWt, "upstream/develop")

	if err := runCLI(t, "new", "demo"); err != nil {
		t.Fatalf("new: %v", err)
	}
	demo := filepath.Join(umbrella, "feat-demo")
	for arg, want := range map[string]string{
		"develop":         develop,
		"bugfixes":        bugfixes,
		"demo":            demo,
		"calm-owl":        claudeWt,
		"claude/calm-owl": claudeWt,
	} {
		got, err := resolveWorktree(ctx, arg)
		if err != nil {
			t.Errorf("resolveWorktree(%q): %v", arg, err)
			continue
		}
		if !rotki.SamePath(got, want) {
			t.Errorf("resolveWorktree(%q) = %q, want %q", arg, got, want)
		}
	}
	if got := worktreeKind(listWorktrees(t)["calm-owl"]); got != "claude" {
		t.Errorf("kind of calm-owl = %q, want claude", got)
	}

	fixTip := pushUpstream(t, filepath.Join(filepath.Dir(umbrella), "upstream.git"), "bugfixes", "fix.txt")
	if err := runCLI(t, "refresh"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if got := gitOut(t, bugfixes, "rev-parse", "HEAD"); got != fixTip {
		t.Errorf("bugfixes not fast-forwarded: %s, want %s", got, fixTip)
	}

	if err := runCLI(t, "rm", "develop"); err == nil {
		t.Error("rm develop should refuse")
	}
	if err := runCLI(t, "rm", "calm-owl"); err != nil {
		t.Fatalf("rm calm-owl: %v", err)
	}
	if _, err := os.Stat(claudeWt); !os.IsNotExist(err) {
		t.Errorf("calm-owl still present: %v", err)
	}
}

// TestResolveAmbiguousBranch refuses to guess when a bare name is the last
// segment of more than one worktree's branch.
func TestResolveAmbiguousBranch(t *testing.T) {
	clearGitEnv(t)
	clone, _ := setupNested(t)
	t.Setenv("RWT_UMBRELLA", clone)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	w := filepath.Join(clone, ".claude", "worktrees")
	gitRun(t, clone, "worktree", "add", "-q", "-b", "claude/twin", filepath.Join(w, "a"), "upstream/develop")
	gitRun(t, clone, "worktree", "add", "-q", "-b", "chore/twin", filepath.Join(w, "b"), "upstream/develop")
	_, err := resolveWorktree(context.Background(), "twin")
	if err == nil || !strings.Contains(err.Error(), "several") {
		t.Errorf("resolveWorktree(\"twin\") err = %v, want an ambiguity error", err)
	}
}
