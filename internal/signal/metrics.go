package signal

import (
	"fmt"

	"time"

	"github.com/containeroo/echo/pkg/protocol"
)

const (
	// MetricHistoryLimit bounds observations independently for each configured metric.
	MetricHistoryLimit = 1000
	// MaxMetricConditions bounds the alerts a single value can trigger.
	MaxMetricConditions = 5
	// MaxMetricStreak bounds the number of consecutive violations needed for an alert.
	MaxMetricStreak = 1000
)

// Metric defines a reported value and the comparisons it must satisfy.
type Metric struct {
	// Name matches the case-sensitive report key.
	Name string `json:"name" yaml:"name"`
	// Unit labels the raw values without changing their scale.
	Unit string `json:"unit,omitempty" yaml:"unit,omitempty"`
	// Conditions are evaluated independently in declaration order.
	Conditions []MetricCondition `json:"conditions,omitempty" yaml:"conditions,omitempty"`
}

// MetricCondition defines a passing comparison, such as files_failed eq 0.
type MetricCondition struct {
	// Operator compares the sample on the left to the configured value.
	Operator string `json:"operator" yaml:"operator"`
	// Value is required even when the threshold is zero.
	Value *float64 `json:"value" yaml:"value"`
	// Consecutive defaults to one violation.
	Consecutive int `json:"consecutive,omitempty" yaml:"consecutive,omitempty"`
}

// MetricSample is one retained observation in arrival order.
type MetricSample struct {
	// At is the server's report timestamp.
	At time.Time
	// Value is the unconverted measurement.
	Value float64
}

// MetricSeries combines the configured conditions with recent samples.
type MetricSeries struct {
	Metric
	// Samples are ordered oldest first.
	Samples []MetricSample
	// Streaks align with Conditions and saturate at each alert threshold.
	Streaks []int
}

// validateMetrics bounds definitions before any configuration is persisted.
func validateMetrics(metrics []Metric) error {
	if len(metrics) > protocol.MaxMetrics {
		return InvalidField("metrics", "Configure up to 10 metrics per signal.")
	}

	seen := map[string]bool{}
	for _, m := range metrics {
		if !protocol.ValidMetricName(m.Name) || seen[m.Name] {
			return InvalidField("metrics", "Use unique metric names of up to 64 letters, digits or underscores, starting with a letter or underscore.")
		}

		seen[m.Name] = true
		if m.Unit != "" && !protocol.ValidMetricName(m.Unit) {
			return InvalidField("metrics", "Use a short unit name such as bytes, seconds or percent.")
		}

		if len(m.Conditions) > MaxMetricConditions {
			return InvalidField("metrics", "Configure up to five conditions per metric.")
		}

		for _, c := range m.Conditions {
			if !c.valid() {
				return InvalidField("metrics", "Specify a comparison (gt, gte, lt, lte, eq, ne), numeric value and up to 1000 consecutive violations.")
			}
		}
	}

	return nil
}

// valid accepts finite thresholds and only supported comparison operators.
func (c MetricCondition) valid() bool {
	if c.Value == nil || !protocol.ValidMetricValue(*c.Value) {
		return false
	}

	if c.Consecutive < 0 || c.Consecutive > MaxMetricStreak {
		return false
	}

	switch c.Operator {
	case "gt", "gte", "lt", "lte", "eq", "ne":
		return true
	}

	return false
}

// passes evaluates the expected condition against the reported value.
func (c MetricCondition) passes(v float64) bool {
	switch c.Operator {
	case "gt":
		return v > *c.Value
	case "gte":
		return v >= *c.Value
	case "lt":
		return v < *c.Value
	case "lte":
		return v <= *c.Value
	case "eq":
		return v == *c.Value
	case "ne":
		return v != *c.Value
	}

	return false
}

// Required defaults an omitted violation count to one.
func (c MetricCondition) Required() int { return max(1, c.Consecutive) }

// Observe emits only the transition into or out of a confirmed violation.
func (c MetricCondition) Observe(streak int, v float64) (int, EventKind) {
	limit := c.Required()
	if c.passes(v) {
		if streak >= limit {
			return 0, EventMetricRecovered
		}

		return 0, ""
	}

	if streak >= limit {
		return limit, ""
	}

	if streak+1 == limit {
		return limit, EventMetricFailed
	}

	return streak + 1, ""
}

// Reason records the expected and actual values at transition time.
func (c MetricCondition) Reason(name string, v float64) string {
	return fmt.Sprintf("%s = %g, expected %s %g", name, v, c.Operator, *c.Value)
}
