//go:build !linux && !darwin

package load

// readProcessUsage leaves unsupported OS statistics absent.
func readProcessUsage() processUsage { return processUsage{} }
