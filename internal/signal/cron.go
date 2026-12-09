package signal

import (
	"strings"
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
	if s.Timezone == "" || s.Timezone == "Local" {
		return time.Time{}, InvalidField("timezone", "Enter an IANA timezone such as Europe/Zurich or UTC.")
	}

	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.Time{}, InvalidField("timezone", "Unknown timezone.")
	}

	if !validCronExpression(s.Cron) {
		return time.Time{}, InvalidField("cron", "Enter five cron fields: minute, hour, day, month and weekday.")
	}

	schedule, err := cronParser.Parse(s.Cron)
	if err != nil {
		return time.Time{}, InvalidField("cron", "Invalid cron expression.")
	}

	next := schedule.Next(after.In(loc))
	if next.IsZero() {
		return time.Time{}, InvalidField("cron", "This schedule has no upcoming occurrence.")
	}

	return next, nil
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
