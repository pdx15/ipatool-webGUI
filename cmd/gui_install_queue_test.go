package cmd

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"howett.net/plist"
)

// registerInstallTestJob puts a job into the shared tracker and returns it.
func registerInstallTestJob(t *testing.T, keepFile bool, filePath string) *installJob {
	t.Helper()

	job := &installJob{
		ID:         fmt.Sprintf("%s_%d", t.Name(), time.Now().UnixNano()),
		UDID:       "device",
		FileName:   "test.ipa",
		FilePath:   filePath,
		KeepFile:   keepFile,
		Status:     "queued",
		CreatedAt:  time.Now().Unix(),
		DeviceName: "Test device",
	}
	installJobs.add(job)

	return job
}

func waitForTestCondition(t *testing.T, description string, condition func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for %s", description)
}

func TestInstallQueueRunsOneInstallPerDeviceInParallel(t *testing.T) {
	queue := newInstallQueueState()

	var (
		mu      sync.Mutex
		started []string
		active  = map[string]int{}
		peak    = map[string]int{}
	)

	gate := make(chan struct{})
	startedCh := make(chan string, 8)

	queue.run = func(ctx context.Context, job *installJob, installer, udid string, network bool) {
		mu.Lock()
		active[udid]++
		if active[udid] > peak[udid] {
			peak[udid] = active[udid]
		}
		started = append(started, job.ID)
		mu.Unlock()

		startedCh <- job.ID

		select {
		case <-gate:
		case <-ctx.Done():
		}

		mu.Lock()
		active[udid]--
		mu.Unlock()
	}

	first := registerInstallTestJob(t, true, "")
	second := registerInstallTestJob(t, true, "")
	other := registerInstallTestJob(t, true, "")

	queue.enqueue(first, "installer", "device-a", false)
	queue.enqueue(second, "installer", "device-a", false)
	queue.enqueue(other, "installer", "device-b", false)

	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case id := <-startedCh:
			got[id] = true
		case <-time.After(5 * time.Second):
			t.Fatalf("only %v started, want both devices to work at once", got)
		}
	}

	if !got[first.ID] || !got[other.ID] {
		t.Fatalf("started %v, want %q on device-a and %q on device-b", got, first.ID, other.ID)
	}

	// The second install of device-a has to wait for the first one.
	if position := queue.positionLocked(second.ID); position != 1 {
		t.Fatalf("queue position of the waiting job = %d, want 1", position)
	}

	select {
	case id := <-startedCh:
		t.Fatalf("job %q started while its device was busy", id)
	case <-time.After(120 * time.Millisecond):
	}

	close(gate)

	select {
	case id := <-startedCh:
		if id != second.ID {
			t.Fatalf("next job = %q, want %q", id, second.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the waiting job never started")
	}

	mu.Lock()
	defer mu.Unlock()

	if peak["device-a"] != 1 {
		t.Fatalf("peak parallel installs on device-a = %d, want 1", peak["device-a"])
	}

	if peak["device-b"] != 1 {
		t.Fatalf("peak parallel installs on device-b = %d, want 1", peak["device-b"])
	}
}

// writeInstallTestTool drops an executable shell script into dir.
func writeInstallTestTool(t *testing.T, dir, name, body string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("failed to create %s: %v", name, err)
	}

	return path
}

// shortenInstallWaits keeps the retry tests in the millisecond range.
func shortenInstallWaits(t *testing.T) {
	t.Helper()

	poll, retry := installDevicePollEvery, installRetryDelay
	installDevicePollEvery = 5 * time.Millisecond
	installRetryDelay = 5 * time.Millisecond

	t.Cleanup(func() {
		installDevicePollEvery = poll
		installRetryDelay = retry
	})
}

