// Package rotki holds the baked-in, rotki-specific model the rwt CLI is built
// around: remotes, branch conventions and the dev:web port layout.
//
// The one value that genuinely varies per machine — where the rotki/rotki
// umbrella lives — is NOT assumed. rwt resolves it from RWT_UMBRELLA or the
// user's config (see package config); until the user configures it once, every
// umbrella-touching command refuses rather than guessing.
package rotki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kelsos/rwt/internal/config"
)

// Remotes. upstream is the source of truth (rotki/rotki); origin is the
// personal fork and may be stale. Always branch off upstream.
const (
	Upstream = "upstream"
	Origin   = "origin"
)

// HostWorktree is the long-lived worktree that hosts .git; git worktree
// commands run from here.
const HostWorktree = "develop"

// LongLived worktrees are never torn down by rwt rm and are the targets of
// rwt refresh.
var LongLived = []string{"develop", "bugfixes", "master"}

// BranchPrefix maps a --from base to the DEFAULT branch (and worktree-dir)
// prefix. Bases not listed here are rejected by rwt new. The default is
// overridable per-worktree with `rwt new --type` (see Prefixes).
//
// master is branchable for the release window only: between develop being
// merged into master and the stable tag, a release blocker has to be fixed on
// master itself. Outside that window master is just the released code and
// develop/bugfixes are the right bases.
var BranchPrefix = map[string]string{
	"develop":  "feat",
	"bugfixes": "fix",
	"master":   "fix",
}

// Bases are the accepted --from values, in the order they are offered by shell
// completion and named in errors.
var Bases = []string{"develop", "bugfixes", "master"}

// Prefixes are the conventional-commit types accepted as a branch/worktree
// prefix via `rwt new --type`. feat/fix are also the defaults derived from
// develop/bugfixes (see BranchPrefix); the rest are opt-in. This is the single
// source of truth for "known prefix": resolveWorktree searches all of them so a
// worktree resolves by bare name whatever prefix it was created with.
var Prefixes = []string{
	"feat", "fix", "chore", "refactor", "docs", "test", "perf", "build", "ci", "style", "revert",
}

// IsPrefix reports whether p is a known branch prefix (a Conventional Commit
// type rwt will create a worktree for).
func IsPrefix(p string) bool {
	return slices.Contains(Prefixes, p)
}

// Port model — mirror of frontend/scripts/dev-instance/port-registry.ts.
// The app is the source of truth; these exist only so rwt ls / rm can display
// ports. rwt never allocates or writes them.
const (
	InstanceBasePort = 13000 // slot 1's dev port
	InstanceSlotStep = 10    // ports between neighbouring slots
)

// DefaultPorts is slot 0 only — reserved for a plain `pnpm dev` (non-instance).
var DefaultPorts = Ports{RestAPI: 4242, Proxy: 4243, Colibri: 4343, Dev: 8080}

// Ports is the four-port set allocated per dev:web instance slot (no ws_api —
// WS rides the proxy).
type Ports struct {
	RestAPI int
	Proxy   int
	Colibri int
	Dev     int
}

// PortsForSlot returns the ports for a given slot. Slot 0 is DefaultPorts;
// slots >=1 are packed contiguously from InstanceBasePort.
func PortsForSlot(slot int) Ports {
	if slot <= 0 {
		return DefaultPorts
	}
	base := InstanceBasePort + (slot-1)*InstanceSlotStep
	return Ports{Dev: base, RestAPI: base + 1, Proxy: base + 2, Colibri: base + 3}
}

// The single env key rwt writes (a plain appended line; the app absorbs it
// into its managed block on first dev:web run).
const (
	EnvFileRel = "frontend/app/.env.development.local"
	InputKey   = "INSTANCE_NAME"
)

// DemoKey fakes a released version so version-gated UI shows up in dev. The app
// gates on `import.meta.env.VITE_DEMO_MODE !== undefined`, so "off" means the
// line is absent — an empty value still reads as on. Documented as a commented
// line in frontend/app/.env; it is in neither of the app's managed key sets, so
// a line rwt writes survives every dev:web run.
const DemoKey = "VITE_DEMO_MODE"

