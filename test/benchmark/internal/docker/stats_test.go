package docker

import (
	"testing"

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestMergeDockerStats(t *testing.T) {
	t.Parallel()
	config := Containers{
		Echo:     []string{"echo-fixture"},
		Postgres: "db-fixture",
	}
	samples := make(map[string]benchreport.ResourceUsage)
	first := []byte(`{"Name":"echo-fixture","CPUPerc":"120.5%","MemUsage":"10MiB / 2GiB"}
{"Name":"db-fixture","CPUPerc":"300%","MemUsage":"1GiB / 2GiB"}`)
	second := []byte(`{"Name":"echo-fixture","CPUPerc":"79.5%","MemUsage":"12MiB / 2GiB"}
{"Name":"db-fixture","CPUPerc":"100%","MemUsage":"512MiB / 2GiB"}`)

	if err := mergeDockerStats(samples, first, config); err != nil {
		t.Fatal(err)
	}

	if err := mergeDockerStats(samples, second, config); err != nil {
		t.Fatal(err)
	}

	if got := samples["echo"]; got.Samples != 2 || got.MeanCPUPercent != 100 || got.PeakCPUPercent != 120.5 || got.PeakMemoryBytes != 12*1048576 {
		t.Fatalf("unexpected Echo sample: %+v", got)
	}
	if got := samples["postgres"]; got.MeanCPUPercent != 200 || got.PeakMemoryBytes != 1073741824 {
		t.Fatalf("unexpected PostgreSQL sample: %+v", got)
	}

	if err := mergeDockerStats(
		samples,
		[]byte(`{"Name":"echo-fixture","CPUPerc":"0%","MemUsage":"1MiB / 2GiB"}`),
		config,
	); err == nil {
		t.Fatal("expected incomplete observation error")
	}
}

func TestMergeReplicaStats(t *testing.T) {
	t.Parallel()
	containers := Containers{
		Echo:     []string{"echo-a", "echo-b"},
		Postgres: "db",
	}
	samples := make(map[string]benchreport.ResourceUsage)
	data := []byte(`{"Name":"echo-b","CPUPerc":"50%","MemUsage":"2MiB / 1GiB"}
{"Name":"db","CPUPerc":"100%","MemUsage":"4MiB / 1GiB"}
{"Name":"echo-a","CPUPerc":"25%","MemUsage":"1MiB / 1GiB"}`)

	if err := mergeDockerStats(samples, data, containers); err != nil {
		t.Fatal(err)
	}

	if samples["echo"].MeanCPUPercent != 75 || samples["echo"].PeakMemoryBytes != 3*1048576 ||
		samples["echo-1"].MeanCPUPercent != 25 || samples["echo-2"].MeanCPUPercent != 50 {
		t.Fatalf("incorrect replica aggregation: %+v", samples)
	}
}