// A phone that has just finished an install often drops off the network for a
// moment; the next -n call then finds nothing and exits 1. The second package
// has to be retried instead of reported as failed.
func TestInstallWiFiRetriesAfterThePhoneDropsOffTheNetwork(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake installer is a shell script")
	}

	shortenInstallWaits(t)
	t.Setenv(installDeviceWaitEnv, "200ms")

	const udid = "00008101-000545601eb8001e"

	dir := t.TempDir()
	counter := filepath.Join(dir, "runs")

	installer := writeInstallTestTool(t, dir, "ideviceinstaller", fmt.Sprintf(`#!/bin/sh
echo run >> %q
runs=$(wc -l < %q)
if [ "$runs" -lt 2 ]; then
  echo "ERROR: Could not connect to lockdownd, error code -3" >&2
  exit 1
fi
echo "Install: Complete"
`, counter, counter))

	listTool := writeInstallTestTool(t, dir, "idevice_id", "#!/bin/sh\necho '"+udid+" (Network)'\n")
	t.Setenv("IPATOOL_IDEVICE_ID", listTool)

	job := registerInstallTestJob(t, true, "")

	executeInstallJobContext(context.Background(), job, installer, udid, true)

	current, found := installJobs.get(job.ID)
	if !found {
		t.Fatalf("the job disappeared")
	}

	if current.Status != "completed" {
		t.Fatalf("status = %q (error %q), want completed", current.Status, current.Error)
	}

	raw, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("failed to read the counter: %v", err)
	}

	if runs := strings.Count(string(raw), "run"); runs != 2 {
		t.Fatalf("the installer ran %d times, want 2", runs)
	}

	if !strings.Contains(current.Log, "повторная попытка") {
		t.Fatalf("the log does not mention the retry: %q", current.Log)
	}
}

// The library passes network=false when the phone is listed both in the mux and
// over Wi-Fi; the install still runs over the air, so it has to be retried too.
func TestInstallRetriesWhenThePhoneOnlyAnswersOverTheNetwork(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake installer is a shell script")
	}

	shortenInstallWaits(t)
	t.Setenv(installDeviceWaitEnv, "200ms")

	const udid = "00008101-000545601eb8001e"

	dir := t.TempDir()
	counter := filepath.Join(dir, "runs")

	installer := writeInstallTestTool(t, dir, "ideviceinstaller", fmt.Sprintf(`#!/bin/sh
echo run >> %q
runs=$(wc -l < %q)
if [ "$runs" -lt 2 ]; then
  echo "ERROR: Could not connect to lockdownd, error code -3" >&2
  exit 1
fi
echo "Install: Complete"
`, counter, counter))

	listTool := writeInstallTestTool(t, dir, "idevice_id", "#!/bin/sh\necho '"+udid+" (Network)'\n")
	t.Setenv("IPATOOL_IDEVICE_ID", listTool)

	job := registerInstallTestJob(t, true, "")

	// network=false, as the library sends it for a phone that is listed twice.
	executeInstallJobContext(context.Background(), job, installer, udid, false)

	current, _ := installJobs.get(job.ID)
	if current.Status != "completed" {
		t.Fatalf("status = %q (error %q), want completed", current.Status, current.Error)
	}

	raw, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("failed to read the counter: %v", err)
	}

	if runs := strings.Count(string(raw), "run"); runs != 2 {
		t.Fatalf("the installer ran %d times, want 2", runs)
	}
}

// When the phone never answers over the network, saying so beats "exit status 1"
// after a pointless install attempt.
func TestInstallWiFiReportsAPhoneThatNeverCameBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake installer is a shell script")
	}

	shortenInstallWaits(t)
	t.Setenv(installDeviceWaitEnv, "60ms")

	const udid = "00008101-000545601eb8001e"

	dir := t.TempDir()

	installer := writeInstallTestTool(t, dir, "ideviceinstaller", "#!/bin/sh\necho 'ERROR: No device found' >&2\nexit 1\n")
	listTool := writeInstallTestTool(t, dir, "idevice_id", "#!/bin/sh\nexit 0\n")
	t.Setenv("IPATOOL_IDEVICE_ID", listTool)

	job := registerInstallTestJob(t, true, "")

	executeInstallJobContext(context.Background(), job, installer, udid, true)

	current, _ := installJobs.get(job.ID)
	if current.Status != "error" {
		t.Fatalf("status = %q, want error", current.Status)
	}

	if !strings.Contains(current.Error, "не появился в Wi-Fi") {
		t.Fatalf("error = %q, want the missing-device explanation", current.Error)
	}
}

// "exit status 1" says nothing; the line the tool printed does.
func TestInstallFailureTextPrefersTheToolMessage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake installer is a shell script")
	}

	dir := t.TempDir()

	installer := writeInstallTestTool(t, dir, "ideviceinstaller",
		"#!/bin/sh\necho 'Install: ExtractingPackage (15%)'\necho 'ERROR: Could not connect to lockdownd, error code -3'\nexit 1\n")

	job := registerInstallTestJob(t, true, "")

	executeInstallJobContext(context.Background(), job, installer, "device", false)

	current, _ := installJobs.get(job.ID)
	if current.Status != "error" {
		t.Fatalf("status = %q, want error", current.Status)
	}

	if current.Error != "ERROR: Could not connect to lockdownd, error code -3" {
		t.Fatalf("error = %q, want the tool message", current.Error)
	}
}

