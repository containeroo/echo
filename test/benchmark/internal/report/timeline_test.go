package report

import (
	"testing"
	"time"
)

func TestTimelineMatchesSuccessful(t *testing.T) {
	t.Parallel()
	started := time.Now().UTC()
	report := Report{Successful: 10}
	if !report.timelineMatchesSuccessful() {
		t.Fatal("legacy report without timeline must remain valid")
	}
	report.MeasurementStartedAt = &started
	report.SuccessfulPerSecond = []int64{4, 0, 6}
	if !report.timelineMatchesSuccessful() {
		t.Fatal("valid timeline rejected")
	}
	report.SuccessfulPerSecond = []int64{4, 5}
	if report.timelineMatchesSuccessful() {
		t.Fatal("incomplete timeline accepted")
	}
	report.SuccessfulPerSecond = []int64{11, -1}
	if report.timelineMatchesSuccessful() {
		t.Fatal("invalid counts accepted")
	}
}
