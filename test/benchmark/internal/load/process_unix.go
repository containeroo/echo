//go:build linux || darwin

package load

import (
	"runtime"
	"syscall"
)

// readProcessUsage reads the current process's kernel CPU, RSS and descriptor observations.
func readProcessUsage() processUsage {
	var usage processUsage
	var stats syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &stats) == nil {
		cpu := float64(stats.Utime.Nano()+stats.Stime.Nano()) / 1e9
		rss := int64(stats.Maxrss)
		// Darwin reports bytes; Linux reports KiB.
		if runtime.GOOS == "linux" {
			rss *= 1024
		}
		usage.cpu, usage.rss = &cpu, &rss
	}
	var limit syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit) == nil {
		soft := uint64(limit.Cur)
		usage.fileLimit = &soft
	}
	return usage
}
