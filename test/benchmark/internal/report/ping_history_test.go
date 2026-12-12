package report

import "testing"

func TestPingHistoryMatchesCommitted(t *testing.T) {
	t.Parallel()
	t.Run("concurrent pruning", func(t *testing.T) {
		t.Parallel()
		r := Report{Committed: 20, PingHistory: &PingHistoryChange{
			Before: PingHistoryCounts{Retained: 100, Pruned: 10},
			After:  PingHistoryCounts{Retained: 95, Pruned: 35},
		}}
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
