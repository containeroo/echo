package main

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

// sourceState records the exact revision and tracked/untracked source fingerprints.
type sourceState struct {
	// revision records the commit ID.
	revision string
	// dirty marks uncommitted changes.
	dirty bool
	// components captures each independently compared checkout component.
	components map[string][32]byte
}

// captureSource refuses to identify a build if any Git snapshot fails.
func captureSource(ctx context.Context) (sourceState, error) {
	state := sourceState{components: make(map[string][32]byte)}
	for _, item := range []struct {
		name string
		args []string
	}{
		{
			"revision",
			[]string{"rev-parse", "HEAD"},
		},
		{
			"status",
			[]string{"status", "--porcelain", "--untracked-files=all"},
		},
		{
			"tracked-diff",
			[]string{
				"diff", "HEAD",
				"--binary",
				"--no-ext-diff",
				"--no-textconv",
				"--no-color",
			},
		},
		{
			"untracked-paths",
			[]string{"ls-files", "--others", "--exclude-standard", "-z"},
		},
	} {

		data, err := exec.CommandContext(ctx, "git", item.args...).Output()
		if err != nil {
			return state, fmt.Errorf("git %s: %w", item.name, err)
		}

		state.components[item.name] = sha256.Sum256(data)
		switch item.name {
		case "revision":
			state.revision = strings.TrimSpace(string(data))
		case "status":
			state.dirty = len(data) > 0
		case "untracked-paths":
			digest, err := untrackedDigest(data)
			if err != nil {
				return state, err
			}

			state.components["untracked-content"] = digest
		}
	}

	if state.revision == "" {
		return state, errors.New("empty Git revision")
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

// compareSource identifies changed components without exposing source contents.
func compareSource(before, after sourceState) error {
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
