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
//
// CurrentName is that worktree's INSTANCE_NAME ("" when unset). Only when it
// equals Name does starting dev:web there re-point the instance: dev:web picks
// its instance from INSTANCE_NAME, so any other value starts a different one
// and leaves this sidecar stale.
type movedInstance struct {
	Name, Old, New, CurrentName string
}

// RepointedByDevWeb reports whether a plain dev:web start in New re-points it.
func (m movedInstance) RepointedByDevWeb() bool {
	return rotki.SanitizeInstanceName(m.CurrentName) == m.Name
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
			current, _, _ := envfile.ReadInstanceName(to)
			moved = append(moved, movedInstance{Name: inst.Name, Old: inst.WorktreePath, New: to, CurrentName: current})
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
// instance), then the branch the sidecar recorded, then the directory name. The
// directory name only counts when the sidecar recorded no branch: a recorded
// branch that matches no worktree means the work is gone, and a dir that merely
// reuses the name is a different worktree. A rule that matches several
// worktrees is skipped rather than guessed.
func matchMoved(inst rotki.Instance, wts []git.Worktree) string {
	rules := []func(git.Worktree) bool{
		func(w git.Worktree) bool {
			name, ok, _ := envfile.ReadInstanceName(w.Path)
			return ok && rotki.SanitizeInstanceName(name) == inst.Name
		},
		func(w git.Worktree) bool { return inst.Branch != "" && w.Branch == inst.Branch },
		func(w git.Worktree) bool {
			return inst.Branch == "" && filepath.Base(w.Path) == filepath.Base(inst.WorktreePath)
		},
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
		frontend := filepath.Join(m.New, "frontend")
		switch {
		case m.RepointedByDevWeb():
			fmt.Fprintf(out, "         re-point: start `pnpm dev:web` once in %s\n", frontend)
		case m.CurrentName == "":
			fmt.Fprintf(out, "         re-point: add %s=%s to %s, then start `pnpm dev:web` once in %s\n",
				rotki.InputKey, m.Name, filepath.Join(m.New, rotki.EnvFileRel), frontend)
		default:
			fmt.Fprintf(out, "         that worktree runs instance %q, so dev:web there will not re-point %s;\n",
				m.CurrentName, m.Name)
			fmt.Fprintf(out, "         fix the worktreePath in %s by hand, or keep it out of --prune\n",
				filepath.Join(rotki.InstanceParentDir(), m.Name, ".rotki-instance.json"))
		}
	}
	fmt.Fprintln(out, "       until re-pointed, `dev:web --prune` treats them as missing and deletes their data")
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