// An ideviceinstaller that never returns used to hold its device for the rest
// of the session: everything queued behind it stayed at "queued" with nothing on
// screen to explain it.
func TestInstallQueueStopsAHungInstallAndFreesTheDevice(t *testing.T) {
	t.Setenv(installTimeoutEnv, "150ms")

	queue := newInstallQueueState()

	queue.run = func(ctx context.Context, job *installJob, installer, udid string, network bool) {
		installJobs.update(job.ID, func(j *installJob) {
			j.Status = "installing"
		})

		// The real tool waits for a device that is not coming back.
		<-ctx.Done()

		installJobs.update(job.ID, func(j *installJob) {
			j.Status = "error"
			j.Error = "signal: killed"
			j.Message = "Ошибка установки"
		})
	}

	first := registerInstallTestJob(t, true, "")
	second := registerInstallTestJob(t, true, "")

	queue.enqueue(first, "installer", "device-a", false)
	queue.enqueue(second, "installer", "device-a", false)

	waitForTestCondition(t, "the hung install to be stopped", func() bool {
		job, found := installJobs.get(first.ID)
		if !found || job.Status != "error" {
			return false
		}

		return strings.Contains(job.Message, "процесс остановлен")
	})

	waitForTestCondition(t, "the next install of the same device to start", func() bool {
		job, found := installJobs.get(second.ID)

		return found && job.Status == "installing"
	})
}

func TestInstallQueueCancelDropsWaitingJobAndItsUploadFile(t *testing.T) {
	queue := newInstallQueueState()

	gate := make(chan struct{})
	startedCh := make(chan string, 2)
	queue.run = func(ctx context.Context, job *installJob, installer, udid string, network bool) {
		startedCh <- job.ID
		<-gate
	}

	upload := filepath.Join(t.TempDir(), "upload.ipa")
	if err := os.WriteFile(upload, []byte("package"), 0o600); err != nil {
		t.Fatalf("failed to create the upload: %v", err)
	}

	blocker := registerInstallTestJob(t, true, "")
	waiting := registerInstallTestJob(t, false, upload)

	queue.enqueue(blocker, "installer", "device-a", false)
	queue.enqueue(waiting, "installer", "device-a", false)

	select {
	case <-startedCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("the first install never started")
	}

	if !queue.cancel(waiting.ID) {
		t.Fatalf("cancel of a waiting job returned false")
	}

	job, found := installJobs.get(waiting.ID)
	if !found {
		t.Fatalf("the cancelled job disappeared from the tracker")
	}

	if job.Status != "cancelled" {
		t.Fatalf("status = %q, want %q", job.Status, "cancelled")
	}

	if _, err := os.Stat(upload); !os.IsNotExist(err) {
		t.Fatalf("the temporary upload still exists (err = %v)", err)
	}

	close(gate)
}

func TestInstallQueueCancelStopsRunningJob(t *testing.T) {
	queue := newInstallQueueState()

	startedCh := make(chan string, 2)
	queue.run = func(ctx context.Context, job *installJob, installer, udid string, network bool) {
		startedCh <- job.ID
		// The real executor reports the killed process as an error.
		<-ctx.Done()
		installJobs.update(job.ID, func(j *installJob) {
			j.Status = "error"
			j.Error = "signal: killed"
			j.Message = "Ошибка установки"
		})
	}

	job := registerInstallTestJob(t, true, "")
	queue.enqueue(job, "installer", "device-a", false)

	select {
	case <-startedCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("the install never started")
	}

	if !queue.cancel(job.ID) {
		t.Fatalf("cancel of a running job returned false")
	}

	waitForTestCondition(t, "the cancelled install to finish", func() bool {
		current, found := installJobs.get(job.ID)
		return found && current.Status == "cancelled"
	})

	current, _ := installJobs.get(job.ID)
	if current.Error != "" {
		t.Fatalf("error = %q, want it cleared for a cancelled install", current.Error)
	}
}