// DemoBases are the bases a demo mode can be derived from, and the only
// candidates base detection considers. master is last on purpose: NearestBase
// keeps the first candidate on a tie, so a branch that scores identically
// against master and its real base (which is what the release-window merge
// makes common) stays attributed to develop/bugfixes.
var DemoBases = []string{"develop", "bugfixes", "master"}

// DemoForBase is the demo mode that matches the next release off a given base:
// develop ships a minor, bugfixes ships a patch. master ships the minor it is
// holding un-tagged during the release window, so it answers minor too. Bases
// with no release of their own return "" — nothing to fake.
func DemoForBase(base string) string {
	switch base {
	case "develop", "master":
		return "minor"
	case "bugfixes":
		return "patch"
	}
	return ""
}

// Change groups: which part of the repo a changed path belongs to. This is a
// transcription of the `rotki/action-job-checker` config embedded in
// .github/workflows/rotki_ci.yml, which is what CI uses to decide that a
// frontend-only change need not run the backend suite. Keeping the same
// boundaries is the whole point: a local gate that groups differently would
// either run work CI skips or skip work CI runs.
const (
	GroupFrontend = "frontend"
	GroupBackend  = "backend"
	GroupColibri  = "colibri"
	GroupStarling = "starling"
	GroupDocs     = "docs"
)

// ChangeGroups maps a group to the path prefixes that put a file in it. A prefix
// ending in "/" matches a directory subtree; anything else is an exact path. One
// file can land in several groups, which is intended: Cargo.lock moves both Rust
// groups.
//
// rotkehlchen/data/global.db sitting in the colibri group is not a slip. colibri
// reads the packaged global database, and CI carries a comment recording that
// leaving it out let a shipped asset break colibri for six days.
var ChangeGroups = map[string][]string{
	GroupFrontend: {"frontend/"},
	GroupBackend:  {"rotkehlchen/", "rotkehlchen_mock/", "pyproject.toml", "package.py", "tools/"},
	GroupColibri:  {"colibri/", "Cargo.toml", "Cargo.lock", "rotkehlchen/data/global.db"},
	GroupStarling: {"crates/", "Cargo.toml", "Cargo.lock"},
	GroupDocs:     {"docs/"},
}

// GroupsFor returns the groups a set of changed paths touches, in the stable
// order of AllGroups.
func GroupsFor(paths []string) []string {
	hit := map[string]bool{}
	for _, p := range paths {
		for group, prefixes := range ChangeGroups {
			for _, prefix := range prefixes {
				if p == prefix || (strings.HasSuffix(prefix, "/") && strings.HasPrefix(p, prefix)) {
					hit[group] = true
					break
				}
			}
		}
	}
	var out []string
	for _, g := range AllGroups {
		if hit[g] {
			out = append(out, g)
		}
	}
	return out
}

// AllGroups is the stable display/iteration order for groups.
var AllGroups = []string{GroupFrontend, GroupBackend, GroupColibri, GroupStarling, GroupDocs}

// Capability-detection paths, relative to a worktree root. The dev:web
// multi-instance feature shipped as the dev-instance/ module. Probe the
// directory, not a file in it: develop dropped the module's index.ts barrel,
// and a probe on one file inside it reported every develop worktree incapable.
const (
	DevInstanceDirRel = "frontend/scripts/dev-instance"
	StartDevRel       = "frontend/scripts/start-dev.ts"
)

// Umbrella resolves the rotki/rotki umbrella directory that contains the
// develop/bugfixes/master worktrees. Resolution order: RWT_UMBRELLA env, then
// the user config. There is NO built-in default — ok is false when the user has
// not configured a location yet, and callers must refuse rather than guess.
func Umbrella() (path, source string, ok bool) {
	if v := os.Getenv("RWT_UMBRELLA"); v != "" {
		return v, "RWT_UMBRELLA env", true
	}
	if cfg, err := config.Load(); err == nil && cfg.Umbrella != "" {
		return cfg.Umbrella, "config", true
	}
	return "", "", false
}

