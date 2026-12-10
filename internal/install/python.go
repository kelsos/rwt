package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ciEnvFile is where a rotki base pins the Python version its CI runs, and
// ciSetupDirs are where its setup-python step can live: a workflow, or a
// composite action the workflows share (develop moved it into
// .github/actions/setup-python-uv).
const ciEnvFile = ".github/.env.ci"

var ciSetupDirs = []string{".github/workflows", ".github/actions"}

var pythonVersionLine = regexp.MustCompile(`(?m)^PYTHON_VERSION=(\d+)\.(\d+)`)

// uvPythonRequest is the --python request that gives a worktree the same
// interpreter build its base's CI uses.
//
// No base ships a .python-version, so a bare uv sync takes whatever satisfies
// requires-python, and uv prefers its newest managed build, which can be the
// free-threaded one. That is right for a base whose CI runs free-threaded, and
// wrong for one that does not: bugfixes still locks packages with no
// free-threaded wheel, whose source builds then fail. "3.14t" asks for the
// free-threaded build and "3.14+gil" excludes it, so each base gets what its CI
// tests against. When the env file or every CI YAML file is missing or
// unreadable it returns false and uv chooses as before.
func uvPythonRequest(worktree string) (string, bool) {
	env, err := os.ReadFile(filepath.Join(worktree, ciEnvFile))
	if err != nil {
		return "", false
	}
	m := pythonVersionLine.FindSubmatch(env)
	if m == nil {
		return "", false
	}
	minor := string(m[1]) + "." + string(m[2])

	freeThreaded, read := ciSetsFreeThreaded(worktree)
	if !read {
		return "", false
	}
	if freeThreaded {
		return minor + "t", true
	}
	return minor + "+gil", true
}

// ciSetsFreeThreaded reports whether any workflow or action YAML under
// ciSetupDirs sets `freethreaded: true`, and whether it read any YAML at all.
func ciSetsFreeThreaded(worktree string) (freeThreaded, read bool) {
	for _, dir := range ciSetupDirs {
		_ = filepath.WalkDir(filepath.Join(worktree, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if ext := filepath.Ext(path); ext != ".yml" && ext != ".yaml" {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			read = true
			if strings.Contains(string(body), "freethreaded: true") {
				freeThreaded = true
				return fs.SkipAll
			}
			return nil
		})
		if freeThreaded {
			return true, true
		}
	}
	return false, read
}