func TestInstallQueuePositionCountsPerDevice(t *testing.T) {
	queue := newInstallQueueState()

	blocker := registerInstallTestJob(t, true, "")
	first := registerInstallTestJob(t, true, "")
	second := registerInstallTestJob(t, true, "")
	other := registerInstallTestJob(t, true, "")

	queue.mu.Lock()
	queue.entries = []*installQueueEntry{
		{JobID: blocker.ID, UDID: "device-a"},
		{JobID: first.ID, UDID: "device-a"},
		{JobID: other.ID, UDID: "device-b"},
		{JobID: second.ID, UDID: "device-a"},
	}

	cases := map[string]int{
		blocker.ID: 1,
		first.ID:   2,
		other.ID:   1,
		second.ID:  3,
	}

	for jobID, want := range cases {
		if got := queue.positionLocked(jobID); got != want {
			queue.mu.Unlock()
			t.Fatalf("position of %q = %d, want %d", jobID, got, want)
		}
	}

	queue.mu.Unlock()

	if position := queue.positionLocked("unknown"); position != 0 {
		t.Fatalf("position of an unknown job = %d, want 0", position)
	}
}

// writeTestIPAEntries writes an archive with the given entries.
func writeTestIPAEntries(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()

	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("failed to create the package: %v", err)
	}

	writer := zip.NewWriter(file)
	for name, data := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			_ = file.Close()
			t.Fatalf("failed to create %q: %v", name, err)
		}

		if _, err := entry.Write(data); err != nil {
			_ = file.Close()
			t.Fatalf("failed to write %q: %v", name, err)
		}
	}

	if err := writer.Close(); err != nil {
		_ = file.Close()
		t.Fatalf("failed to close the archive: %v", err)
	}

	if err := file.Close(); err != nil {
		t.Fatalf("failed to close the file: %v", err)
	}
}

func mustTestPlist(t *testing.T, values map[string]interface{}) []byte {
	t.Helper()

	data, err := plist.Marshal(values, plist.BinaryFormat)
	if err != nil {
		t.Fatalf("failed to build a plist: %v", err)
	}

	return data
}

// writeTestIPAWithAccount imitates a package downloaded by ipatool: an
// Info.plist of the app plus the iTunesMetadata.plist holding the Apple ID.
func writeTestIPAWithAccount(t *testing.T, path, account string) {
	t.Helper()

	info := mustTestPlist(t, map[string]interface{}{
		"CFBundleDisplayName":        "Board Kings",
		"CFBundleShortVersionString": "2.3.1",
		"MinimumOSVersion":           "14.0",
		"CFBundleSupportedPlatforms": []string{"iPhoneOS"},
		"CFBundleIdentifier":         "com.example.boardkings",
	})

	store := mustTestPlist(t, map[string]interface{}{
		"apple-id":                account,
		"userName":                account,
		"softwareVersionBundleId": "com.example.boardkings",
		"itemName":                "Board Kings",
	})

	writeTestIPAEntries(t, path, map[string][]byte{
		"Payload/BoardKings.app/Info.plist": info,
		"iTunesMetadata.plist":              store,
	})
}

func TestLibraryReadsAccountFromStoreMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Board Kings_2.3.1_iOS14.0.ipa")
	writeTestIPAWithAccount(t, path, "john@example.com")

	metadata, err := readLibraryPackageMetadata(path, ".ipa")
	if err != nil {
		t.Fatalf("readLibraryPackageMetadata returned an error: %v", err)
	}

	if metadata.Account != "john@example.com" {
		t.Fatalf("account = %q, want %q", metadata.Account, "john@example.com")
	}

	if metadata.BundleID != "com.example.boardkings" {
		t.Fatalf("bundle id = %q", metadata.BundleID)
	}

	if metadata.DisplayName != "Board Kings" || metadata.Version != "2.3.1" {
		t.Fatalf("metadata = %+v", metadata)
	}
}

