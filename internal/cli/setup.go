package cli

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/kelsos/rwt/internal/config"
	"github.com/kelsos/rwt/internal/git"
	"github.com/kelsos/rwt/internal/install"
	"github.com/kelsos/rwt/internal/rotki"
	"github.com/spf13/cobra"
)

func setupCmd() *cobra.Command {
	var (
		only []string
		demo string
	)
	cmd := &cobra.Command{
		Use:   "setup <name|.>",
		Short: "(Re)warm uv/cargo/pnpm in an existing worktree",
		Long: "Runs the env installer against an existing worktree without creating\n" +
			"one or writing any env. Use '.' for the current directory.\n\n" +
			"--only narrows the run to one ecosystem, which is how you rebuild the\n" +
			"Rust services after touching them: `rwt setup . --only cargo` runs the\n" +
			"warm build with the same uplift-slot and symlink bookkeeping a full\n" +
			"setup does, so the dev launcher keeps finding target/debug/<name>\n" +
			"instead of falling back to `cargo run`. A narrowed run skips the dev\n" +
			"flags, which a full setup still writes — except an explicit --demo,\n" +
			"which is always honored.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeWorktreeNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if demo != "" {
				mode, err := config.ParseDemo(demo)
				if err != nil {
					return err
				}
				demo = mode
			}
			wt, err := resolveWorktree(ctx, args[0])
			if err != nil {
				return err
			}
			opts := install.Opts{}
			if len(only) > 0 {
				narrowed, err := install.Only(install.DefaultSteps(wt), only)
				if err != nil {
					return err
				}
				opts.Steps = narrowed
			}
			wireCargoCache(ctx, wt)
			fmt.Printf("warming envs in %s...\n", wt)
			err = install.Run(ctx, wt, opts)
			switch {
			case len(only) == 0:
				applyDevFlags(ctx, wt, demo)
			case demo != "":
				applyDemoOnly(ctx, wt, demo)
			}
			return err
		},
	}
	cmd.Flags().StringSliceVar(&only, "only", nil,
		"limit the run to these ecosystems: "+strings.Join(install.EcoSelectors(), ", "))
	_ = cmd.RegisterFlagCompletionFunc("only",
		func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return install.EcoSelectors(), cobra.ShellCompDirectiveNoFileComp
		})
	registerDemoFlag(cmd, &demo)
	return cmd
}

// resolveWorktree turns a name or "." into an absolute worktree path. A bare
// name is looked up under the umbrella by matching the directory suffix, since
// the on-disk dir carries the branch prefix (feat-/fix-/chore-/...). "." must be
// inside a git repository and resolves to that repo's root, so running from a
// subdirectory still targets the worktree rather than the cwd.
func resolveWorktree(ctx context.Context, arg string) (string, error) {
	if arg == "." {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		root, err := git.RepoRoot(ctx, cwd)
		if err != nil {
			return "", fmt.Errorf("%q is not inside a git repository: %w", cwd, err)
		}
		return root, nil
	}
	if filepath.IsAbs(arg) {
		return arg, nil
	}
	// develop is the host, which in the nested layout is the configured path
	// itself rather than a directory named develop.
	if arg == rotki.HostWorktree {
		if host := rotki.HostWorktreePath(); dirExists(host) {
			return host, nil
		}
	}
	// Try exact dir name first, then prefix-name variants across every known
	// prefix (not just the --from defaults) so --type worktrees resolve too.
	dir := rotki.WorktreesDir()
	candidates := []string{arg}
	for _, p := range rotki.Prefixes {
		candidates = append(candidates, rotki.WorktreeDir(p, arg))
	}
	for _, c := range candidates {
		if path := filepath.Join(dir, c); dirExists(path) {
			return path, nil
		}
	}
	// Last, ask git. This finds worktrees rwt did not create, such as Claude
	// Code's (dir <name>, branch claude/<name>), wherever they live.
	if path, err := resolveFromGit(ctx, arg); path != "" || err != nil {
		return path, err
	}
	return "", fmt.Errorf("no worktree found for %q under %s", arg, dir)
}

// resolveFromGit matches arg against the worktrees git knows about: first by
// directory name, then by branch, either whole (claude/foo) or by its last
// segment (foo). A name that matches more than one worktree is an error rather
// than a guess. Returns "" and no error when nothing matches. A git failure is
// returned as is: half-repaired worktree links after a move are exactly when
// this runs, and "not found" would hide the cause.
func resolveFromGit(ctx context.Context, arg string) (string, error) {
	wts, err := git.List(ctx, rotki.HostWorktreePath())
	if err != nil {
		return "", fmt.Errorf("no worktree found for %q, and git could not list worktrees: %w", arg, err)
	}
	match := func(pred func(git.Worktree) bool) []string {
		var out []string
		for _, w := range wts {
			if pred(w) {
				out = append(out, w.Path)
			}
		}
		return out
	}
	for _, pred := range []func(git.Worktree) bool{
		func(w git.Worktree) bool { return rotki.Label(w.Path) == arg },
		func(w git.Worktree) bool { return w.Branch == arg },
		func(w git.Worktree) bool {
			_, last, ok := strings.Cut(w.Branch, "/")
			return ok && path.Base(last) == arg
		},
	} {
		switch hits := match(pred); len(hits) {
		case 0:
			continue
		case 1:
			return hits[0], nil
		default:
			return "", fmt.Errorf("%q matches several worktrees: %s", arg, strings.Join(hits, ", "))
		}
	}
	return "", nil
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
