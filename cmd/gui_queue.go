package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Download queue
//
// Every download the GUI starts — a single app, an entry from the version
// history, or an item of a batch dump — is enqueued here and executed by a small
// worker pool, one job at a time by default because Apple throttles parallel
// Store downloads.
//
// A queued or running job can be paused and resumed. Pausing cancels the
// in-flight transfer; ipatool keeps the package it was writing in
// "<destination>.tmp" and the next attempt continues from the bytes already on
// disk with a Range request (see appstore.downloadFileAttempt), so a paused 4 GB
// game is not downloaded again from zero.

const (
	// downloadQueueMaxConcurrency bounds the env override so a typo cannot start
	// ten parallel Store downloads.
	downloadQueueMaxConcurrency = 4
)

// queueEntry is one item waiting for (or holding) a download slot. The job
// itself lives in activeJobs; the entry only adds the queue-specific state.
type queueEntry struct {
	JobID     string
	Group     string
	AccountID string
	Request   downloadRequestPayload
	CreatedAt int64
}

// downloadQueueState serialises job execution and tracks the paused set.
type downloadQueueState struct {
	mu        sync.Mutex
	cond      *sync.Cond
	entries   []*queueEntry
	running   map[string]context.CancelFunc
	paused    map[string]bool
	cancelled map[string]bool
	workers   int
}

var downloadQueue = newDownloadQueueState()

