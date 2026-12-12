package cmd

import (
	"fmt"
	"sync/atomic"
	"time"
)

// Job ids
//
// Every id used to be "prefix_<nanoseconds>", which is unique on macOS and
// Linux and not on Windows: the clock there is updated about every half a
// millisecond, so every call taken in one loop came out with the same number.
// Two installs of one batch then shared an id, the tracker kept only the last
// job, and the first package's row stayed at "queued" for good while the other
// one installed. A counter after the timestamp removes the whole class.

// uniqueIDSuffix counts every id handed out by this process.
var uniqueIDSuffix atomic.Uint64

// uniqueID builds an id with the given prefix that stays unique even when the
// system clock is coarse.
func uniqueID(prefix string) string {
	return fmt.Sprintf("%s%d_%d", prefix, time.Now().UnixNano(), uniqueIDSuffix.Add(1))
}
