package rotki

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The dev:web port registry is owned by the app (frontend/scripts/dev-instance).
// rwt only ever READS it — for `rwt ls --live` — and never writes it: its lock
// is an mkdir lockdir a Go process can't coordinate with safely. These mirror
// resolveInstanceParent()/PORT_INDEX_FILENAME in the app's paths.ts /
// port-registry.ts.
const (
	devInstancesSubdir = "rotki-dev"
	portIndexFilename  = ".port-index.json"
)

// InstanceParentDir resolves the directory holding the dev instances and their
// port registry: $ROTKI_DEV_INSTANCES_DIR, else <data-home>/rotki-dev where
// data-home is $XDG_DATA_HOME or ~/.local/share (the Linux layout the app uses).
func InstanceParentDir() string {
	if v := os.Getenv("ROTKI_DEV_INSTANCES_DIR"); v != "" {
		return v
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataHome, devInstancesSubdir)
}

// PortIndexPath is the absolute path of the app's port registry file.
func PortIndexPath() string {
	parent := InstanceParentDir()
	if parent == "" {
		return ""
	}
	return filepath.Join(parent, portIndexFilename)
}

var sanitizeStrip = regexp.MustCompile(`[^\d._a-z-]+`)

// SanitizeInstanceName mirrors sanitizeName() in the app's paths.ts so a
// worktree's INSTANCE_NAME maps to the same key the registry stores it under:
// trim, lowercase, collapse disallowed runs to '-', trim leading/trailing '-',
// cap at 64. Returns "" if nothing survives (the app would reject such a name).
func SanitizeInstanceName(raw string) string {
	s := sanitizeStrip.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-")
	s = strings.Trim(s, "-")
	if len(s) > 64 {
		return s[:64]
	}
	return s
}

// portIndex mirrors PortIndexSchema in port-registry.ts: a name -> slot map.
type portIndex struct {
	Version int            `json:"version"`
	Slots   map[string]int `json:"slots"`
}

// ReadSlots returns the instance-name -> slot map from the port registry. A
// missing registry is not an error (no instances allocated yet) — it returns an
// empty map. Best-effort and read-only.
func ReadSlots() (map[string]int, error) {
	path := PortIndexPath()
	if path == "" {
		return map[string]int{}, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	var idx portIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, err
	}
	if idx.Slots == nil {
		idx.Slots = map[string]int{}
	}
	return idx.Slots, nil
}

// instanceSidecarFilename mirrors SIDECAR_FILENAME in the app's sidecar.ts: each
// instance directory under InstanceParentDir carries one, recording which
// worktree last started it.
const (
	instanceSidecarFilename = ".rotki-instance.json"
	instanceSidecarVersion  = 1
)

// Instance is the part of an app instance sidecar rwt reads. The app rewrites
// WorktreePath to the worktree's top level every time dev:web starts there, so
// a moved worktree leaves its instance pointing at the old path until then.
type Instance struct {
	Name         string `json:"name"`
	Branch       string `json:"branch"`
	WorktreePath string `json:"worktreePath"`
	PortSlot     int    `json:"portSlot"`
	Version      int    `json:"version"`
}

// ReadInstances lists the dev:web instances that have a readable sidecar of the
// version rwt understands, the same set the app itself would list with
// metadata. A missing instance parent means no instances. Read-only, like
// ReadSlots: rwt never writes the app's instance state.
func ReadInstances() ([]Instance, error) {
	parent := InstanceParentDir()
	if parent == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(parent)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Instance
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(parent, e.Name(), instanceSidecarFilename))
		if err != nil {
			continue
		}
		var inst Instance
		if json.Unmarshal(data, &inst) != nil || inst.Version != instanceSidecarVersion || inst.Name == "" {
			continue
		}
		out = append(out, inst)
	}
	return out, nil
}
