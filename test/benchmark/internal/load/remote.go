package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// remoteSession controls a persistent native load process through Docker's attached streams.
type remoteSession struct {
	// command owns the attached Docker process.
	command *exec.Cmd
	// input closes the worker's command stream on shutdown.
	input io.WriteCloser
	// encoder sends phase requests.
	encoder *json.Encoder
	// decoder reads drained phase results.
	decoder *json.Decoder
	// replicas is the expected listener count.
	replicas int
	// closeOnce ensures the attached process is reaped only once.
	closeOnce sync.Once
	// closeErr records the result of shutdown.
	closeErr error
}

// OpenDockerSession starts the worker on the fixture network without publishing ports or mounting the Docker socket.
func OpenDockerSession(ctx context.Context, network, image, container string, urls [][]string, concurrency int) (Session, error) {
	args := []string{
		"run",
		"--rm",
		"--interactive",
		"--name", container,
		"--network", network,
		"--ulimit", "nofile=65536:65536",
		image,
	}

	command := exec.CommandContext(ctx, "docker", args...)
	command.Stderr = os.Stderr

	session, err := startRemote(command, urls, concurrency)
	if err != nil {
		return nil, fmt.Errorf("docker load client: %w", err)
	}

	return session, nil
}

// startRemote initializes the protocol and waits for the worker to accept the targets.
func startRemote(command *exec.Cmd, urls [][]string, concurrency int) (*remoteSession, error) {
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}

	output, err := command.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, err
	}

	if err := command.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		return nil, err
	}

	session := &remoteSession{
		command:  command,
		input:    input,
		encoder:  json.NewEncoder(input),
		decoder:  json.NewDecoder(output),
		replicas: len(urls),
	}

	if err := session.initialize(urls, concurrency); err != nil {
		_ = command.Process.Kill()
		_ = session.Close()
		return nil, err
	}

	return session, nil
}

// initialize transfers targets before the first timed phase.
func (s *remoteSession) initialize(urls [][]string, concurrency int) error {
	if err := s.encoder.Encode(sessionRequest{URLs: urls, Concurrency: concurrency}); err != nil {
		return err
	}

	var ready bool

	if err := s.decoder.Decode(&ready); err != nil {
		return err
	}

	if !ready {
		return errors.New("load worker did not initialize")
	}
	return nil
}

// Measure requests one phase; the remote clock defines the measured duration, excluding Docker startup and JSON transfer.
func (s *remoteSession) Measure(ctx context.Context, duration time.Duration, seed uint64, timeline bool) (Result, error) {
	return s.runPhase(ctx, phaseRequest{Duration: duration, Seed: seed, Timeline: timeline})
}

// Burst schedules one ping per target in the load container.
func (s *remoteSession) Burst(ctx context.Context, window time.Duration) (Result, error) {
	return s.runPhase(ctx, phaseRequest{Duration: window, Burst: true})
}

// runPhase exchanges one request and its drained result.
func (s *remoteSession) runPhase(ctx context.Context, phase phaseRequest) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// Cancellation terminates the session because a partially exchanged phase cannot be reused.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		_ = s.command.Process.Kill()
	})
	defer func() {
		if !stop() {
			<-stopped
		}
	}()

	if err := s.encoder.Encode(phase); err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, err
	}

	var response phaseResponse

	if err := s.decoder.Decode(&response); err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, fmt.Errorf("read load phase: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	if len(response.Replicas) != s.replicas || response.Elapsed <= 0 {
		return Result{}, errors.New("invalid load phase result")
	}
	response.failures = response.Failures
	response.histogram = response.Histogram
	return response.Result, nil
}

// Close ends the attached stream and waits for the worker to exit.
func (s *remoteSession) Close() error {
	s.closeOnce.Do(func() {
		s.closeErr = errors.Join(s.input.Close(), s.command.Wait())
	})
	return s.closeErr
}
