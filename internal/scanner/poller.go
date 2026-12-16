package scanner

import (
	"sync"

	"github.com/256foundation/asic-rs/go/asic_go"
)

func (e *Engine) PollMiner(siteID, ip, user, pass string) (MinerOutput, error) {
	f := e.newMinerFactory(18)
	defer e.closeMinerFactory(f)

	return e.pollWithFactory(f, siteID, ip, user, pass)
}

func (e *Engine) PollBatch(siteID string, ips []string, user, pass string, concurrency int) []MinerOutput {
	if len(ips) == 0 {
		return make([]MinerOutput, 0)
	}
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 2
	}

	f := e.newMinerFactory(18)
	defer e.closeMinerFactory(f)

	results := make([]MinerOutput, len(ips))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, ip := range ips {
		wg.Add(1)
		go func(idx int, targetIP string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, _ := e.pollWithFactory(f, siteID, targetIP, user, pass)
			results[idx] = res
		}(i, ip)
	}
	wg.Wait()
	return results
}

func (e *Engine) newMinerFactory(timeoutSecs uint64) *asic_go.MinerFactory {
	e.ffiMu.Lock()
	defer e.ffiMu.Unlock()
	return asic_go.NewMinerFactory().WithIdentificationTimeoutSecs(timeoutSecs)
}

func (e *Engine) closeMinerFactory(f *asic_go.MinerFactory) {
	if f == nil {
		return
	}
	e.ffiMu.Lock()
	defer e.ffiMu.Unlock()
	f.Close()
}