func TestLibraryPrefersThePackageAccountOverTheFileName(t *testing.T) {
	directory := t.TempDir()
	fileName := "Board Kings_2.3.1_iOS14.0_olduser.ipa"
	path := filepath.Join(directory, fileName)
	writeTestIPAWithAccount(t, path, "new@example.com")

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("failed to stat the package: %v", err)
	}

	item := libraryItemFor(directory, fileName, info)
	if item.Account != "new@example.com" {
		t.Fatalf("account = %q, want the account from iTunesMetadata.plist", item.Account)
	}

	if item.AccountSource != "package" {
		t.Fatalf("account source = %q, want %q", item.AccountSource, "package")
	}

	// A package without the store metadata can only fall back to the name.
	plain := filepath.Join(directory, "Board Kings_2.3.1_iOS14.0_olduser2.ipa")
	writeTestIPA(t, plain)

	plainInfo, err := os.Stat(plain)
	if err != nil {
		t.Fatalf("failed to stat the package: %v", err)
	}

	plainItem := libraryItemFor(directory, filepath.Base(plain), plainInfo)
	if plainItem.Account != "olduser2" {
		t.Fatalf("account = %q, want the account suffix of the file name", plainItem.Account)
	}

	if plainItem.AccountSource != "filename" {
		t.Fatalf("account source = %q, want %q", plainItem.AccountSource, "filename")
	}
}

func TestSortLibraryItemsIgnoresTheAccount(t *testing.T) {
	items := []libraryItem{
		{FileName: "b.ipa", DisplayName: "Bravo", Account: "zed@example.com", ModifiedAt: 2},
		{FileName: "c.ipa", DisplayName: "Charlie", Account: "amy@example.com", ModifiedAt: 3},
		{FileName: "a.ipa", DisplayName: "Alpha", ModifiedAt: 1},
		{FileName: "d.ipa", DisplayName: "Delta", Account: "Amy@example.com", ModifiedAt: 4},
	}

	names := func(list []libraryItem) []string {
		result := make([]string, 0, len(list))
		for _, item := range list {
			result = append(result, item.DisplayName)
		}

		return result
	}

	// Sorting by the Apple ID grouped unrelated packages together; the account is
	// a filter now, so a stored or bookmarked "account" order must fall back to
	// the modification date instead of quietly keeping the old behaviour.
	sorted := append([]libraryItem(nil), items...)
	sortLibraryItems(sorted, "account", "asc")

	if got := strings.Join(names(sorted), ","); got != "Alpha,Bravo,Charlie,Delta" {
		t.Fatalf("account sort = %s, want the date order", got)
	}
}

func TestInstallQueueHandlersReportAndCancel(t *testing.T) {
	job := registerInstallTestJob(t, true, "")

	statuses := httptest.NewRecorder()
	handleAPIInstallStatuses(statuses, httptest.NewRequest(http.MethodGet, "/api/install/statuses?jobIds="+job.ID+",missing", nil))

	var payload struct {
		Success bool         `json:"success"`
		Jobs    []installJob `json:"jobs"`
	}
	if err := json.NewDecoder(statuses.Body).Decode(&payload); err != nil {
		t.Fatalf("failed to decode the response: %v", err)
	}

	if !payload.Success || len(payload.Jobs) != 1 || payload.Jobs[0].ID != job.ID {
		t.Fatalf("statuses payload = %+v", payload)
	}

	empty := httptest.NewRecorder()
	handleAPIInstallStatuses(empty, httptest.NewRequest(http.MethodGet, "/api/install/statuses", nil))
	if empty.Code != http.StatusBadRequest {
		t.Fatalf("status code without job ids = %d, want 400", empty.Code)
	}

	cancelBody := bytes.NewBufferString(fmt.Sprintf(`{"jobId":%q}`, job.ID))
	cancel := httptest.NewRecorder()
	handleAPIInstallCancel(cancel, httptest.NewRequest(http.MethodPost, "/api/install/cancel", cancelBody))

	var cancelPayload struct {
		Success   bool `json:"success"`
		Cancelled bool `json:"cancelled"`
	}
	if err := json.NewDecoder(cancel.Body).Decode(&cancelPayload); err != nil {
		t.Fatalf("failed to decode the cancel response: %v", err)
	}

	if !cancelPayload.Success {
		t.Fatalf("cancel response = %+v", cancelPayload)
	}
}

