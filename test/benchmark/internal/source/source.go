// Package source verifies the Git checkout used to build benchmark binaries.
package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// State records the exact revision and tracked/untracked source fingerprints.
type State struct {
	// Revision records the commit ID.
	Revision string
	// Dirty marks uncommitted changes.
	Dirty bool
	// components captures each independently compared checkout component.
	components map[string][32]byte
}

// checkoutQuery describes a Git command contributing to the source fingerprint.
type checkoutQuery struct {
	// name identifies the fingerprint component.
	name string
	// args contains the Git command and its arguments.
	args []string
}

// Capture refuses to identify a build if any Git snapshot fails.
func Capture(ctx context.Context) (State, error) {
	state := State{
		components: make(map[string][32]byte),
	}

	queries := []checkoutQuery{
		{
			name: "revision",
			args: []string{"rev-parse", "HEAD"},
		},
		{
			name: "status",
			args: []string{
				"status",
				"--porcelain",
				"--untracked-files=all",
			},
		},
		{
			name: "tracked-diff",
			args: []string{
				"diff", "HEAD",
				"--binary",
				"--no-ext-diff",
				"--no-textconv",
				"--no-color",
			},
		},
		{
			name: "untracked-paths",
			args: []string{
				"ls-files",
				"--others",
				"--exclude-standard",
				"-z",
			},
		},
	}

	for _, item := range queries {
		data, err := exec.CommandContext(ctx, "git", item.args...).Output()
		if err != nil {
			return state, fmt.Errorf("git %s: %w", item.name, err)
		}

		state.components[item.name] = sha256.Sum256(data)
		switch item.name {
		case "revision":
			state.Revision = strings.TrimSpace(string(data))
		case "status":
			state.Dirty = len(data) > 0
		case "untracked-paths":
			digest, err := untrackedDigest(data)
			if err != nil {
				return state, err
			}

			state.components["untracked-content"] = digest
		}
	}

	if state.Revision == "" {
		return state, errors.New("empty git revision")
	}

	return state, nil
}

// untrackedDigest hashes each listed file without printing or loading its contents into memory.
func untrackedDigest(paths []byte) ([32]byte, error) {
	digest := sha256.New()

	for path := range bytes.SplitSeq(paths, []byte{0}) {
		if len(path) == 0 {
			continue
		}

		file, err := os.Open(string(path))
		if err != nil {
			return [32]byte{}, err
		}

		content := sha256.New()

		_, err = io.Copy(content, file)
		closeErr := file.Close()

		if err := errors.Join(err, closeErr); err != nil {
			return [32]byte{}, err
		}

		// Fixed-size digests preserve file boundaries; paths are hashed separately.
		_, _ = digest.Write(content.Sum(nil))
	}

	var sum [32]byte
	copy(sum[:], digest.Sum(nil))

	return sum, nil
}

// Compare identifies changed components without exposing source contents.
func Compare(before, after State) error {
	changed := false
	for _, name := range []string{"revision", "status", "tracked-diff", "untracked-paths", "untracked-content"} {
		if before.components[name] != after.components[name] {
			fmt.Fprintln(os.Stderr, "  Changed checkout component:", name)
			changed = true
		}
	}

	if changed {
		return errors.New("checkout changed while benchmark binaries were being built; rerun the benchmark")
	}

	return nil
}
