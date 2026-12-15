package signal

import (
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

// cronFieldCount defines the number of fields in a standard cron expression.
const cronFieldCount = 5

// cronParser accepts five-field cron schedules without seconds or descriptors.
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// validCronExpression requires five standard cron fields without assignment syntax.
func validCronExpression(expression string) bool {
	return len(strings.Fields(expression)) == cronFieldCount && !strings.Contains(expression, "=")
}

// NextCron returns the next wall-clock occurrence in the signal's timezone.
func (s Schedule) NextCron(after time.Time) (time.Time, error) {
	plan, err := s.cronPlan()
	if err != nil {
		return time.Time{}, err
	}
	next := plan.schedule.Next(after.In(plan.location))
	if next.IsZero() {
		return time.Time{}, InvalidField("cron", "This schedule has no upcoming occurrence.")
	}

	return next, nil
}

// cronKey includes only the inputs to parsing, never mutable signal state.
type cronKey struct {
	// expression is the five-field schedule.
	expression string
	// zone is the IANA location name.
	zone string
}

// compiledCron holds immutable scheduling rules shared across signals.
type compiledCron struct {
	// schedule calculates successive occurrences.
	schedule cron.Schedule
	// location supplies the wall-clock timezone.
	location *time.Location
}

// cronPlans bounds memory even when many distinct schedules are submitted.
var cronPlans = struct {
	// RWMutex protects the parsed plans.
	sync.RWMutex
	// entries contains only successfully compiled rules.
	entries map[cronKey]compiledCron
}{entries: make(map[cronKey]compiledCron)}

// cronPlan reuses parsed rules while computing each deadline from its own timestamp.
func (s Schedule) cronPlan() (compiledCron, error) {
	if len(s.Cron) > 256 || len(s.Timezone) > 128 {
		return s.compileCron()
	}
	key := cronKey{expression: s.Cron, zone: s.Timezone}
	cronPlans.RLock()
	plan, ok := cronPlans.entries[key]
	cronPlans.RUnlock()
	if ok {
		return plan, nil
	}
	plan, err := s.compileCron()
	if err != nil {
		return compiledCron{}, err
	}
	cronPlans.Lock()
	defer cronPlans.Unlock()
	if len(cronPlans.entries) >= 1024 {
		clear(cronPlans.entries)
	}
	cronPlans.entries[key] = plan
	return plan, nil
}

// compileCron validates the timezone and parses one schedule.
func (s Schedule) compileCron() (compiledCron, error) {
	if s.Timezone == "" || s.Timezone == "Local" {
		return compiledCron{}, InvalidField("timezone", "Enter an IANA timezone such as Europe/Zurich or UTC.")
	}

	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return compiledCron{}, InvalidField("timezone", "Unknown timezone.")
	}

	if !validCronExpression(s.Cron) {
		return compiledCron{}, InvalidField("cron", "Enter five cron fields: minute, hour, day, month and weekday.")
	}

	schedule, err := cronParser.Parse(s.Cron)
	if err != nil {
		return compiledCron{}, InvalidField("cron", "Invalid cron expression.")
	}

	return compiledCron{schedule: schedule, location: loc}, nil
}

// Validate checks schedule invariants independently of the HTTP and persistence layers.
func (s Schedule) Validate() error {
	if s.GracePeriod < 0 {
		return InvalidField("grace-period", "Grace period must be zero or greater.")
	}
	if s.Cron != "" {
		if s.ExpectedEvery != 0 {
			return InvalidField("every", "Choose an interval or a cron expression, not both.")
		}
		_, err := s.NextCron(time.Now())
		return err
	}
	if s.ExpectedEvery <= 0 {
		return InvalidField("every", "Expected interval must be greater than zero.")
	}
	return nil
}
