package cli

import (
	"testing"
	"time"

	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/test/benchmark/internal/benchmark"
)

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		config, err := Parse(benchmarkArgs(), "dev")
		if err != nil {
			t.Fatal(err)
		}
		if config.Concurrency != benchmark.DefaultConcurrency || config.Duration != benchmark.DefaultDuration || config.Warmup != benchmark.DefaultWarmup {
			t.Fatalf("unexpected defaults: %+v", config)
		}
	})

	t.Run("explicit workload", func(t *testing.T) {
		t.Parallel()
		args := append(benchmarkArgs(), "--concurrency=128", "--duration=1m", "--warmup=0s")
		config, err := Parse(args, "dev")
		if err != nil {
			t.Fatal(err)
		}
		if config.Concurrency != 128 || config.Duration != time.Minute || config.Warmup != 0 {
			t.Fatalf("unexpected workload: %+v", config)
		}
	})

	t.Run("invalid concurrency", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse(append(benchmarkArgs(), "--concurrency=0"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("invalid duration", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse(append(benchmarkArgs(), "--duration=0s"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("negative warmup", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse(append(benchmarkArgs(), "--warmup=-1s"), "dev"); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("missing required flags", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse(nil, "dev"); err == nil {
			t.Fatal("expected required flag error")
		}
	})

	t.Run("positional arguments", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse(append(benchmarkArgs(), "unexpected"), "dev"); err == nil {
			t.Fatal("expected positional argument error")
		}
	})

	t.Run("help", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse([]string{"--help"}, "dev"); !tinyflags.IsHelpRequested(err) {
			t.Fatalf("expected help, got %v", err)
		}
	})

	t.Run("version", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse([]string{"--version"}, "dev"); !tinyflags.IsVersionRequested(err) {
			t.Fatalf("expected version, got %v", err)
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
