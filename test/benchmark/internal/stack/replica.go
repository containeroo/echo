package stack

import (
	"context"
	"fmt"
	"github.com/containeroo/echo/test/internal/docker"
	"io"
	"os"
)

// startReplica starts one process, waits for readiness and records matching endpoints.
func (h *Stack) startReplica(ctx context.Context, replica replicaSpec, token, key string) error {
	app := fmt.Sprintf("%s-app-%d", h.Name, replica.number)
	h.apps = append(h.apps, app)

	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, h.replicaArguments(app, replica.role, token, key, replica.profile)...); err != nil {
		return err
	}

	ingestion, err := docker.PublishedAddress(ctx, app, 8082)
	if err != nil {
		return err
	}

	management, err := docker.PublishedAddress(ctx, app, 8081)
	if err != nil {
		return err
	}

	if replica.profile {
		address, err := docker.PublishedAddress(ctx, app, 6060)
		if err != nil {
			return err
		}

		h.ProfileURL = "http://" + address
	}

	if err := waitURL(ctx, "http://"+management+"/readyz", nil); err != nil {
		return fmt.Errorf("wait for Echo readiness: %w", err)
	}

	metrics := "http://" + management + "/metrics"

	h.allMetrics = append(h.allMetrics, metrics)

	if !replica.acceptsLoad() {
		h.ObserverMetrics = append(h.ObserverMetrics, metrics)
		h.ObserverContainers = append(h.ObserverContainers, app)
		return nil
	}

	h.Bases = append(h.Bases, "http://"+ingestion)
	h.Metrics = append(h.Metrics, metrics)
	h.Containers = append(h.Containers, app)

	return nil
}
