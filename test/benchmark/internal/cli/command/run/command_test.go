package run

import (
	"context"
	"testing"
	"time"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()

		config, err := parseConfig(benchmarkArgs(), "dev")
		if err != nil {
			t.Fatal(err)
		}

		if config.Workload.Concurrency != benchconfig.DefaultConcurrency || config.Workload.Duration != benchconfig.DefaultDuration || config.Workload.Warmup != benchconfig.DefaultWarmup {
			t.Fatalf("unexpected defaults: %+v", config)
		}
	})

	t.Run("explicit workload", func(t *testing.T) {
		t.Parallel()
		args := append(benchmarkArgs(), "--concurrency=128", "--duration=1m", "--warmup=0s")

		config, err := parseConfig(args, "dev")
		if err != nil {
			t.Fatal(err)
		}

		if config.Workload.Concurrency != 128 || config.Workload.Duration != time.Minute || config.Workload.Warmup != 0 {
			t.Fatalf("unexpected workload: %+v", config)
		}
	})

	t.Run("compact output", func(t *testing.T) {
		t.Parallel()

		config, err := parseConfig(append(benchmarkArgs(), "--summary=true"), "dev")
		if err != nil || !config.Summary {
			t.Fatalf("expected compact output, got %v, %v", config.Summary, err)
		}
	})

	t.Run("scheduler batch metadata", func(t *testing.T) {
		t.Parallel()

		config, err := parseConfig(append(benchmarkArgs(), "--scheduler-batch-size=512"), "dev")
		if err != nil || config.Outage.SchedulerBatchSize != 512 {
			t.Fatalf("unexpected scheduler batch configuration: %+v, %v", config.Outage, err)
		}
	})

	t.Run("invalid scheduler batch metadata", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig(append(benchmarkArgs(), "--scheduler-batch-size=1025"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("invalid concurrency", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig(append(benchmarkArgs(), "--concurrency=0"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("invalid duration", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig(append(benchmarkArgs(), "--duration=0s"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("negative warmup", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig(append(benchmarkArgs(), "--warmup=-1s"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("missing required flags", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig(nil, "dev"); err == nil {
			t.Fatal("expected required flag error")
		}
	})

	t.Run("positional arguments", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig(append(benchmarkArgs(), "unexpected"), "dev"); err == nil {
			t.Fatal("expected positional argument error")
		}
	})

	t.Run("help", func(t *testing.T) {
		t.Parallel()

		if _, err := parseConfig([]string{"--help"}, "dev"); !tinyflags.IsHelpRequested(err) {
			t.Fatalf("expected help, got %v", err)
		}
	})
}

// benchmarkArgs supplies the required connection and seed file flags.
func benchmarkArgs() []string {
	return []string{
		"--url=http://127.0.0.1:8080",
		"--metrics-url=http://127.0.0.1:8081/metrics",
		"--ids=signals.txt",
	}
}

func TestReplicaFlags(t *testing.T) {
	t.Parallel()
	t.Run("parses non-ingestion observers", func(t *testing.T) {
		t.Parallel()
		args := append(benchmarkArgs(), "--observer-metrics-url=http://worker/metrics", "--topology=split", "--process-count=2")

		config, err := parseConfig(args, "dev")
		if err != nil {
			t.Fatal(err)
		}

		if len(config.Observers) != 1 || config.Observers[0].MetricsURL != "http://worker/metrics" || config.Topology != "split" || config.ProcessCount != 2 {
			t.Fatalf("unexpected observer settings: %+v", config)
		}
	})

	t.Run("rejects unmatched observer containers", func(t *testing.T) {
		t.Parallel()
		args := append(benchmarkArgs(), "--observer-containers=worker")

		if _, err := parseConfig(args, "dev"); err == nil {
			t.Fatal("expected unmatched observer error")
		}
	})

	t.Run("preserves matched listener order", func(t *testing.T) {
		t.Parallel()
		args := []string{
			"--url=http://a,http://b",
			"--metrics-url=http://ma/metrics,http://mb/metrics",
			"--echo-container=echo-a,echo-b",
			"--postgres-container=db",
			"--ids=signals.txt",
		}

		config, err := parseConfig(args, "dev")
		if err != nil {
			t.Fatal(err)
		}

		if len(config.Replicas) != 2 || config.Replicas[1] != (benchconfig.Replica{
			URL:        "http://b",
			MetricsURL: "http://mb/metrics",
			Container:  "echo-b",
		}) {
			t.Fatalf("incorrect replicas: %+v", config.Replicas)
		}
	})

	t.Run("rejects mismatched endpoint counts", func(t *testing.T) {
		t.Parallel()
		args := []string{
			"--url=http://a,http://b",
			"--metrics-url=http://ma/metrics",
			"--ids=signals.txt",
		}

		if _, err := parseConfig(args, "dev"); err == nil {
			t.Fatal("expected unmatched metrics error")
		}
	})
}

func TestExtendedDiagnosticsFlags(t *testing.T) {
	t.Parallel()
	args := append(benchmarkArgs(), "--echo-container=echo", "--postgres-container=postgres", "--diagnostics-interval=2s")

	config, err := parseConfig(args, "dev")
	if err != nil {
		t.Fatal(err)
	}

	if config.DiagnosticsInterval != 2*time.Second {
		t.Fatalf("unexpected diagnostic interval: %s", config.DiagnosticsInterval)
	}

	if _, err := parseConfig(append(benchmarkArgs(), "--diagnostics-interval=2s"), "dev"); err == nil {
		t.Fatal("expected Docker fixture validation error")
	}
}

func TestPlannerDiagnosticFlags(t *testing.T) {
	t.Parallel()
	args := append(benchmarkArgs(), "--echo-container=echo", "--postgres-container=postgres", "--history-per-signal=100", "--analyze-after-warmup=true", "--explain-sample-rate=0.001")

	config, err := parseConfig(args, "dev")
	if err != nil {
		t.Fatal(err)
	}

	if config.Database.HistoryPerSignal != 100 || !config.Database.AnalyzeAfterWarmup || config.Database.ExplainSampleRate != 0.001 {
		t.Fatalf("unexpected planner settings: %+v", config.Database)
	}
}

func TestProfilingFlags(t *testing.T) {
	t.Run("reads capture options and token", func(t *testing.T) {
		t.Setenv("ECHO_BENCHMARK_PROFILE_TOKEN", "0123456789abcdef0123456789abcdef")
		args := append(benchmarkArgs(), "--duration=60s", "--output=profile.json", "--profile-mode=cpu", "--profile-url=http://127.0.0.1:12345", "--profile-duration=30s")

		config, err := parseConfig(args, "dev")
		require.NoError(t, err)
		assert.Equal(t, "cpu", string(config.Profiling.Mode))
		assert.Equal(t, 30*time.Second, config.Profiling.Duration)
		assert.NotEmpty(t, config.Profiling.Token)
	})
}

func TestEventIndexFlags(t *testing.T) {
	t.Parallel()
	args := append(benchmarkArgs(), "--echo-container=echo", "--postgres-container=postgres", "--event-age-index=brin", "--expired-history-per-signal=100")

	config, err := parseConfig(args, "dev")
	if err != nil {
		t.Fatal(err)
	}

	if config.Database.EventAgeIndex != "brin" || config.Database.ExpiredHistoryPerSignal != 100 {
		t.Fatalf("unexpected history index settings: %+v", config.Database)
	}
}

// parseConfig parses the registered run command without executing measurement.
func parseConfig(args []string, version string) (benchconfig.Config, error) {
	root := tinyflags.NewCommand("echo-benchmark", tinyflags.ContinueOnError).RequireCommand()
	root.Version(version)
	root.EnvPrefix("ECHO_BENCHMARK_")
	command := root.Command("run", "Measure throughput")
	config := registerFlags(command)
	command.Run(func(context.Context) error { return nil })

	if _, err := root.ParseRunner(append([]string{"run"}, args...)); err != nil {
		return benchconfig.Config{}, err
	}

	return *config, nil
}

func TestEnvironmentFlags(t *testing.T) {
	t.Setenv("ECHO_BENCHMARK__CONCURRENCY", "128")

	config, err := parseConfig(benchmarkArgs(), "dev")
	if err != nil || config.Workload.Concurrency != 128 {
		t.Fatalf("unexpected environment configuration: %+v, %v", config.Workload, err)
	}
}
