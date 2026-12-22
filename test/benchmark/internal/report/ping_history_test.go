package report

import "testing"

func TestPingHistoryMatchesCommitted(t *testing.T) {
	t.Parallel()
	t.Run("concurrent pruning", func(t *testing.T) {
		t.Parallel()
		r := Report{
			Committed: 20,
			PingHistory: &PingHistoryChange{
				Before: PingHistoryCounts{Retained: 100, Pruned: 10},
				After:  PingHistoryCounts{Retained: 95, Pruned: 35},
			},
		}
		if !r.pingHistoryMatchesCommitted() {
			t.Fatal("committed history not accounted for")
		}
		r.PingHistory.After.Pruned--
		if r.pingHistoryMatchesCommitted() {
			t.Fatal("missing committed ping accepted")
		}
	})
	t.Run("old report", func(t *testing.T) {
		t.Parallel()
		if !(Report{}).pingHistoryMatchesCommitted() {
			t.Fatal("legacy report rejected")
		}
	})
}

func TestExpiredHistoryMatchesPruned(t *testing.T) {
	t.Parallel()
	before, after := int64(1000), int64(200)
	r := Report{
		Workload:  Workload{Signals: 10, ExpiredHistoryPerSignal: 100},
		Committed: 50,
		PingHistory: &PingHistoryChange{
			Before: PingHistoryCounts{Retained: 1100, Expired: &before},
			After: PingHistoryCounts{
				Retained: 350,
				Pruned:   800,
				Expired:  &after,
			},
		},
	}
	if !r.ExpiredHistoryMatchesPruned() || !r.pingHistoryMatchesCommitted() {
		t.Fatal("valid partial age-retention drain rejected")
	}
	// Overall accounting can match even if the worker removes a recent ping instead of an expired one.
	after++
	if r.ExpiredHistoryMatchesPruned() {
		t.Fatal("wrong expired population accepted")
	}
	after--
	r.PingHistory.After.Expired = nil
	if r.ExpiredHistoryMatchesPruned() {
		t.Fatal("missing expired count accepted")
	}
	r.PingHistory.After.Expired = &after
	r.Workload.PingHistoryLimit = 100
	if r.ExpiredHistoryMatchesPruned() {
		t.Fatal("mixed retention experiment accepted")
	}
}

func TestRingHistoryMatchesCommitted(t *testing.T) {
	t.Parallel()
	r := Report{
		Workload:  Workload{HistoryModel: "ring-32", Signals: 1, PingHistoryLimit: 500},
		Committed: 123,
		PingHistory: &PingHistoryChange{
			Before: PingHistoryCounts{Retained: 499, Excess: new(int64)},
			After:  PingHistoryCounts{Retained: 500, Overwritten: 122, Excess: new(int64)},
		},
	}
	if !r.pingHistoryMatchesCommitted() {
		t.Fatal("valid wraparound rejected")
	}
	r.PingHistory.After.Retained++
	r.PingHistory.After.Overwritten--
	if r.pingHistoryMatchesCommitted() {
		t.Fatal("overfull ring accepted")
	}
}
