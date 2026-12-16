package scanner

import (
	"sync"

	"github.com/256foundation/asic-rs/go/asic_go"
)

func (e *Engine) PollMiner(siteID, ip, user, pass string) (MinerOutput, error) {
	f := e.newMinerFactory(25, 6)
	defer e.closeMinerFactory(f)

	return e.pollWithFactory(f, siteID, PollTarget{IP: ip}, user, pass)
}

func (e *Engine) PollBatch(siteID string, ips []string, user, pass string, concurrency int) []MinerOutput {
	targets := make([]PollTarget, len(ips))
	for i, ip := range ips {
		targets[i] = PollTarget{IP: ip}
	}
	return e.PollBatchTargets(siteID, targets, user, pass, concurrency)
}

func (e *Engine) PollBatchTargets(siteID string, targets []PollTarget, user, pass string, concurrency int) []MinerOutput {
	if len(targets) == 0 {
		return make([]MinerOutput, 0)
	}
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 2
	}

	f := e.newMinerFactory(25, 6)
	defer e.closeMinerFactory(f)

	results := make([]MinerOutput, len(targets))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, target := range targets {
		wg.Add(1)
		go func(idx int, t PollTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, _ := e.pollWithFactory(f, siteID, t, user, pass)
			results[idx] = res
		}(i, target)
	}
	wg.Wait()
	return results
}

func (e *Engine) newMinerFactory(identTimeoutSecs, connTimeoutSecs uint64) *asic_go.MinerFactory {
	e.ffiMu.Lock()
	defer e.ffiMu.Unlock()
	return asic_go.NewMinerFactory().
		WithIdentificationTimeoutSecs(identTimeoutSecs).
		WithConnectivityTimeoutSecs(connTimeoutSecs).
		WithConnectivityRetries(2).
		WithPortCheck(true)
}

func (e *Engine) closeMinerFactory(f *asic_go.MinerFactory) {
	if f == nil {
		return
	}
	e.ffiMu.Lock()
	defer e.ffiMu.Unlock()
	f.Close()
}
