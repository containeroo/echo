package secret

import (
	"io"
	"os"
	"strings"

	"github.com/containeroo/resolver"
)

// mountDirectory is the administrator-provisioned read-only secret directory.
const mountDirectory = "/run/echo-secrets"

// Expand resolves named references in one pass without interpreting resolved credentials.
func Expand(value string, lookup func(string) (string, error)) (string, error) {
	if !strings.Contains(value, "${") {
		return value, nil
	}

	var out strings.Builder

	for {
		before, after, found := strings.Cut(value, "${")
		out.WriteString(before)

		if !found {
			break
		}

		name, rest, closed := strings.Cut(after, "}")
		if !closed || !ValidName(name) {
			return "", ErrInvalid
		}

		resolved, err := lookup(name)
		if err != nil {
			return "", err
		}

		out.WriteString(resolved)
		if out.Len() > MaxValueSize {
			return "", ErrInvalid
		}

		value = rest // do not recursively expand references inside resolved credentials
	}

	if out.Len() > MaxValueSize {
		return "", ErrInvalid
	}
	return out.String(), nil
}

// Read resolves only validated external bindings or returns a stored literal unchanged.
func Read(source Source, value string) (string, error) {
	if err := Validate(Input{
		Name:   "credential",
		Source: source,
		Value:  value,
	}); err != nil {
		return "", ErrUnavailable
	}

	if source == Encrypted {
		return value, nil
	}

	registry := resolver.NewRegistry(
		resolver.WithEmptyValuePolicy(resolver.RejectBlank),
		resolver.WithUnknownSchemePolicy(resolver.ErrorOnUnknown),
	)
	registry.Register("env:", &resolver.EnvResolver{})
	registry.Register("file:", resolver.ResolverFunc(readMountedFile))

	resolved, err := registry.ResolveVariable(string(source) + ":" + value)
	if err != nil || len(resolved) > MaxValueSize {
		return "", ErrUnavailable
	}
	return resolved, nil
}

// readMountedFile confines symlink traversal to the dedicated mount and bounds reads.
func readMountedFile(name string) (string, error) {
	return readSecretFile(mountDirectory, name)
}

// readSecretFile reads one regular file within a specified trusted directory.
func readSecretFile(directory, name string) (string, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", ErrUnavailable
	}
	defer root.Close() //nolint:errcheck

	info, err := root.Stat(name)
	if err != nil || !validSecretFile(info) {
		return "", ErrUnavailable
	}

	file, err := root.Open(name)
	if err != nil {
		return "", ErrUnavailable
	}
	defer file.Close() //nolint:errcheck

	info, err = file.Stat() // revalidate the opened file in case the directory entry changed after Stat
	if err != nil || !validSecretFile(info) {
		return "", ErrUnavailable
	}

	data, err := io.ReadAll(io.LimitReader(file, MaxValueSize+1)) // detect overflow without an unbounded read
	if err != nil || len(data) > MaxValueSize {
		return "", ErrUnavailable
	}

	// Drop trailing line endings from mounted files without stripping meaningful credential spaces.
	return strings.TrimRight(string(data), "\r\n"), nil
}

// validSecretFile accepts only regular files within the credential size limit.
func validSecretFile(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Size() <= MaxValueSize
}
