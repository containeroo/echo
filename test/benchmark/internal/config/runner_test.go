package config

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	t.Parallel()

	t.Run("outage requires Docker and sufficient time", func(t *testing.T) {
		t.Parallel()
		config := Config{
			Replicas: []Replica{
				{URL: "http://localhost", MetricsURL: "http://localhost/metrics"},
			},
			Workload: Workload{
				IDsFile:     "ids",
				Concurrency: 32,
				Duration:    time.Minute,
			},
			Outage: Outage{Signals: 100},
		}

		if err := config.Validate(); err == nil {
			t.Fatal("expected missing Docker fixture error")
		}

		config.Replicas[0].Container = "echo"
		config.Database.Container = "postgres"

		if err := config.Validate(); err != nil {
			t.Fatal(err)
		}

		config.Workload.Duration = OutageStartDelay

		if err := config.Validate(); err == nil {
			t.Fatal("expected invalid duration error")
		}
	})

	t.Run("replica ordering and diagnostic completeness", func(t *testing.T) {
		t.Parallel()
		config := Config{
			Replicas: []Replica{
				{
					URL:        "a",
					MetricsURL: "ma",
					Container:  "ca",
				},
				{
					URL:        "b",
					MetricsURL: "mb",
					Container:  "cb",
				},
			},
			Workload: Workload{
				IDsFile:     "ids",
				Concurrency: 32,
				Duration:    time.Minute,
			},
			Database: Database{Container: "postgres"},
		}

		if err := config.Validate(); err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(config.ApplicationURLs(), []string{"a", "b"}) ||
			!reflect.DeepEqual(config.ContainerNames(), []string{"ca", "cb"}) {
			t.Fatal("replica order changed")
		}
		config.Replicas[1].Container = ""

		if err := config.Validate(); err == nil {
			t.Fatal("expected incomplete diagnostics error")
		}

		config.Replicas[1].Container = "ca"

		if err := config.Validate(); err == nil {
			t.Fatal("expected duplicate container error")
		}

		config.Replicas[1].Container = "cb"
		config.Replicas[1].MetricsURL = "ma"

		if err := config.Validate(); err == nil {
			t.Fatal("expected duplicate metrics endpoint error")
		}

		config.Replicas[1].MetricsURL = "mb"
		config.Observers = []Observer{{MetricsURL: "mc", Container: "cc"}}
		config.ProcessCount = 3

		if err := config.Validate(); err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(config.ContainerNames(), []string{"ca", "cb", "cc"}) {
			t.Fatal("observer missing from Docker diagnostics")
		}
		config.Observers[0].MetricsURL = "ma"

		if err := config.Validate(); err == nil {
			t.Fatal("expected duplicate observer metrics endpoint error")
		}
	})
}

func TestDiagnosticsInterval(t *testing.T) {
	t.Parallel()
	config := Config{DiagnosticsInterval: time.Second}

	if err := config.validateDiagnostics(); err == nil {
		t.Fatal("expected missing Docker fixture error")
	}

	config.Database.Container = "postgres"

	if err := config.validateDiagnostics(); err != nil {
		t.Fatal(err)
	}

	config.DiagnosticsInterval = time.Millisecond

	if err := config.validateDiagnostics(); err == nil {
		t.Fatal("expected invalid interval error")
	}

	config.DiagnosticsInterval = 0

	if err := config.validateDiagnostics(); err != nil {
		t.Fatal(err)
	}
}

func TestPlannerDiagnostics(t *testing.T) {
	t.Parallel()
	config := Config{Database: Database{
		HistoryPerSignal:   100,
		AnalyzeAfterWarmup: true,
		ExplainSampleRate:  0.001,
	}}

	if err := config.validateDiagnostics(); err == nil {
		t.Fatal("expected missing Docker fixture error")
	}

	config.Database.Container = "postgres"

	if err := config.validateDiagnostics(); err != nil {
		t.Fatal(err)
	}

	config.Database.ExplainSampleRate = 2

	if err := config.validateDiagnostics(); err == nil {
		t.Fatal("expected invalid sampling rate error")
	}

	config.Database.ExplainSampleRate = 0
	config.Database.HistoryPerSignal = 1001

	if err := config.validateDiagnostics(); err == nil {
		t.Fatal("expected invalid history population error")
	}
}

