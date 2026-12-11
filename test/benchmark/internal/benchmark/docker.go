package benchmark

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// resourceSampleInterval spaces Docker statistics requests.
	resourceSampleInterval = 2 * time.Second
	// dockerCommandTimeout bounds diagnostic Docker commands.
	dockerCommandTimeout = 15 * time.Second
)

// StorageGrowth records the database size change and WAL insertion bytes across the measured phase.
type StorageGrowth struct {
	// DatabaseBytes is the signed physical database size difference.
	DatabaseBytes int64 `json:"database_bytes"`
	// WALBytes is the WAL insertion position difference.
	WALBytes int64 `json:"wal_bytes"`
}

// ResourceUsage summarizes sampled container usage, not an exact lifetime peak or integrated CPU measurement.
type ResourceUsage struct {
	// Samples counts completed resource observations.
	Samples int `json:"samples"`
	// MeanCPUPercent is the arithmetic mean of sampled Docker CPU percentages.
	MeanCPUPercent float64 `json:"mean_cpu_percent"`
	// PeakCPUPercent is the largest sampled Docker CPU percentage.
	PeakCPUPercent float64 `json:"peak_cpu_percent"`
	// PeakMemoryBytes is the largest sampled Docker memory usage in bytes.
	PeakMemoryBytes int64 `json:"peak_memory_bytes"`
}

// dockerStat contains only the Docker statistics fields used by the benchmark.
type dockerStat struct {
	// Name identifies the sampled container.
	Name string `json:"Name"`
	// CPUPercent is Docker's displayed CPU percentage.
	CPUPercent string `json:"CPUPerc"`
	// MemoryUsage is Docker's displayed usage and limit.
	MemoryUsage string `json:"MemUsage"`
}

// dockerOutput executes one bounded diagnostic command against the disposable fixture.
func dockerOutput(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, dockerCommandTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s diagnostics: %w", args[0], err)
	}
	return output, nil
}

// storageSnapshot reads absolute allocation and WAL position from PostgreSQL in one statement.
func storageSnapshot(ctx context.Context, container string) (StorageGrowth, error) {
	output, err := dockerOutput(
		ctx,
		"exec", container,
		"psql", "-X", "-qAt", "-F", " ", "-v",
		"ON_ERROR_STOP=1",
		"-U", "postgres",
		"-d", "postgres",
		"-c", "SELECT pg_database_size(current_database()), pg_wal_lsn_diff(pg_current_wal_insert_lsn(), '0/0')::bigint",
	)
	if err != nil {
		return StorageGrowth{}, err
	}
	var snapshot StorageGrowth
	if _, err := fmt.Sscan(string(output), &snapshot.DatabaseBytes, &snapshot.WALBytes); err != nil {
		return StorageGrowth{}, fmt.Errorf("decode storage snapshot: %w", err)
	}
	return snapshot, nil
}

// storageDifference calculates growth and rejects a decreasing WAL insertion position.
func storageDifference(before, after StorageGrowth) (StorageGrowth, error) {
	if after.WALBytes < before.WALBytes {
		return StorageGrowth{}, errors.New("WAL position decreased during benchmark")
	}
	return StorageGrowth{DatabaseBytes: after.DatabaseBytes - before.DatabaseBytes, WALBytes: after.WALBytes - before.WALBytes}, nil
}

// sampleResources collects Docker statistics until the measured phase finishes.
func sampleResources(ctx context.Context, config Config) (map[string]ResourceUsage, error) {
	samples := make(map[string]ResourceUsage)
	if config.EchoContainer == "" {
		return samples, nil
	}
	ticker := time.NewTicker(resourceSampleInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		output, err := dockerOutput(ctx, "stats", "--no-stream", "--format", "{{json .}}", config.EchoContainer, config.PostgresContainer)
		if ctx.Err() != nil {
			return samples, nil
		}
		if err != nil {
			return nil, err
		}
		if err := mergeDockerStats(samples, output, config); err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return samples, nil
		case <-ticker.C:
		}
	}
	return samples, nil
}

// mergeDockerStats aggregates one sample and rejects malformed or incomplete observations.
func mergeDockerStats(samples map[string]ResourceUsage, output []byte, config Config) error {
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		var stat dockerStat
		if err := json.Unmarshal(scanner.Bytes(), &stat); err != nil {
			return err
		}

		role, err := dockerRole(config, stat.Name)
		if err != nil {
			return err
		}

		if seen[role] {
			return errors.New("duplicate Docker stats container")
		}

		seen[role] = true
		cpu, memory, err := stat.values()
		if err != nil {
			return err
		}
		sample := samples[role]
		sample.Samples++
		sample.MeanCPUPercent += (cpu - sample.MeanCPUPercent) / float64(sample.Samples)
		sample.PeakCPUPercent = max(sample.PeakCPUPercent, cpu)
		sample.PeakMemoryBytes = max(sample.PeakMemoryBytes, memory)
		samples[role] = sample
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	if len(seen) != 2 {
		return errors.New("incomplete Docker stats sample")
	}

	return nil
}

// dockerRole maps a container name to its fixed benchmark role.
func dockerRole(config Config, name string) (string, error) {
	switch name {
	case config.EchoContainer:
		return "echo", nil
	case config.PostgresContainer:
		return "postgres", nil
	default:
		return "", errors.New("unexpected Docker stats container")
	}
}

// values parses the CPU and memory fields from a Docker stats observation.
func (s dockerStat) values() (float64, int64, error) {
	cpu, err := strconv.ParseFloat(strings.TrimSuffix(s.CPUPercent, "%"), 64)
	if err != nil || cpu < 0 || math.IsNaN(cpu) || math.IsInf(cpu, 0) {
		return 0, 0, fmt.Errorf("invalid Docker CPU sample: %q", s.CPUPercent)
	}
	memory, err := parseMemoryBytes(s.MemoryUsage)
	return cpu, memory, err
}

// parseMemoryBytes converts Docker's rounded IEC or SI usage value into bytes.
func parseMemoryBytes(value string) (int64, error) {
	usage, _, _ := strings.Cut(value, "/")
	usage = strings.TrimSpace(usage)
	split := strings.IndexFunc(usage, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if split <= 0 {
		return 0, fmt.Errorf("invalid Docker memory sample: %q", value)
	}
	number, err := strconv.ParseFloat(usage[:split], 64)
	if err != nil {
		return 0, err
	}
	multiplier, ok := map[string]float64{
		"B":   1,
		"kB":  1000,
		"KB":  1000,
		"MB":  1e6,
		"GB":  1e9,
		"TB":  1e12,
		"KiB": 1024,
		"MiB": 1048576,
		"GiB": 1073741824,
		"TiB": 1099511627776,
	}[strings.TrimSpace(usage[split:])]
	if !ok || number < 0 || number*multiplier >= math.Exp2(63) {
		return 0, fmt.Errorf("invalid Docker memory unit or size: %q", value)
	}
	return int64(math.Round(number * multiplier)), nil
}
