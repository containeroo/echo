package benchmark

import (
	"testing"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
)

func TestLoadListeners(t *testing.T) {
	t.Parallel()
	config := benchconfig.Config{Replicas: []benchconfig.Replica{
		{URL: "http://127.0.0.1:12345", Container: "fixture-app-1"},
		{URL: "http://127.0.0.1:12346", Container: "fixture-app-2"},
	}}
	t.Run("host", func(t *testing.T) {
		t.Parallel()
		urls := loadListeners(config)
		if urls[0] != config.Replicas[0].URL || urls[1] != config.Replicas[1].URL {
			t.Fatal(urls)
		}
	})
	t.Run("docker", func(t *testing.T) {
		t.Parallel()
		remote := config
		remote.Workload.ClientNetwork = "fixture"
		urls := loadListeners(remote)
		if urls[0] != "http://fixture-app-1:8080" || urls[1] != "http://fixture-app-2:8080" {
			t.Fatal(urls)
		}
	})
}