func TestEventIndexExperiment(t *testing.T) {
	t.Parallel()
	t.Run("valid fixture variants", func(t *testing.T) {
		t.Parallel()
		d := Database{
			Container:               "postgres",
			EventAgeIndex:           "brin",
			ExpiredHistoryPerSignal: 100,
		}

		if err := d.validateFixture(); err != nil {
			t.Fatal(err)
		}

		d.EventAgeIndex = "btree"

		if err := d.validateFixture(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("reject unknown index", func(t *testing.T) {
		t.Parallel()
		d := Database{Container: "postgres", EventAgeIndex: "hash"}

		if err := d.validateFixture(); err == nil {
			t.Fatal("expected invalid index error")
		}
	})
	t.Run("isolate age and count retention", func(t *testing.T) {
		t.Parallel()
		d := Database{
			Container:               "postgres",
			ExpiredHistoryPerSignal: 100,
			PingHistoryLimit:        100,
		}

		if err := d.validateFixture(); err == nil {
			t.Fatal("expected conflicting retention policy error")
		}
	})
	t.Run("require disposable database", func(t *testing.T) {
		t.Parallel()
		d := Database{EventAgeIndex: "brin"}

		if err := d.validateFixture(); err == nil {
			t.Fatal("expected missing database error")
		}

		d = Database{ExpiredHistoryPerSignal: 100}

		if err := d.validateFixture(); err == nil {
			t.Fatal("expected missing database error")
		}
	})
}

func TestClientConfiguration(t *testing.T) {
	t.Parallel()
	t.Run("host defaults", func(t *testing.T) {
		t.Parallel()

		if err := (Config{}).validateClient(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("incomplete remote settings", func(t *testing.T) {
		t.Parallel()
		c := Config{Workload: Workload{ClientNetwork: "fixture"}}

		if err := c.validateClient(); err == nil {
			t.Fatal("expected incomplete client error")
		}
	})
	t.Run("requires database fixture", func(t *testing.T) {
		t.Parallel()
		c := Config{Workload: Workload{
			ClientNetwork:   "fixture",
			ClientImage:     "worker:fixture",
			ClientContainer: "fixture-client",
		}}

		if err := c.validateClient(); err == nil {
			t.Fatal("expected missing database error")
		}

		c.Database.Container = "fixture-postgres"

		if err := c.validateClient(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSchedulerBatchMetadata(t *testing.T) {
	t.Parallel()
	t.Run("unspecified", func(t *testing.T) {
		t.Parallel()

		if err := (Config{}).validateOutage(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("maximum", func(t *testing.T) {
		t.Parallel()

		if err := (Config{Outage: Outage{SchedulerBatchSize: 1024}}).validateOutage(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("above maximum", func(t *testing.T) {
		t.Parallel()

		if err := (Config{Outage: Outage{SchedulerBatchSize: 1025}}).validateOutage(); err == nil {
			t.Fatal("expected invalid scheduler batch size")
		}
	})
	t.Run("negative", func(t *testing.T) {
		t.Parallel()

		if err := (Config{Outage: Outage{SchedulerBatchSize: -1}}).validateOutage(); err == nil {
			t.Fatal("expected invalid scheduler batch size")
		}
	})
}

func TestBurstPhases(t *testing.T) {
	t.Parallel()
	valid := Config{
		Workload: Workload{Burst: true, Duration: time.Second},
		Database: Database{Container: "postgres", PingHistoryLimit: 500},
	}
	require.NoError(t, valid.validatePhases())

	t.Run("requires database verification", func(t *testing.T) {
		t.Parallel()
		c := valid
		c.Database.Container = ""
		require.ErrorContains(t, c.validatePhases(), "PostgreSQL container")
	})
	t.Run("warmup would advance the sequence", func(t *testing.T) {
		t.Parallel()
		c := valid
		c.Workload.Warmup = time.Second
		require.ErrorContains(t, c.validatePhases(), "without warmup")
	})
	t.Run("preloaded history would invalidate coverage", func(t *testing.T) {
		t.Parallel()
		c := valid
		c.Database.HistoryPerSignal = 1
		require.ErrorContains(t, c.validatePhases(), "empty ring")
	})
}
