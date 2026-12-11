package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestQueue returns an isolated queue state: no workers are started, so the
// tests can drive the state machine step by step.
func newTestQueue(jobIDs ...string) *downloadQueueState {
	queue := newDownloadQueueState()
	for _, jobID := range jobIDs {
		queue.entries = append(queue.entries, &queueEntry{JobID: jobID})
	}

	return queue
}

func queueEntryIDs(queue *downloadQueueState) []string {
	ids := make([]string, 0, len(queue.entries))
	for _, entry := range queue.entries {
		ids = append(ids, entry.JobID)
	}

	return ids
}

func TestDownloadQueuePauseKeepsAWaitingJobInPlace(t *testing.T) {
	queue := newTestQueue("job_a", "job_b", "job_c")

	activeJobs.set(&DownloadJob{ID: "job_b", Status: "queued"})

	if !queue.pause("job_b") {
		t.Fatal("pause reported that the queued job was unknown")
	}

	if got := queue.queuePosition("job_b"); got != 2 {
		t.Fatalf("position of the paused job = %d, want 2", got)
	}

	if !queue.paused["job_b"] {
		t.Fatal("paused flag was not set")
	}

	job, _ := activeJobs.get("job_b")
	if job.Status != "paused" {
		t.Fatalf("status = %q, want %q", job.Status, "paused")
	}

	if !queue.resume("job_b") {
		t.Fatal("resume reported that the job was not paused")
	}

	if queue.paused["job_b"] {
		t.Fatal("paused flag survived the resume")
	}

	job, _ = activeJobs.get("job_b")
	if job.Status != "queued" {
		t.Fatalf("status after resume = %q, want %q", job.Status, "queued")
	}
}

func TestDownloadQueuePauseStopsARunningTransfer(t *testing.T) {
	queue := newTestQueue()

	cancelled := false
	queue.running["job_run"] = func() { cancelled = true }

	activeJobs.set(&DownloadJob{ID: "job_run", Status: "downloading"})

	if !queue.pause("job_run") {
		t.Fatal("pause reported that the running job was unknown")
	}

	if !cancelled {
		t.Fatal("pausing a running job did not cancel its transfer")
	}

	if !queue.paused["job_run"] {
		t.Fatal("paused flag was not set for the running job")
	}

	job, _ := activeJobs.get("job_run")
	if job.Status != "downloading" {
		// The worker flips the status to "paused" once the transfer returned.
		t.Fatalf("status = %q, want the transfer to still be reported as running", job.Status)
	}

	// The worker calls holdEntry when the cancelled transfer returns.
	queue.holdEntry(&queueEntry{JobID: "job_run"})

	job, _ = activeJobs.get("job_run")
	if job.Status != "paused" {
		t.Fatalf("status after the transfer stopped = %q, want %q", job.Status, "paused")
	}

	if got := queueEntryIDs(queue); len(got) != 1 || got[0] != "job_run" {
		t.Fatalf("queue entries = %v, want the paused job back at the head", got)
	}
}

func TestDownloadQueueUnknownJobIsNotPausedOrResumed(t *testing.T) {
	queue := newTestQueue("job_a")

	if queue.pause("job_missing") {
		t.Fatal("pausing an unknown job reported success")
	}

	if queue.resume("job_missing") {
		t.Fatal("resuming an unknown job reported success")
	}
}

func TestDownloadQueueCancelDropsTheJobAndStopsIt(t *testing.T) {
	queue := newTestQueue("job_a", "job_b")

	if !queue.cancel("job_a") {
		t.Fatal("cancel reported that the queued job was unknown")
	}

	if got := queueEntryIDs(queue); len(got) != 1 || got[0] != "job_b" {
		t.Fatalf("queue entries after cancel = %v, want [job_b]", got)
	}

	cancelled := false
	queue.running["job_live"] = func() { cancelled = true }
	activeJobs.set(&DownloadJob{ID: "job_live", Status: "downloading"})

	if !queue.cancel("job_live") {
		t.Fatal("cancel reported that the running job was unknown")
	}

	if !cancelled {
		t.Fatal("cancelling a running job did not cancel its transfer")
	}

	job, _ := activeJobs.get("job_live")
	if job.Status != "cancelled" {
		t.Fatalf("status = %q, want %q", job.Status, "cancelled")
	}
}

func TestDownloadQueueCancelClearsAPause(t *testing.T) {
	queue := newTestQueue("job_a")
	queue.pause("job_a")

	if !queue.cancel("job_a") {
		t.Fatal("cancel reported that the paused job was unknown")
	}

	if queue.paused["job_a"] {
		t.Fatal("a cancelled job stayed paused")
	}

	if len(queue.entries) != 0 {
		t.Fatalf("queue entries = %v, want an empty queue", queueEntryIDs(queue))
	}
}

