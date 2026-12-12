package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Install queue
//
// ideviceinstaller speaks to one device at a time: two installs started against
// the same iPhone collide on lockdownd and on the staging directory inside the
// device, and one of them fails. Every install of the GUI — an upload from the
// "Install" tab, a single package from the library or a whole batch of them —
// therefore goes through this queue, which runs at most one install per device
// and lets different devices work in parallel.
//
// Jobs are visible through installJobs; the queue only decides when a job runs
// and reports its place in line.

// An install that never returns would hold its device for the rest of the
// session: nothing after it in the queue would start, and the rows would sit at
// "queued" with no explanation. ideviceinstaller has no timeout of its own, so
// the queue puts a generous one around the process; it can be changed for a
// slow cable with IPATOOL_INSTALL_TIMEOUT (a Go duration, e.g. "40m").
const (
	installTimeoutEnv     = "IPATOOL_INSTALL_TIMEOUT"
	installTimeoutDefault = 15 * time.Minute
)

// installJobTimeout is how long one ideviceinstaller run may take.
func installJobTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv(installTimeoutEnv))
	if raw != "" {
		if value, err := time.ParseDuration(raw); err == nil && value > 0 {
			return value
		}
	}

	return installTimeoutDefault
}

// installQueueEntry is one install waiting for the device to become free.
type installQueueEntry struct {
	JobID     string
	UDID      string
	Installer string
	Network   bool
}

// installQueueState serialises the queued installs per device.
type installQueueState struct {
	mu        sync.Mutex
	cond      *sync.Cond
	entries   []*installQueueEntry
	running   map[string]string // device UDID -> job id
	cancelled map[string]bool   // jobs stopped while they were running
	cancels   map[string]context.CancelFunc
	started   bool
	// run executes one install. Tests replace it with a recorder.
	run func(ctx context.Context, job *installJob, installer, udid string, network bool)
}

var installQueue = newInstallQueueState()

func newInstallQueueState() *installQueueState {
	queue := &installQueueState{
		running:   make(map[string]string),
		cancelled: make(map[string]bool),
		cancels:   make(map[string]context.CancelFunc),
		run:       executeInstallJobContext,
	}
	queue.cond = sync.NewCond(&queue.mu)

	return queue
}

// enqueueInstall puts a registered install job in line for its device.
func enqueueInstall(job *installJob, installer, udid string, network bool) {
	installQueue.enqueue(job, installer, udid, network)
}

func (q *installQueueState) enqueue(job *installJob, installer, udid string, network bool) {
	entry := &installQueueEntry{
		JobID:     job.ID,
		UDID:      udid,
		Installer: installer,
		Network:   network,
	}

	q.mu.Lock()
	q.entries = append(q.entries, entry)
	position := q.positionLocked(job.ID)
	q.mu.Unlock()

	// Record the place before the scheduler may start the job, otherwise a fast
	// pick would be overwritten with "queued" while the install already runs.
	installJobs.update(job.ID, func(j *installJob) {
		j.Status = "queued"
		j.Error = ""
		j.QueuePosition = position
		if position > 1 {
			j.Message = fmt.Sprintf("В очереди на установку: %d", position)
		} else if j.Network {
			j.Message = "Ожидает устройства (Wi-Fi)…"
		} else {
			j.Message = "Ожидает устройства…"
		}
	})

	q.mu.Lock()
	q.ensureSchedulerLocked()
	q.cond.Broadcast()
	q.mu.Unlock()
}

// queueWatchdogInterval is how often a waiting queue is poked awake. The
// condition variable already covers every state change; the tick is insurance
// against a wakeup that never arrives, because a lost one leaves the job on
// screen at "queued" with no way out of it.
const queueWatchdogInterval = 5 * time.Second

// ensureSchedulerLocked starts the single scheduler goroutine on first use.
func (q *installQueueState) ensureSchedulerLocked() {
	if q.started {
		return
	}

	q.started = true

	go q.scheduler()
	go q.watchdog()
}

// watchdog re-examines the queue now and then, so a device that was freed
// without a signal cannot keep the rest of the queue waiting forever.
func (q *installQueueState) watchdog() {
	ticker := time.NewTicker(queueWatchdogInterval)
	defer ticker.Stop()

	for range ticker.C {
		q.mu.Lock()
		q.cond.Broadcast()
		q.mu.Unlock()
	}
}

// scheduler hands every ready entry to its own goroutine and never blocks on a
// running install, so a second device is served immediately.
func (q *installQueueState) scheduler() {
	for {
		entry := q.next()
		go q.execute(entry)
	}
}

// next blocks until an entry is available for a device that is not busy.
func (q *installQueueState) next() *installQueueEntry {
	q.mu.Lock()
	defer q.mu.Unlock()

	for {
		if entry := q.pickLocked(); entry != nil {
			return entry
		}

		q.cond.Wait()
	}
}

// pickLocked takes the oldest entry whose device is free and marks that device
// busy. The caller must hold the lock.
func (q *installQueueState) pickLocked() *installQueueEntry {
	kept := q.entries[:0]

	var picked *installQueueEntry

	for _, entry := range q.entries {
		if picked == nil {
			if _, busy := q.running[entry.UDID]; !busy {
				picked = entry
				continue
			}
		}

		kept = append(kept, entry)
	}

	q.entries = kept
	if picked != nil {
		q.running[picked.UDID] = picked.JobID
	}

	return picked
}

