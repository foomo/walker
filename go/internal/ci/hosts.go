package ci

import (
	"context"
	"sort"
	"sync"

	"github.com/foomo/walker/go/internal/sitecheck"
)

// maxHostProbes is how many hosts are probed at once
const maxHostProbes = 4

// CheckHosts probes the hosts of the checks: the ones the rule file lists, in
// its order, then the ones the pages touched that are in its ownhosts, sorted.
// Hosts found on pages that are not ownhosts are listed as skipped, never
// probed. It is nil if the rules have no host rules.
func CheckHosts(ctx context.Context, rules *sitecheck.Rules, results []PageResult, prober sitecheck.HostProber) []HostResult {
	if rules == nil || !rules.HasHostRules() {
		return nil
	}
	seen := map[string]bool{}
	var probe []string
	for _, h := range rules.Hosts {
		if !seen[h] {
			seen[h] = true
			probe = append(probe, h)
		}
	}
	var own, foreign []string
	for _, r := range results {
		for _, h := range r.Hosts {
			if seen[h] {
				continue
			}
			seen[h] = true
			if rules.OwnsHost(h) {
				own = append(own, h)
			} else {
				foreign = append(foreign, h)
			}
		}
	}
	sort.Strings(own)
	sort.Strings(foreign)
	probe = append(probe, own...)

	probed := make([]HostResult, len(probe))
	sem := make(chan struct{}, maxHostProbes)
	var wg sync.WaitGroup
	for i, host := range probe {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			outcome := prober.Check(ctx, rules, host)
			probed[i] = HostResult{Host: host, Checks: outcome.Findings, Ran: outcome.Ran}
		}()
	}
	wg.Wait()
	for _, host := range foreign {
		probed = append(probed, HostResult{Host: host, Skipped: true, Reason: "not in ownhosts"})
	}
	return probed
}