func TestLibraryBatchInstallQueuesEveryPackage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake installer is a shell script")
	}

	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to read the working directory: %v", err)
	}

	directory := t.TempDir()
	if err := os.Chdir(directory); err != nil {
		t.Fatalf("failed to enter the temporary directory: %v", err)
	}

	t.Cleanup(func() { _ = os.Chdir(previous) })

	installer := filepath.Join(directory, "ideviceinstaller")
	if err := os.WriteFile(installer, []byte("#!/bin/sh\necho 'Installing'\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("failed to create the fake installer: %v", err)
	}

	t.Setenv("IPATOOL_IDEVICEINSTALLER", installer)

	downloads := libraryDirectory()
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatalf("failed to create the download folder: %v", err)
	}

	for _, name := range []string{"Alpha_1.0_iOS16.0.ipa", "Bravo_2.0_iOS16.0.ipa"} {
		writeTestIPA(t, filepath.Join(downloads, name))
	}

	body := bytes.NewBufferString(`{"fileNames":["Alpha_1.0_iOS16.0.ipa","Bravo_2.0_iOS16.0.ipa","../escape.ipa"],"udid":"device-a","deviceName":"iPhone"}`)
	recorder := httptest.NewRecorder()
	handleAPILibraryInstallBatch(recorder, httptest.NewRequest(http.MethodPost, "/api/library/install-batch", body))

	var payload struct {
		Success bool `json:"success"`
		Count   int  `json:"count"`
		Jobs    []struct {
			FileName      string `json:"fileName"`
			JobID         string `json:"jobId"`
			QueuePosition int    `json:"queuePosition"`
		} `json:"jobs"`
		Skipped []struct {
			FileName string `json:"fileName"`
			Message  string `json:"message"`
		} `json:"skipped"`
	}

	responseBody := recorder.Body.Bytes()
	if err := json.NewDecoder(bytes.NewReader(responseBody)).Decode(&payload); err != nil {
		t.Fatalf("failed to decode the response: %v", err)
	}

	if !payload.Success || payload.Count != 2 || len(payload.Jobs) != 2 {
		t.Fatalf("batch response (%d) = %s", recorder.Code, responseBody)
	}

	if len(payload.Skipped) != 1 || payload.Skipped[0].FileName != "../escape.ipa" {
		t.Fatalf("skipped = %+v, want the traversal name", payload.Skipped)
	}

	if payload.Jobs[0].JobID == payload.Jobs[1].JobID {
		t.Fatalf("both packages got the same job id %q", payload.Jobs[0].JobID)
	}

	for _, job := range payload.Jobs {
		if job.JobID == "" {
			t.Fatalf("job without an id: %+v", job)
		}

		// Each id must lead to its own package, not to whichever job was
		// registered last.
		current, found := installJobs.get(job.JobID)
		if !found {
			t.Fatalf("job %q is not tracked", job.JobID)
		}

		if filepath.Base(current.FilePath) != job.FileName {
			t.Fatalf("job %q holds %q, want %q", job.JobID, current.FilePath, job.FileName)
		}

		waitForTestCondition(t, "the queued install to run", func() bool {
			current, found := installJobs.get(job.JobID)
			return found && (current.Status == "completed" || current.Status == "installing")
		})

		final, _ := installJobs.get(job.JobID)
		if final.Status != "installing" && final.Status != "completed" {
			t.Fatalf("job %q status = %q", job.FileName, final.Status)
		}

		if _, err := os.Stat(filepath.Join(downloads, job.FileName)); err != nil {
			t.Fatalf("the library package was removed: %v", err)
		}
	}

	// Both packages ran one after another on the same device.
	waitForTestCondition(t, "both installs to finish", func() bool {
		for _, job := range payload.Jobs {
			current, found := installJobs.get(job.JobID)
			if !found || current.Status != "completed" {
				return false
			}
		}

		return true
	})
}

func TestLibraryBatchInstallValidatesTheRequest(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{name: "no body", body: `{}`, want: http.StatusBadRequest},
		{name: "no packages", body: `{"udid":"device-a"}`, want: http.StatusBadRequest},
		{name: "no device", body: `{"fileNames":["a.ipa"]}`, want: http.StatusBadRequest},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handleAPILibraryInstallBatch(recorder, httptest.NewRequest(http.MethodPost, "/api/library/install-batch", bytes.NewBufferString(test.body)))

			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d", recorder.Code, test.want)
			}
		})
	}

	tooMany := make([]string, libraryBatchInstallLimit+1)
	for i := range tooMany {
		tooMany[i] = "test.ipa"
	}

	encoded, err := json.Marshal(map[string]interface{}{"fileNames": tooMany, "udid": "device-a"})
	if err != nil {
		t.Fatalf("failed to encode the payload: %v", err)
	}

	recorder := httptest.NewRecorder()
	handleAPILibraryInstallBatch(recorder, httptest.NewRequest(http.MethodPost, "/api/library/install-batch", bytes.NewReader(encoded)))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for %d packages", recorder.Code, len(tooMany))
	}
}
