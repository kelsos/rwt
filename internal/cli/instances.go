package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/kelsos/rwt/internal/envfile"
	"github.com/kelsos/rwt/internal/git"
	"github.com/kelsos/rwt/internal/rotki"
)

// movedInstance is a dev:web instance whose sidecar names a worktree git no
// longer has, matched to the worktree it most likely moved to.
type movedInstance struct {
	Name, Old, New string
}

// strandedInstances splits the instances whose recorded worktree git no longer
// knows into ones that match a current worktree (moved, typically by a layout
// migration) and ones that match nothing (gone).
//
// This matters because the app's `dev:web --list` shows both as "missing" and
// `dev:web --prune` deletes their data dirs. For a moved worktree that is data
// loss: starting dev:web there once rewrites the sidecar's path instead.
func strandedInstances(instances []rotki.Instance, wts []git.Worktree) (moved []movedInstance, gone []rotki.Instance) {
	for _, inst := range instances {
		if inst.WorktreePath == "" || knownWorktree(inst.WorktreePath, wts) {
			continue
		}
		if to := matchMoved(inst, wts); to != "" {
			moved = append(moved, movedInstance{Name: inst.Name, Old: inst.WorktreePath, New: to})
		} else {
			gone = append(gone, inst)
		}
	}
	return moved, gone
}

func knownWorktree(path string, wts []git.Worktree) bool {
	for _, w := range wts {
		if w.Path == path || rotki.SamePath(w.Path, path) {
			return true
		}
	}
	return false
}

// matchMoved finds the worktree an instance belongs to now, strongest signal
// first: the worktree's INSTANCE_NAME (what dev:web itself uses to pick the
// instance), then the branch the sidecar recorded, then the directory name. A
// rule that matches several worktrees is skipped rather than guessed.
func matchMoved(inst rotki.Instance, wts []git.Worktree) string {
	rules := []func(git.Worktree) bool{
		func(w git.Worktree) bool {
			name, ok, _ := envfile.ReadInstanceName(w.Path)
			return ok && rotki.SanitizeInstanceName(name) == inst.Name
		},
		func(w git.Worktree) bool { return inst.Branch != "" && w.Branch == inst.Branch },
		func(w git.Worktree) bool { return filepath.Base(w.Path) == filepath.Base(inst.WorktreePath) },
	}
	for _, rule := range rules {
		var hits []string
		for _, w := range wts {
			if rule(w) {
				hits = append(hits, w.Path)
			}
		}
		if len(hits) == 1 {
			return hits[0]
		}
	}
	return ""
}

// printMovedInstances warns about instances left pointing at a worktree's old
// path. Prints nothing when there are none.
func printMovedInstances(out io.Writer, moved []movedInstance) {
	if len(moved) == 0 {
		return
	}
	fmt.Fprintf(out, "dev:web instances recorded at a path that has moved (%d):\n", len(moved))
	for _, m := range moved {
		fmt.Fprintf(out, "       %s: %s -> %s\n", m.Name, m.Old, m.New)
	}
	fmt.Fprintln(out, "       start `pnpm dev:web` once in each new path to re-point it;")
	fmt.Fprintln(out, "       until then `dev:web --prune` treats them as missing and deletes their data")
}

// reportInstances is doctor's view of the app's instance sidecars: moved ones
// in full, and a count of the ones whose worktree is simply gone.
func reportInstances(out io.Writer, wts []git.Worktree) {
	instances, err := rotki.ReadInstances()
	if err != nil {
		fmt.Fprintf(out, "\ndev:web instances: could not read %s: %v\n", rotki.InstanceParentDir(), err)
		return
	}
	moved, gone := strandedInstances(instances, wts)
	if len(moved) == 0 && len(gone) == 0 {
		return
	}
	fmt.Fprintln(out)
	printMovedInstances(out, moved)
	if len(gone) > 0 {
		names := make([]string, 0, len(gone))
		for _, g := range gone {
			names = append(names, g.Name)
		}
		fmt.Fprintf(out, "dev:web instances whose worktree is gone (%d): %s\n", len(gone), strings.Join(names, ", "))
		fmt.Fprintln(out, "       `pnpm dev:web --prune` would delete their data")
	}
}