func newDownloadQueueState() *downloadQueueState {
	q := &downloadQueueState{
		running:   make(map[string]context.CancelFunc),
		paused:    make(map[string]bool),
		cancelled: make(map[string]bool),
	}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// downloadConcurrency reports how many downloads may run at once.
func downloadConcurrency() int {
	raw, ok := os.LookupEnv("IPATOOL_GUI_DOWNLOAD_CONCURRENCY")
	if !ok {
		return 1
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value < 1 {
		return 1
	}
	if value > downloadQueueMaxConcurrency {
		return downloadQueueMaxConcurrency
	}
	return value
}

// enqueueDownload adds a job to the queue and starts the workers on first use.
func enqueueDownload(job *DownloadJob, req downloadRequestPayload, group string) {
	entry := &queueEntry{
		JobID:     job.ID,
		Group:     strings.TrimSpace(group),
		AccountID: req.AccountID,
		Request:   req,
		CreatedAt: time.Now().UnixNano(),
	}

	downloadQueue.mu.Lock()
	downloadQueue.entries = append(downloadQueue.entries, entry)
	downloadQueue.ensureWorkersLocked()
	downloadQueue.cond.Broadcast()
	downloadQueue.mu.Unlock()

	activeJobs.update(job.ID, func(j *DownloadJob) {
		j.Status = "queued"
		j.Error = ""
		j.Speed = ""
	})
}

// ensureWorkersLocked spawns the worker goroutines once.
func (q *downloadQueueState) ensureWorkersLocked() {
	want := downloadConcurrency()
	for q.workers < want {
		q.workers++
		go q.worker()
	}
}

// worker takes one entry at a time and runs it to completion.
func (q *downloadQueueState) worker() {
	for {
		entry := q.next()
		if entry == nil {
			continue
		}

		q.run(entry)

		q.mu.Lock()
		delete(q.running, entry.JobID)
		delete(q.cancelled, entry.JobID)
		// A paused job is not finished: it is waiting in the queue again, so its
		// flag has to survive until the user resumes it.
		if !q.paused[entry.JobID] {
			delete(q.paused, entry.JobID)
		}
		q.cond.Broadcast()
		q.mu.Unlock()
	}
}

// next blocks until an entry is available and a worker slot is free. Paused
// entries are skipped without losing their place in the queue.
func (q *downloadQueueState) next() *queueEntry {
	q.mu.Lock()
	defer q.mu.Unlock()

	for {
		for len(q.running) >= downloadConcurrency() {
			q.cond.Wait()
		}

		for i, entry := range q.entries {
			if q.paused[entry.JobID] || q.cancelled[entry.JobID] {
				continue
			}

			q.entries = append(q.entries[:i], q.entries[i+1:]...)
			q.running[entry.JobID] = nil

			return entry
		}

		q.cond.Wait()
	}
}

// run executes one queued download and translates its outcome into the job
// status the GUI polls.
func (q *downloadQueueState) run(entry *queueEntry) {
	ctx, cancel := context.WithCancel(context.Background())

	q.mu.Lock()
	q.running[entry.JobID] = cancel
	stoppedAlready := q.paused[entry.JobID] || q.cancelled[entry.JobID]
	q.mu.Unlock()

	defer cancel()

	// Paused or cancelled in the short window between being picked from the
	// queue and starting: never touch the network in that case.
	if stoppedAlready {
		q.holdEntry(entry)

		return
	}

	if _, ok := activeJobs.get(entry.JobID); !ok {
		return
	}

	profile, account, release, err := guiAccounts.authenticatedProfile(entry.AccountID)
	if err != nil {
		activeJobs.update(entry.JobID, func(j *DownloadJob) {
			j.Status = "error"
			j.Error = err.Error()
		})
		return
	}
	defer release()

	job, ok := activeJobs.get(entry.JobID)
	if !ok {
		return
	}

	executeDownloadJobContext(ctx, job, entry.Request, account, profile)

	if q.wasPaused(entry.JobID) || q.isCancelled(entry.JobID) {
		q.holdEntry(entry)
	}
}

// holdEntry records that a job stopped because the user asked for it instead of
// because it finished. A paused job keeps the bytes it already downloaded in
// "<destination>.tmp" and goes back to the head of the queue, where it waits
// until the user resumes it; a cancelled job leaves the queue for good.
func (q *downloadQueueState) holdEntry(entry *queueEntry) {
	if q.isCancelled(entry.JobID) {
		activeJobs.update(entry.JobID, func(j *DownloadJob) {
			j.Status = "cancelled"
			j.Error = ""
			j.Speed = ""
		})

		return
	}

	activeJobs.update(entry.JobID, func(j *DownloadJob) {
		j.Status = "paused"
		j.Error = ""
		j.Speed = ""
	})

	q.mu.Lock()
	q.entries = append([]*queueEntry{entry}, q.entries...)
	q.paused[entry.JobID] = true
	q.mu.Unlock()
}

func (q *downloadQueueState) wasPaused(jobID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.paused[jobID]
}

func (q *downloadQueueState) isCancelled(jobID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.cancelled[jobID]
}

// enqueuePosition reports the 1-based place of a job in the queue, or 0 when the
// job is not waiting (running or finished).
func (q *downloadQueueState) queuePosition(jobID string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, entry := range q.entries {
		if entry.JobID == jobID {
			return i + 1
		}
	}
	return 0
}

// pauseDownloadJob stops a running transfer or holds a queued one back.
func pauseDownloadJob(jobID string) bool {
	return downloadQueue.pause(jobID)
}

func (q *downloadQueueState) pause(jobID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	found := false
	for _, entry := range q.entries {
		if entry.JobID == jobID {
			found = true
			break
		}
	}
	if !found {
		if _, running := q.running[jobID]; !running {
			return false
		}
		found = true
	}

	q.paused[jobID] = true
	if cancel, running := q.running[jobID]; running && cancel != nil {
		cancel()
	}

	activeJobs.update(jobID, func(j *DownloadJob) {
		if j.Status == "queued" {
			j.Status = "paused"
			j.Speed = ""
		}
	})

	return found
}

// resumeDownloadJob puts a paused job back into the rotation.
func resumeDownloadJob(jobID string) bool {
	return downloadQueue.resume(jobID)
}

func (q *downloadQueueState) resume(jobID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	if !q.paused[jobID] {
		return false
	}

	delete(q.paused, jobID)
	activeJobs.update(jobID, func(j *DownloadJob) {
		j.Status = "queued"
		j.Error = ""
		j.Speed = ""
	})

	q.cond.Broadcast()
	return true
}

// cancelDownloadJob drops a job from the queue and stops it if it is running.
func cancelDownloadJob(jobID string) bool {
	return downloadQueue.cancel(jobID)
}

func (q *downloadQueueState) cancel(jobID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	removed := false
	kept := q.entries[:0]
	for _, entry := range q.entries {
		if entry.JobID == jobID {
			removed = true
			continue
		}
		kept = append(kept, entry)
	}
	q.entries = kept
	delete(q.paused, jobID)

	if cancel, running := q.running[jobID]; running {
		q.cancelled[jobID] = true
		if cancel != nil {
			cancel()
		}
		removed = true
	}

	if removed {
		activeJobs.update(jobID, func(j *DownloadJob) {
			j.Status = "cancelled"
			j.Error = ""
			j.Speed = ""
		})
		q.cond.Broadcast()
	}

	return removed
}

// moveDownloadJob shifts a queued job within the queue. delta < 0 moves it
// closer to the front.
func moveDownloadJob(jobID string, delta int) bool {
	return downloadQueue.move(jobID, delta)
}

func (q *downloadQueueState) move(jobID string, delta int) bool {
	if delta == 0 {
		return false
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	index := -1
	for i, entry := range q.entries {
		if entry.JobID == jobID {
			index = i
			break
		}
	}
	if index < 0 {
		return false
	}

	target := index + delta
	if target < 0 {
		target = 0
	}
	if target >= len(q.entries) {
		target = len(q.entries) - 1
	}
	if target == index {
		return false
	}

	entry := q.entries[index]
	q.entries = append(q.entries[:index], q.entries[index+1:]...)
	q.entries = append(q.entries[:target], append([]*queueEntry{entry}, q.entries[target:]...)...)
	return true
}

// setAllPaused pauses or resumes every known queue item.
func setAllPaused(paused bool) int {
	return downloadQueue.setAll(paused)
}

func (q *downloadQueueState) setAll(paused bool) int {
	q.mu.Lock()
	ids := make([]string, 0, len(q.entries)+len(q.running))
	seen := make(map[string]bool, len(q.entries)+len(q.running))
	for _, entry := range q.entries {
		if !seen[entry.JobID] {
			seen[entry.JobID] = true
			ids = append(ids, entry.JobID)
		}
	}
	for id := range q.running {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	// Paused jobs that were already pulled out of the queue stay resumable too.
	for id := range q.paused {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	q.mu.Unlock()

	count := 0
	for _, id := range ids {
		if paused {
			if q.pause(id) {
				count++
			}
			continue
		}
		if q.resume(id) {
			count++
		}
	}
	return count
}

// queueSnapshot is the payload of /api/queue: queue entries joined with the live
// job state, plus jobs that are running without waiting in line.
func queueSnapshot() []map[string]interface{} {
	q := downloadQueue

	q.mu.Lock()
	entries := make([]*queueEntry, len(q.entries))
	copy(entries, q.entries)
	running := make([]string, 0, len(q.running))
	for id := range q.running {
		running = append(running, id)
	}
	paused := make(map[string]bool, len(q.paused))
	for id, value := range q.paused {
		paused[id] = value
	}
	q.mu.Unlock()

	positions := make(map[string]int, len(entries))
	for i, entry := range entries {
		positions[entry.JobID] = i + 1
	}

	items := make([]map[string]interface{}, 0, len(entries)+len(running))
	seen := make(map[string]bool, len(entries)+len(running))

	appendJob := func(job *DownloadJob, group string, position int) {
		item := map[string]interface{}{
			"jobId":      job.ID,
			"appName":    job.AppName,
			"bundleId":   job.BundleID,
			"appId":      job.AppID,
			"platform":   job.Platform,
			"status":     job.Status,
			"progress":   job.Progress,
			"bytesRead":  job.BytesRead,
			"totalBytes": job.TotalBytes,
			"speed":      job.Speed,
			"error":      job.Error,
			"warning":    job.Warning,
			"createdAt":  job.CreatedAt,
			"paused":     paused[job.ID] || job.Status == "paused",
			"position":   position,
			"group":      group,
		}
		items = append(items, item)
		seen[job.ID] = true
	}

	for _, entry := range entries {
		job, ok := activeJobs.get(entry.JobID)
		if !ok {
			continue
		}
		appendJob(job, entry.Group, positions[entry.JobID])
	}

	sort.Slice(running, func(i, j int) bool { return running[i] < running[j] })
	for _, id := range running {
		if seen[id] {
			continue
		}
		job, ok := activeJobs.get(id)
		if !ok {
			continue
		}
		appendJob(job, "", 0)
	}

	// Newest first among running jobs, queue order for the rest.
	sort.SliceStable(items, func(i, j int) bool {
		pi, _ := items[i]["position"].(int)
		pj, _ := items[j]["position"].(int)
		if pi > 0 && pj > 0 {
			return pi < pj
		}
		if pi > 0 {
			return false
		}
		if pj > 0 {
			return true
		}
		return items[i]["createdAt"].(int64) > items[j]["createdAt"].(int64)
	})

	return items
}

// hasQueueEntry reports whether a job is waiting in the queue (used by the batch
// runner to decide whether it still has to wait).
func hasQueueEntry(jobID string) bool {
	downloadQueue.mu.Lock()
	defer downloadQueue.mu.Unlock()
	for _, entry := range downloadQueue.entries {
		if entry.JobID == jobID {
			return true
		}
	}
	_, running := downloadQueue.running[jobID]
	return running
}

// handleAPIQueue lists the queue.
func handleAPIQueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":     true,
		"items":       queueSnapshot(),
		"concurrency": downloadConcurrency(),
	})
}

// queueJobRequest is the body shared by the queue mutation endpoints.
type queueJobRequest struct {
	JobID string `json:"jobId"`
	Delta int    `json:"delta"`
}

func decodeQueueJobRequest(r *http.Request) (queueJobRequest, error) {
	var req queueJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return req, err
	}
	req.JobID = strings.TrimSpace(req.JobID)
	if req.JobID == "" {
		return req, fmt.Errorf("jobId is required")
	}
	return req, nil
}

func handleAPIQueuePause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	req, err := decodeQueueJobRequest(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"paused":  pauseDownloadJob(req.JobID),
	})
}

func handleAPIQueueResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	req, err := decodeQueueJobRequest(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"resumed": resumeDownloadJob(req.JobID),
	})
}

func handleAPIQueueCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	req, err := decodeQueueJobRequest(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"cancelled": cancelDownloadJob(req.JobID),
	})
}

func handleAPIQueueMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	req, err := decodeQueueJobRequest(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"moved":   moveDownloadJob(req.JobID, req.Delta),
	})
}

func handleAPIQueuePauseAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"count":   setAllPaused(true),
	})
}

func handleAPIQueueResumeAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"count":   setAllPaused(false),
	})
}
