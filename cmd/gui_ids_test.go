package cmd

import (
	"strings"
	"sync"
	"testing"
)

// Windows updates its clock about every half a millisecond: a batch of installs
// used to hand out the same "install_<nanoseconds>" id to several packages, the
// tracker kept the last one and the other rows waited at "queued" forever. The
// ids must stay unique even when the clock does not move at all between calls.
func TestUniqueIDsStayUniqueWithinOneClockTick(t *testing.T) {
	const count = 5000

	seen := make(map[string]bool, count)

	for i := 0; i < count; i++ {
		id := uniqueID("install_")
		if !strings.HasPrefix(id, "install_") {
			t.Fatalf("id %q lost its prefix", id)
		}

		if seen[id] {
			t.Fatalf("id %q was handed out twice", id)
		}

		seen[id] = true
	}
}

// The counter must also hold when several jobs are created at once.
func TestUniqueIDsStayUniqueAcrossGoroutines(t *testing.T) {
	const workers, each = 16, 200

	var (
		mu   sync.Mutex
		seen = make(map[string]bool, workers*each)
		wg   sync.WaitGroup
	)

	for worker := 0; worker < workers; worker++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for i := 0; i < each; i++ {
				id := uniqueID("job_")

				mu.Lock()
				duplicate := seen[id]
				seen[id] = true
				mu.Unlock()

				if duplicate {
					t.Errorf("id %q was handed out twice", id)
				}
			}
		}()
	}

	wg.Wait()
}