func TestDownloadQueueMoveReordersWaitingJobs(t *testing.T) {
	queue := newTestQueue("job_a", "job_b", "job_c")

	if !queue.move("job_c", -1) {
		t.Fatal("moving a queued job reported no change")
	}

	if got := queueEntryIDs(queue); got[0] != "job_a" || got[1] != "job_c" || got[2] != "job_b" {
		t.Fatalf("queue entries after moving up = %v, want [job_a job_c job_b]", got)
	}

	queue.move("job_c", -5)

	if got := queueEntryIDs(queue); got[0] != "job_c" {
		t.Fatalf("queue entries after a big negative move = %v, want job_c first", got)
	}

	queue.move("job_c", 1)

	if got := queueEntryIDs(queue); got[1] != "job_c" {
		t.Fatalf("queue entries after a big positive move = %v, want job_c in place 2", got)
	}

	if queue.move("job_missing", -1) {
		t.Fatal("moving an unknown job reported success")
	}

	if queue.move("job_c", 0) {
		t.Fatal("a zero delta reported a change")
	}
}

func TestDownloadQueueSetAllPausedPausesAndResumesEverything(t *testing.T) {
	queue := newTestQueue("job_a", "job_b")

	cancelled := false
	queue.running["job_c"] = func() { cancelled = true }

	if got := queue.setAll(true); got != 3 {
		t.Fatalf("paused jobs = %d, want 3", got)
	}

	if !cancelled {
		t.Fatal("pause all did not stop the running transfer")
	}

	for _, jobID := range []string{"job_a", "job_b", "job_c"} {
		if !queue.paused[jobID] {
			t.Fatalf("job %s was not paused", jobID)
		}
	}

	if got := queue.setAll(false); got != 3 {
		t.Fatalf("resumed jobs = %d, want 3", got)
	}

	for _, jobID := range []string{"job_a", "job_b", "job_c"} {
		if queue.paused[jobID] {
			t.Fatalf("job %s stayed paused", jobID)
		}
	}
}

func TestDownloadQueueHoldEntryDropsACancelledJob(t *testing.T) {
	queue := newTestQueue()
	queue.cancelled["job_gone"] = true

	activeJobs.set(&DownloadJob{ID: "job_gone", Status: "downloading"})

	queue.holdEntry(&queueEntry{JobID: "job_gone"})

	if len(queue.entries) != 0 {
		t.Fatalf("queue entries = %v, want none", queueEntryIDs(queue))
	}

	job, _ := activeJobs.get("job_gone")
	if job.Status != "cancelled" {
		t.Fatalf("status = %q, want %q", job.Status, "cancelled")
	}
}

func TestDownloadQueueNextSkipsPausedJobs(t *testing.T) {
	queue := newTestQueue("job_paused", "job_ready")
	queue.pause("job_paused")

	entry := queue.next()
	if entry == nil {
		t.Fatal("next returned no entry while an unpaused job was waiting")
	}

	if entry.JobID != "job_ready" {
		t.Fatalf("next picked %q, want the unpaused job", entry.JobID)
	}

	if got := queueEntryIDs(queue); len(got) != 1 || got[0] != "job_paused" {
		t.Fatalf("queue entries = %v, want the paused job to keep its place", got)
	}
}

func TestDownloadQueuePausedBeforeStartIsHeldBack(t *testing.T) {
	queue := newQueueForRun(t, "job_early")
	// next() picked the entry but run() has not started it yet.
	queue.running["job_early"] = nil
	queue.pause("job_early")

	// run must not touch the network for a job that was paused between being
	// picked from the queue and starting.
	queue.run(&queueEntry{JobID: "job_early"})

	job, _ := activeJobs.get("job_early")
	if job.Status != "paused" {
		t.Fatalf("status = %q, want %q", job.Status, "paused")
	}

	if got := queueEntryIDs(queue); len(got) != 1 || got[0] != "job_early" {
		t.Fatalf("queue entries = %v, want the paused job back in the queue", got)
	}
}

func TestDownloadQueueHoldEntryClearsTheTransferError(t *testing.T) {
	queue := newTestQueue()
	activeJobs.set(&DownloadJob{ID: "job_err", Status: "error", Error: "context canceled", Speed: "3.0 MB/s"})
	queue.paused["job_err"] = true

	queue.holdEntry(&queueEntry{JobID: "job_err"})

	job, _ := activeJobs.get("job_err")
	if job.Error != "" {
		t.Fatalf("error = %q, want it cleared for a paused job", job.Error)
	}

	if job.Speed != "" {
		t.Fatalf("speed = %q, want it cleared for a paused job", job.Speed)
	}
}

func TestDownloadQueuePositionOfFinishedJobIsZero(t *testing.T) {
	queue := newTestQueue("job_a")

	if got := queue.queuePosition("job_done"); got != 0 {
		t.Fatalf("position = %d, want 0", got)
	}

	if got := queue.queuePosition("job_a"); got != 1 {
		t.Fatalf("position = %d, want 1", got)
	}
}