// UmbrellaRoot is the resolved umbrella path, or "" when unconfigured. Commands
// gate on the root PersistentPreRunE guard, so a "" here is only reachable from
// code paths (config / doctor) that handle the unconfigured case explicitly.
func UmbrellaRoot() string {
	path, _, _ := Umbrella()
	return path
}

// Layout is how the worktrees sit on disk relative to the configured path.
type Layout int

const (
	// LayoutUmbrella: the configured path is a plain folder. develop/ is the main
	// clone and every other worktree (bugfixes/, master/, feat-x/) sits next to
	// it.
	LayoutUmbrella Layout = iota
	// LayoutNested: the configured path is itself the main clone, checked out on
	// develop. Every other worktree lives under NestedWorktreesRel, the same
	// place Claude Code puts its own worktrees.
	LayoutNested
)

func (l Layout) String() string {
	if l == LayoutNested {
		return "nested (main clone, worktrees in " + NestedWorktreesRel + ")"
	}
	return "umbrella (develop/ next to its worktrees)"
}

// NestedWorktreesRel is where the nested layout keeps every worktree other than
// the main clone, relative to that clone.
const NestedWorktreesRel = ".claude/worktrees"

// LayoutOf detects the layout of a configured path: a .git directory means the
// path is the main clone (nested); anything else is the umbrella folder. A .git
// FILE marks a linked worktree, not a main clone, so it does not count.
func LayoutOf(root string) Layout {
	if root == "" {
		return LayoutUmbrella
	}
	if fi, err := os.Stat(filepath.Join(root, ".git")); err == nil && fi.IsDir() {
		return LayoutNested
	}
	return LayoutUmbrella
}

// CurrentLayout is the layout of the configured path.
func CurrentLayout() Layout {
	return LayoutOf(UmbrellaRoot())
}

// HostWorktreePath is the main clone git worktree commands run from: the
// configured path itself in the nested layout, its develop/ in the umbrella one.
func HostWorktreePath() string {
	root := UmbrellaRoot()
	if LayoutOf(root) == LayoutNested {
		return root
	}
	return filepath.Join(root, HostWorktree)
}

// WorktreesDir is the directory holding the non-host worktrees: the umbrella
// itself, or <clone>/.claude/worktrees in the nested layout.
func WorktreesDir() string {
	root := UmbrellaRoot()
	if LayoutOf(root) == LayoutNested {
		return filepath.Join(root, NestedWorktreesRel)
	}
	return root
}

// BasePath is the path of a long-lived base worktree (develop, bugfixes,
// master). develop is the host in both layouts.
func BasePath(base string) string {
	if base == HostWorktree {
		return HostWorktreePath()
	}
	return filepath.Join(WorktreesDir(), base)
}

// WorktreeDir is the on-disk directory name for a worktree, matching the
// existing manual convention (prefix-name, e.g. feat-accounting-overlay).
func WorktreeDir(prefix, name string) string {
	return prefix + "-" + name
}

// WorktreePath is the absolute path of an rwt worktree directory.
func WorktreePath(prefix, name string) string {
	return filepath.Join(WorktreesDir(), WorktreeDir(prefix, name))
}

// Label is the short name a worktree is shown and resolved by: develop for the
// host (whose directory in the nested layout is named after the repo), else
// the directory name.
func Label(path string) string {
	if SamePath(path, HostWorktreePath()) {
		return HostWorktree
	}
	return filepath.Base(path)
}

// IsClaudeWorktree reports whether path sits directly in a .claude/worktrees
// directory, which is where Claude Code creates its worktrees (and, in the
// nested layout, where rwt puts its own).
func IsClaudeWorktree(path string) bool {
	return filepath.Base(filepath.Dir(filepath.Clean(path))) == filepath.Base(NestedWorktreesRel) &&
		filepath.Base(filepath.Dir(filepath.Dir(filepath.Clean(path)))) == filepath.Dir(NestedWorktreesRel)
}

// SamePath compares two paths after resolving symlinks, so a configured path
// through a symlink still matches the real path git reports.
func SamePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return resolve(a) == resolve(b)
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Branch is the full branch name for a worktree (e.g. feat/accounting-overlay).
func Branch(prefix, name string) string {
	return prefix + "/" + name
}
