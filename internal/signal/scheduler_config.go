package signal

const (
	// DefaultSchedulerBatchSize is the maximum number of candidates per scheduler transaction by default.
	DefaultSchedulerBatchSize = 100
	// MaxSchedulerBatchSize limits how many signals a scheduler transaction can lock.
	MaxSchedulerBatchSize = 1024
)