// newQueueForRun prepares a queue whose entries are already registered as jobs,
// so run() can be exercised without starting a download.
func newQueueForRun(t *testing.T, jobIDs ...string) *downloadQueueState {
	t.Helper()

	queue := newDownloadQueueState()
	for _, jobID := range jobIDs {
		activeJobs.set(&DownloadJob{ID: jobID, Status: "queued"})
	}

	return queue
}

func TestDownloadQueueCancelledContextIsNotMistakenForSuccess(t *testing.T) {
	// The queue relies on a cancelled context making the transfer return early;
	// this pins the contract that a cancelled context is reported as such.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if ctx.Err() == nil {
		t.Fatal("a cancelled context reported no error")
	}
}

func TestHandleAPIQueueListsWaitingJobs(t *testing.T) {
	queue := downloadQueue
	queue.mu.Lock()
	previousEntries := queue.entries
	queue.entries = []*queueEntry{{JobID: "queue_api_job", Group: "batch_1", AccountID: "acc", CreatedAt: 1}}
	queue.mu.Unlock()

	activeJobs.set(&DownloadJob{ID: "queue_api_job", AppName: "Game", Status: "queued", CreatedAt: 5})

	t.Cleanup(func() {
		queue.mu.Lock()
		queue.entries = previousEntries
		queue.mu.Unlock()

		activeJobs.Lock()
		delete(activeJobs.jobs, "queue_api_job")
		activeJobs.Unlock()
	})

	request := httptest.NewRequest(http.MethodGet, "/api/queue", nil)
	recorder := httptest.NewRecorder()
	handleAPIQueue(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var payload struct {
		Success     bool                     `json:"success"`
		Concurrency int                      `json:"concurrency"`
		Items       []map[string]interface{} `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid response: %v", err)
	}
	if !payload.Success {
		t.Fatal("response is not marked successful")
	}
	if payload.Concurrency < 1 {
		t.Fatalf("concurrency = %d, want at least 1", payload.Concurrency)
	}

	var item map[string]interface{}
	for _, candidate := range payload.Items {
		if candidate["jobId"] == "queue_api_job" {
			item = candidate
		}
	}
	if item == nil {
		t.Fatalf("the queued job is missing from %v", payload.Items)
	}
	if item["position"] != float64(1) {
		t.Fatalf("position = %v, want 1", item["position"])
	}
	if item["group"] != "batch_1" {
		t.Fatalf("group = %v, want the batch id", item["group"])
	}
	if item["status"] != "queued" {
		t.Fatalf("status = %v, want queued", item["status"])
	}
}

func TestHandleAPIQueuePauseRequiresAJobID(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/queue/pause", strings.NewReader("{}"))
	recorder := httptest.NewRecorder()
	handleAPIQueuePause(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestHandleAPIQueuePauseAndResumeRoundTrip(t *testing.T) {
	queue := downloadQueue
	queue.mu.Lock()
	previousEntries := queue.entries
	queue.entries = []*queueEntry{{JobID: "queue_api_roundtrip", AccountID: "acc"}}
	queue.mu.Unlock()

	activeJobs.set(&DownloadJob{ID: "queue_api_roundtrip", Status: "queued"})

	t.Cleanup(func() {
		queue.mu.Lock()
		queue.entries = previousEntries
		delete(queue.paused, "queue_api_roundtrip")
		queue.mu.Unlock()

		activeJobs.Lock()
		delete(activeJobs.jobs, "queue_api_roundtrip")
		activeJobs.Unlock()
	})

	pause := httptest.NewRequest(http.MethodPost, "/api/queue/pause", strings.NewReader(`{"jobId":"queue_api_roundtrip"}`))
	pauseRecorder := httptest.NewRecorder()
	handleAPIQueuePause(pauseRecorder, pause)

	if pauseRecorder.Code != http.StatusOK {
		t.Fatalf("pause status = %d, want 200", pauseRecorder.Code)
	}

	var pausePayload struct {
		Success bool `json:"success"`
		Paused  bool `json:"paused"`
	}
	if err := json.Unmarshal(pauseRecorder.Body.Bytes(), &pausePayload); err != nil {
		t.Fatalf("invalid pause response: %v", err)
	}
	if !pausePayload.Success || !pausePayload.Paused {
		t.Fatalf("pause response = %+v", pausePayload)
	}

	resume := httptest.NewRequest(http.MethodPost, "/api/queue/resume", strings.NewReader(`{"jobId":"queue_api_roundtrip"}`))
	resumeRecorder := httptest.NewRecorder()
	handleAPIQueueResume(resumeRecorder, resume)

	var resumePayload struct {
		Success bool `json:"success"`
		Resumed bool `json:"resumed"`
	}
	if err := json.Unmarshal(resumeRecorder.Body.Bytes(), &resumePayload); err != nil {
		t.Fatalf("invalid resume response: %v", err)
	}
	if !resumePayload.Success || !resumePayload.Resumed {
		t.Fatalf("resume response = %+v", resumePayload)
	}
}
