package signal

import "sync"

const (
	// maxCachedCronLength bounds retained cron expression bytes without restricting valid schedules.
	maxCachedCronLength = 256

	// maxCachedTimezoneLength bounds retained timezone name bytes without restricting valid timezones.
	maxCachedTimezoneLength = 128

	// maxCachedCronPlans limits the number of distinct cached plans.
	maxCachedCronPlans = 1024
)

// cronPlans shares compiled scheduling rules across signals.
var cronPlans = cronCache{
	entries: make(map[cronKey]compiledCron),
}

// cronKey identifies the inputs to cron compilation, independent of signal state.
type cronKey struct {
	// expression is the five-field schedule.
	expression string
	// zone is the IANA location name.
	zone string
}

// cronCache stores successfully compiled cron plans with bounded capacity.
type cronCache struct {
	// mu protects the cached entries.
	mu sync.RWMutex
	// entries contains compiled plans indexed by expression and timezone.
	entries map[cronKey]compiledCron
}

// get returns a cached plan if it exists.
func (c *cronCache) get(key cronKey) (compiledCron, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	plan, ok := c.entries[key]
	return plan, ok
}

// set stores a compiled plan, clearing the cache when capacity is reached.
func (c *cronCache) set(key cronKey, plan compiledCron) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.entries) >= maxCachedCronPlans {
		clear(c.entries)
	}

	c.entries[key] = plan
}

// cronPlan reuses parsed rules while computing each deadline from its own timestamp.
func (s Schedule) cronPlan() (compiledCron, error) {
	if !s.cacheableCron() {
		return s.compileCron()
	}

	key := cronKey{
		expression: s.Cron,
		zone:       s.Timezone,
	}

	if plan, ok := cronPlans.get(key); ok {
		return plan, nil
	}

	plan, err := s.compileCron()
	if err != nil {
		return compiledCron{}, err
	}

	cronPlans.set(key, plan)

	return plan, nil
}

// cacheableCron reports whether the schedule fits the cache's input size limits.
func (s Schedule) cacheableCron() bool {
	return len(s.Cron) <= maxCachedCronLength &&
		len(s.Timezone) <= maxCachedTimezoneLength
}