// execute runs one install and frees its device afterwards.
func (q *installQueueState) execute(entry *installQueueEntry) {
	base, cancel := context.WithCancel(context.Background())
	ctx, stopTimeout := context.WithTimeout(base, installJobTimeout())

	q.mu.Lock()
	q.cancels[entry.JobID] = cancel
	stoppedAlready := q.cancelled[entry.JobID]
	q.mu.Unlock()

	defer stopTimeout()
	defer cancel()

	if !stoppedAlready {
		if job, found := installJobs.get(entry.JobID); found {
			installJobs.update(entry.JobID, func(j *installJob) {
				j.QueuePosition = 0
			})
			q.run(ctx, job, entry.Installer, entry.UDID, entry.Network)
		}
	}

	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)

	q.mu.Lock()
	delete(q.running, entry.UDID)
	delete(q.cancels, entry.JobID)
	wasCancelled := q.cancelled[entry.JobID]
	delete(q.cancelled, entry.JobID)
	q.cond.Broadcast()
	q.mu.Unlock()

	// A cancelled install may have reported the killed process as an error.
	if wasCancelled {
		installJobs.update(entry.JobID, func(j *installJob) {
			j.Status = "cancelled"
			j.Error = ""
			j.Progress = 0
			j.Message = "Установка отменена"
		})

		return
	}

	// The killed process reported itself as an error; say why it was killed.
	if timedOut {
		limit := installJobTimeout()
		installJobs.update(entry.JobID, func(j *installJob) {
			j.Status = "error"
			j.Progress = 0
			j.Message = fmt.Sprintf("Установка не уложилась в %s — процесс остановлен", formatInstallTimeout(limit))
			j.Error = fmt.Sprintf("ideviceinstaller did not finish within %s", limit)
		})
	}
}

// formatInstallTimeout prints a limit the way a person would say it: minutes and
// seconds, not the Go duration "1m30s".
func formatInstallTimeout(limit time.Duration) string {
	switch {
	case limit >= time.Minute:
		minutes := int(limit / time.Minute)
		seconds := int((limit % time.Minute) / time.Second)
		if seconds == 0 {
			return fmt.Sprintf("%d мин", minutes)
		}

		return fmt.Sprintf("%d мин %d с", minutes, seconds)
	case limit >= time.Second:
		return fmt.Sprintf("%d с", int(limit/time.Second))
	default:
		return limit.String()
	}
}

// cancelInstallJob stops an install: a waiting job leaves the queue, a running
// one has its ideviceinstaller process killed.
func cancelInstallJob(jobID string) bool {
	return installQueue.cancel(jobID)
}

func (q *installQueueState) cancel(jobID string) bool {
	q.mu.Lock()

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

	running := false
	for _, id := range q.running {
		if id == jobID {
			running = true

			break
		}
	}

	if running {
		removed = true
		q.cancelled[jobID] = true
		if cancel := q.cancels[jobID]; cancel != nil {
			cancel()
		}
	}

	q.cond.Broadcast()
	q.mu.Unlock()

	if !removed {
		return false
	}

	if running {
		// execute() owns the final status of a job it is running.
		return true
	}

	installJobs.update(jobID, func(j *installJob) {
		j.Status = "cancelled"
		j.Error = ""
		j.Progress = 0
		j.QueuePosition = 0
		j.Message = "Установка отменена"
	})

	// The package of a cancelled upload is a temporary file nobody will use now.
	if job, found := installJobs.get(jobID); found && !job.KeepFile && job.FilePath != "" {
		_ = os.Remove(job.FilePath)
	}

	return true
}

// installQueuePosition reports the 1-based place of a waiting job among the jobs
// of the same device, or 0 when it is running or finished.
func installQueuePosition(jobID string) int {
	installQueue.mu.Lock()
	defer installQueue.mu.Unlock()

	return installQueue.positionLocked(jobID)
}

func (q *installQueueState) positionLocked(jobID string) int {
	udid := ""
	for _, entry := range q.entries {
		if entry.JobID == jobID {
			udid = entry.UDID

			break
		}
	}

	if udid == "" {
		return 0
	}

	position := 0
	for _, entry := range q.entries {
		if entry.UDID != udid {
			continue
		}

		position++
		if entry.JobID == jobID {
			return position
		}
	}

	return 0
}

// handleAPIInstallCancel drops a waiting install or stops a running one.
func handleAPIInstallCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		JobID string `json:"jobId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	jobID := strings.TrimSpace(req.JobID)
	if jobID == "" {
		jsonError(w, http.StatusBadRequest, "jobId is required")
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"cancelled": cancelInstallJob(jobID),
	})
}

// handleAPIInstallStatuses answers with several jobs at once, so a batch of
// installs costs one request per poll instead of one request per package.
func handleAPIInstallStatuses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	raw := r.URL.Query().Get("jobIds")
	if strings.TrimSpace(raw) == "" {
		jsonError(w, http.StatusBadRequest, "jobIds is required")
		return
	}

	const maxJobIDs = 200

	jobs := make([]interface{}, 0, 8)
	for _, id := range strings.Split(raw, ",") {
		if len(jobs) >= maxJobIDs {
			break
		}

		jobID := strings.TrimSpace(id)
		if jobID == "" {
			continue
		}

		job, found := installJobs.get(jobID)
		if !found {
			continue
		}

		job.QueuePosition = installQueuePosition(jobID)
		jobs = append(jobs, job)
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"jobs":    jobs,
	})
}
