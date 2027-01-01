package bench

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

// runMultiWorkerSimulation executes totalTasks across workers goroutines
// and returns the exact number of completed tasks.
func runMultiWorkerSimulation(workers, totalTasks int) int64 {
	if workers < 1 {
		workers = 1
	}
	ch := make(chan int, totalTasks)
	for i := 0; i < totalTasks; i++ {
		ch <- i
	}
	close(ch)

	var done atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range ch {
				done.Add(1)
			}
		}()
	}
	wg.Wait()
	return done.Load()
}

func TestMultiWorkerSimulationCompletesAllTasks(t *testing.T) {
	for _, workers := range []int{1, 3, 5} {
		const total = 50
		if got := runMultiWorkerSimulation(workers, total); got != total {
			t.Fatalf("workers=%d: completed %d tasks, want %d", workers, got, total)
		}
	}
}

func BenchmarkMultiWorkerSWE(b *testing.B) {
	for _, workers := range []int{1, 3, 5} {
		w := workers
		b.Run(fmt.Sprintf("workers=%d", w), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				runMultiWorkerSimulation(w, 60)
			}
		})
	}
}
