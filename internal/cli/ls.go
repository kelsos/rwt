package cli

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kelsos/rwt/internal/detect"
	"github.com/kelsos/rwt/internal/envfile"
	"github.com/kelsos/rwt/internal/git"
	"github.com/kelsos/rwt/internal/rotki"
	"github.com/spf13/cobra"
)

func lsCmd() *cobra.Command {
	var live bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List the worktrees (rwt's, the bases and Claude Code's)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			wts, err := git.List(cmd.Context(), rotki.HostWorktreePath())
			if err != nil {
				return err
			}
			if live {
				err = lsLive(wts)
			} else {
				err = lsPlain(wts)
			}
			// A worktree moved under a dev:web instance is one `--prune` away
			// from losing that instance's data, so say so wherever it shows.
			if instances, rerr := rotki.ReadInstances(); rerr == nil {
				moved, _ := strandedInstances(instances, wts)
				if len(moved) > 0 {
					fmt.Fprintln(os.Stderr)
					printMovedInstances(os.Stderr, moved)
				}
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&live, "live", false, "also show each instance's slot, dev port and running state")
	return cmd
}

func lsPlain(wts []git.Worktree) error {
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKTREE\tKIND\tBRANCH\tINSTANCE-CAPABLE?\tDIRTY?")
	for _, w := range wts {
		cap := "no"
		if detect.Capability(w.Path).Capable {
			cap = "yes"
		}
		dirty := "clean"
		if w.Dirty {
			dirty = "dirty"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", rotki.Label(w.Path), worktreeKind(w), branchOrDetached(w.Branch), cap, dirty)
	}
	return tw.Flush()
}

// worktreeKind says who a worktree belongs to: a long-lived base, one rwt made
// (a <prefix>-<name> dir on branch <prefix>/<name>), one Claude Code made (any
// other dir in a .claude/worktrees folder), or something else git knows about.
func worktreeKind(w git.Worktree) string {
	switch {
	case isLongLived(w.Path, w.Branch):
		return "base"
	case isRwtWorktree(filepath.Base(w.Path), w.Branch):
		return "rwt"
	case rotki.IsClaudeWorktree(w.Path):
		return "claude"
	default:
		return "other"
	}
}

// isRwtWorktree checks the pairing rwt new always makes. The dir name alone is
// not enough: Claude Code names worktrees after their task, which often starts
// with fix- or feat- too.
func isRwtWorktree(dir, branch string) bool {
	prefix, name, ok := strings.Cut(branch, "/")
	return ok && rotki.IsPrefix(prefix) && dir == rotki.WorktreeDir(prefix, name)
}

// lsLive augments the listing with live dev:web state read from the app's port
// registry: each worktree's INSTANCE_NAME, its allocated dev port, and whether
// that port is currently accepting connections. Read-only — rwt never writes the
// registry.
func lsLive(wts []git.Worktree) error {
	slots, err := rotki.ReadSlots()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not read port registry: %v\n", err)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKTREE\tBRANCH\tINSTANCE\tDEV-PORT\tRUNNING?")
	for _, w := range wts {
		instance, devPort, running := "-", "-", "-"
		if name, ok, _ := envfile.ReadInstanceName(w.Path); ok && name != "" {
			instance = name
			if slot, found := slots[rotki.SanitizeInstanceName(name)]; found {
				port := rotki.PortsForSlot(slot).Dev
				devPort = strconv.Itoa(port)
				running = yesNo(portOpen(port))
			} else {
				running = "no" // allocated lazily on first dev:web run
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", rotki.Label(w.Path), branchOrDetached(w.Branch), instance, devPort, running)
	}
	return tw.Flush()
}

// portOpen reports whether something is listening on 127.0.0.1:port. A short
// timeout keeps `ls --live` snappy even when many instances are down.
func portOpen(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 200*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func branchOrDetached(b string) string {
	if b == "" {
		return "(detached)"
	}
	return b
}
