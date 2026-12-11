// Package docker executes diagnostic commands and samples container resources.
package docker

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

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

const (
	// resourceSampleInterval spaces Docker statistics requests.
	resourceSampleInterval = 2 * time.Second
	// CommandTimeout bounds diagnostic Docker commands.
	CommandTimeout = 15 * time.Second
)

// Containers identifies the disposable database and application containers.
type Containers struct {
	// Echo contains the application container names in listener order.
	Echo []string
	// Postgres identifies the database container.
	Postgres string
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

// Output executes one bounded diagnostic command against the disposable fixture.
func Output(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, CommandTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("docker %s diagnostics: %w", args[0], err)
	}
	return output, nil
}

// Sample collects Docker statistics until the measured phase finishes.
func Sample(ctx context.Context, containers Containers) (map[string]benchreport.ResourceUsage, error) {
	samples := make(map[string]benchreport.ResourceUsage)
	if len(containers.Echo) == 0 {
		return samples, nil
	}
	ticker := time.NewTicker(resourceSampleInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		args := []string{"stats", "--no-stream", "--format", "{{json .}}", containers.Postgres}
		args = append(args, containers.Echo...)
		output, err := Output(ctx, args...)
		if ctx.Err() != nil {
			return samples, nil
		}
		if err != nil {
			return nil, err
		}
		if err := mergeDockerStats(samples, output, containers); err != nil {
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
func mergeDockerStats(samples map[string]benchreport.ResourceUsage, output []byte, containers Containers) error {
	seen := make(map[string]bool)
	var echoCPU float64
	var echoMemory int64
	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		var stat dockerStat
		if err := json.Unmarshal(scanner.Bytes(), &stat); err != nil {
			return err
		}

		role, err := dockerRole(containers, stat.Name)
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
		if role != "postgres" {
			echoCPU += cpu
			echoMemory += memory
		}
		recordResourceSample(samples, role, cpu, memory)
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(seen) != 1+len(containers.Echo) {
		return errors.New("incomplete Docker stats sample")
	}
	if len(containers.Echo) > 1 {
		recordResourceSample(samples, "echo", echoCPU, echoMemory)
	}
	return nil
}

// recordResourceSample updates CPU and memory statistics for one sampling interval.
func recordResourceSample(samples map[string]benchreport.ResourceUsage, role string, cpu float64, memory int64) {
	sample := samples[role]
	sample.Samples++
	sample.MeanCPUPercent += (cpu - sample.MeanCPUPercent) / float64(sample.Samples)
	sample.PeakCPUPercent = max(sample.PeakCPUPercent, cpu)
	sample.PeakMemoryBytes = max(sample.PeakMemoryBytes, memory)
	samples[role] = sample
}

// dockerRole maps a container name to its fixed benchmark role.
func dockerRole(containers Containers, name string) (string, error) {
	if name == containers.Postgres {
		return "postgres", nil
	}
	for i, container := range containers.Echo {
		if name == container {
			if len(containers.Echo) == 1 {
				return "echo", nil
			}
			return fmt.Sprintf("echo-%d", i+1), nil
		}
	}
	return "", errors.New("unexpected Docker stats container")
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
