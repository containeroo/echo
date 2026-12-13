package ingestion

import "testing"

func TestFallbackCounts(t *testing.T) {
	t.Parallel()
	counts := FallbackCounts{FallbackDuplicateTarget: 2, FallbackTargetUnavailable: 3}
	if got := counts.Total(); got != 5 {
		t.Fatalf("got %d fallbacks, want 5", got)
	}
	labels := make(map[string]bool)
	for reason := range FallbackReasonCount {
		label := reason.String()
		if label == "" || labels[label] {
			t.Fatalf("invalid or duplicate reason: %q", label)
		}
		labels[label] = true
	}
}
