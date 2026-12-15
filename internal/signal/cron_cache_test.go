package signal

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCronCache(t *testing.T) {
	t.Parallel()

	t.Run("stores compiled plans by expression and timezone", func(t *testing.T) {
		t.Parallel()

		cache := cronCache{
			entries: make(map[cronKey]compiledCron),
		}
		key := cronKey{
			expression: "0 8 * * *",
			zone:       "Europe/Zurich",
		}
		plan, err := (Schedule{Cron: key.expression, Timezone: key.zone}).compileCron()
		require.NoError(t, err)

		_, ok := cache.get(key)
		assert.False(t, ok)

		cache.set(key, plan)
		cached, ok := cache.get(key)
		require.True(t, ok)
		assert.Equal(t, plan, cached)

		_, ok = cache.get(cronKey{expression: key.expression, zone: "UTC"})
		assert.False(t, ok)
	})

	t.Run("clears entries when capacity is reached", func(t *testing.T) {
		t.Parallel()

		cache := cronCache{
			entries: make(map[cronKey]compiledCron),
		}
		for i := range maxCachedCronPlans {
			cache.set(cronKey{expression: strconv.Itoa(i), zone: "UTC"}, compiledCron{})
		}
		require.Len(t, cache.entries, maxCachedCronPlans)

		key := cronKey{expression: "0 8 * * *", zone: "UTC"}
		cache.set(key, compiledCron{})
		assert.Len(t, cache.entries, 1)

		_, ok := cache.get(key)
		assert.True(t, ok)
	})

	t.Run("supports concurrent reads and writes", func(t *testing.T) {
		t.Parallel()

		cache := cronCache{
			entries: make(map[cronKey]compiledCron),
		}
		var workers sync.WaitGroup
		for i := range 32 {
			workers.Go(func() {
				key := cronKey{expression: strconv.Itoa(i), zone: "UTC"}
				cache.set(key, compiledCron{})
				_, ok := cache.get(key)
				assert.True(t, ok)
			})
		}
		workers.Wait()

		assert.Len(t, cache.entries, 32)
	})
}

func TestCacheableCron(t *testing.T) {
	t.Parallel()

	t.Run("accepts inputs at the cache limits", func(t *testing.T) {
		t.Parallel()

		schedule := Schedule{
			Cron:     strings.Repeat("x", maxCachedCronLength),
			Timezone: strings.Repeat("x", maxCachedTimezoneLength),
		}
		assert.True(t, schedule.cacheableCron())
	})

	t.Run("bypasses cache for long expressions", func(t *testing.T) {
		t.Parallel()

		schedule := Schedule{
			Cron:     "0 8 * * *" + strings.Repeat(" ", maxCachedCronLength),
			Timezone: "UTC",
		}
		assert.False(t, schedule.cacheableCron())

		after := time.Date(2026, 3, 23, 7, 12, 0, 0, time.UTC)
		next, err := schedule.NextCron(after)
		require.NoError(t, err)
		assert.Equal(t, time.Date(2026, 3, 23, 8, 0, 0, 0, time.UTC), next.UTC())
	})

	t.Run("bypasses cache for long timezone names", func(t *testing.T) {
		t.Parallel()

		schedule := Schedule{
			Cron:     "0 8 * * *",
			Timezone: strings.Repeat("x", maxCachedTimezoneLength+1),
		}
		assert.False(t, schedule.cacheableCron())
	})
}
