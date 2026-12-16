package system

import (
	"context"
	"net"
	"slices"
	"sync"
)

// discover resolves each configured hostname to individual IP addresses.
func (s *Service) discover(ctx context.Context) ([]string, string) {
	seen := make(map[string]bool)
	var addresses []string
	var warning string

	for _, target := range s.targets {
		host, port, _ := net.SplitHostPort(target)
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			warning = "some management targets could not be resolved"
			continue
		}

		for _, ip := range ips {
			address := net.JoinHostPort(ip.String(), port)
			if seen[address] {
				continue
			}
			if len(addresses) == maxTargets {
				return addresses, "discovery target limit reached"
			}
			seen[address] = true
			addresses = append(addresses, address)
		}
	}

	slices.Sort(addresses)

	return addresses, warning
}

// instances scrapes resolved addresses using a fixed-size worker pool.
func (s *Service) instances(ctx context.Context) ([]Instance, string) {
	if len(s.targets) == 0 {
		return []Instance{s.scrapeLocal(ctx)}, ""
	}

	addresses, warning := s.discover(ctx)
	results := make([]Instance, len(addresses))
	jobs := make(chan int, len(addresses))

	for i := range addresses {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for range min(concurrency, len(addresses)) {
		wg.Go(func() {
			for i := range jobs {
				results[i] = s.scrape(ctx, addresses[i])
			}
		})
	}
	wg.Wait()

	return results, warning
}
