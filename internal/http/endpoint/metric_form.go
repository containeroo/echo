package endpoint

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// alignedMetricFields checks the parallel form columns before any row is indexed.
func alignedMetricFields(first, second, third []string) bool {
	return len(first) == len(second) && len(first) == len(third)
}

// metricsFromForm groups the ordered condition rows under their owning metric.
func metricsFromForm(form url.Values) ([]signal.Metric, error) {
	names, units, counts := form["metric_name"], form["metric_unit"], form["metric_count"]

	if len(names) > protocol.MaxMetrics || !alignedMetricFields(names, units, counts) {
		return nil, signal.InvalidField("metrics", "Check the metric names and units.")
	}

	operators := form["metric_operator"]
	if !alignedMetricFields(operators, form["metric_value"], form["metric_streak"]) {
		return nil, signal.InvalidField("metrics", "Complete the metric condition.")
	}

	var metrics []signal.Metric
	offset := 0

	for i, name := range names {
		count, err := metricConditionCount(counts[i], len(operators)-offset)
		if err != nil {
			return nil, err
		}

		m := signal.Metric{Name: strings.TrimSpace(name), Unit: strings.TrimSpace(units[i])}

		for range count {
			c, err := metricConditionFromForm(form, offset)
			if err != nil {
				return nil, err
			}

			m.Conditions = append(m.Conditions, c)
			offset++
		}

		metrics = append(metrics, m)
	}

	if len(operators) != offset {
		return nil, signal.InvalidField("metrics", "Check the metric conditions.")
	}

	return metrics, nil
}

// metricConditionCount limits each metric to the rows left in the submission.
func metricConditionCount(raw string, remaining int) (int, error) {
	count, err := strconv.Atoi(raw)
	if err != nil {
		return 0, signal.InvalidField("metrics", "Invalid condition count.")
	}

	if count < 0 || count > signal.MaxMetricConditions {
		return 0, signal.InvalidField("metrics", "Use up to five conditions per metric.")
	}

	if count > remaining {
		return 0, signal.InvalidField("metrics", "Missing metric conditions.")
	}

	return count, nil
}

// metricConditionFromForm parses one row from the validated form columns.
func metricConditionFromForm(form url.Values, i int) (signal.MetricCondition, error) {
	var c signal.MetricCondition

	value, err := strconv.ParseFloat(form["metric_value"][i], 64)
	if err != nil {
		return c, signal.InvalidField("metrics", "Enter a numeric threshold.")
	}

	streak, err := strconv.Atoi(form["metric_streak"][i])
	if err != nil || streak < 1 {
		return c, signal.InvalidField("metrics", "Enter a positive number of consecutive violations.")
	}

	return signal.MetricCondition{
		Operator:    form["metric_operator"][i],
		Value:       &value,
		Consecutive: streak,
	}, nil
}
