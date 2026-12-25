package postgres

import (
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// pingCandidate groups authenticated requests for one locked signal snapshot.
type pingCandidate struct {
	// index identifies the first authenticated request and its result slot.
	index int
	// state contains the locked signal configuration and lifecycle state.
	state *pingState
	// additional holds other authenticated requests for the same signal.
	additional []int
}

// deferPing records one tentative synchronous routing decision for an original request.
func (b *pingBatch) deferPing(index int, reason ingestion.FallbackReason) {
	if b.fallback == nil {
		b.fallback = make([]bool, len(b.requests))
	}

	b.fallback[index] = true
	b.fallbackReasons[reason]++
}

// deferCandidate routes every authenticated request in a group through the individual path.
func (b *pingBatch) deferCandidate(candidate pingCandidate, reason ingestion.FallbackReason) {
	b.deferPing(candidate.index, reason)

	for _, index := range candidate.additional {
		b.deferPing(index, reason)
	}
}

// candidates authenticates each request and groups eligible addresses by locked signal.
func (b *pingBatch) candidates(states map[string]*pingState) []pingCandidate {
	return b.resolveCandidates(func(address string) (*pingState, bool) {
		state, exists := states[address]
		return state, exists
	})
}

// resolveCandidates authenticates requests and detects ambiguous addresses in one pass.
func (b *pingBatch) resolveCandidates(lookup func(string) (*pingState, bool)) []pingCandidate {
	candidates := make([]pingCandidate, 0, len(b.requests))
	for i, ping := range b.requests {
		state, exists := lookup(ping.Address)
		if exists && state == nil {
			clear(b.result.Errors)
			b.fallback = nil
			clear(b.fallbackReasons[:])
			for j := range b.requests {
				b.deferPing(j, ingestion.FallbackAmbiguousAddress)
			}
			return nil
		}
		if state == nil {
			// A missing snapshot may be a locked signal; the ordinary path resolves it safely.
			b.deferPing(i, ingestion.FallbackTargetUnavailable)
			continue
		}
		if !security.Matches(state.digest, ping.Token) {
			b.result.Errors[i] = signal.ErrUnauthorized
			continue
		}

		// UUID and alias lookups share the same snapshot. Store its one-based group index
		// so the common single-report case needs no separate map or index slice.
		if state.candidate != 0 {
			candidate := &candidates[state.candidate-1]
			candidate.additional = append(candidate.additional, i)
			continue
		}

		candidates = append(candidates, pingCandidate{index: i, state: state})
		state.candidate = len(candidates)
	}

	return candidates
}

// prepareWrites groups ordinary successes and routes complex reports to individual transactions.
func (b *pingBatch) prepareWrites(candidates []pingCandidate) (pingWrites, error) {
	writes := newPingWrites(len(candidates))
	if err := b.prepareWritesInto(candidates, &writes); err != nil {
		return pingWrites{}, err
	}
	return writes, nil
}

// prepareWritesInto fills caller-owned write columns.
func (b *pingBatch) prepareWritesInto(candidates []pingCandidate, writes *pingWrites) error {
	for _, candidate := range candidates {
		state := candidate.state
		if !state.standalone {
			b.deferCandidate(candidate, ingestion.FallbackExecution)
			continue
		}

		// Each signal shares one timestamp across its schedule update and history rows.
		now := time.Now().Truncate(time.Microsecond)
		if !state.eligibleForSuccess(now) {
			b.deferCandidate(candidate, ingestion.FallbackLifecycle)
			continue
		}

		count := 1 + len(candidate.additional)
		if err := writes.add(state.id, state.schedule, now, count); err != nil {
			return err
		}
	}

	return nil
}

// eligibleForSuccess checks whether a standalone ping can skip lifecycle transitions.
func (state *pingState) eligibleForSuccess(now time.Time) bool {
	return ordinarySuccessEligible(state.alerting, state.pauseMode, state.schedule, state.due, now)
}
