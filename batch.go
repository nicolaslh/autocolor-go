package autocolor

import (
	"context"
	"sync"
)

// FileJob describes one independent file conversion in a batch.
type FileJob struct {
	InputPath  string
	OutputPath string
	Options    EncodeOptions
}

// FileResult corresponds to the FileJob at the same index passed to ProcessBatch.
type FileResult struct {
	Job    FileJob
	Report Report
	Err    error
}

// ProcessBatch processes jobs concurrently and returns results in input order.
// A non-positive worker count uses one worker to keep peak memory predictable.
// One job failing does not cancel other jobs; canceling ctx prevents remaining
// jobs from starting.
func (p *Processor) ProcessBatch(ctx context.Context, jobs []FileJob, workers int) []FileResult {
	results := make([]FileResult, len(jobs))
	if len(jobs) == 0 {
		return results
	}
	if workers <= 0 {
		workers = 1
	}
	workers = min(workers, len(jobs))
	queue := make(chan int, len(jobs))
	for i, job := range jobs {
		results[i].Job = job
		queue <- i
	}
	close(queue)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for i := range queue {
				if err := checkContext(ctx); err != nil {
					results[i].Err = err
					continue
				}
				results[i].Report, results[i].Err = p.ProcessFile(
					ctx, results[i].Job.InputPath, results[i].Job.OutputPath, results[i].Job.Options,
				)
			}
		}()
	}
	wg.Wait()
	return results
}
