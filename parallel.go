package autocolor

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

const parallelPixelThreshold = 256 * 1024

func processRows(ctx context.Context, width, height int, process func(y int)) error {
	workers := min(runtime.GOMAXPROCS(0), height)
	if workers <= 1 || uint64(width)*uint64(height) < parallelPixelThreshold {
		for y := 0; y < height; y++ {
			if err := checkContext(ctx); err != nil {
				return err
			}
			process(y)
		}
		return nil
	}

	var wg sync.WaitGroup
	var canceled atomic.Bool
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		start := worker * height / workers
		end := (worker + 1) * height / workers
		go func() {
			defer wg.Done()
			for y := start; y < end; y++ {
				if canceled.Load() || ctx.Err() != nil {
					canceled.Store(true)
					return
				}
				process(y)
			}
		}()
	}
	wg.Wait()
	if canceled.Load() {
		return checkContext(ctx)
	}
	return nil
}
