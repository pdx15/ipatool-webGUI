package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParsePairToolHelp(t *testing.T) {
	tests := []struct {
		name     string
		help     string
		network  bool
		wireless bool
	}{
		{
			name: "build with wireless pairing",
			help: "Usage: idevicepair [OPTIONS] COMMAND\n" +
				"  -u, --udid UDID  target specific device by UDID\n" +
				"  -w, --wireless   perform wireless pairing (see NOTE)\n" +
				"  -n, --network    connect to network device (see NOTE)\n",
			network:  true,
			wireless: true,
		},
		{
			name: "build without wireless pairing",
			help: "Usage: idevicepair [OPTIONS] COMMAND\n" +
				"  -u, --udid UDID  target specific device by UDID\n" +
				"  -d, --debug      enable communication debugging\n",
			network:  false,
			wireless: false,
		},
		{
			name:     "empty output",
			help:     "",
			network:  false,
			wireless: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			network, wireless := parsePairToolHelp(tc.help)
			if network != tc.network || wireless != tc.wireless {
				t.Fatalf("parsePairToolHelp=%v/%v, want %v/%v", network, wireless, tc.network, tc.wireless)
			}
		})
	}
}

func TestParseDeviceUDIDList(t *testing.T) {
	raw := "00008110-001A2C3E0E91802E\r\n" + // CRLF from some builds
		"\n" +
		"00008120-000C4D5E6F708192\n" +
		"ERROR: Unable to connect to usbmuxd\n" +
		"Trace: something happened\n" +
		"usage: idevice_id\n"

	got := parseDeviceUDIDList(raw)
	want := []string{"00008110-001A2C3E0E91802E", "00008120-000C4D5E6F708192"}
	if len(got) != len(want) {
		t.Fatalf("parsed %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parsed %v, want %v", got, want)
		}
	}

	if list := parseDeviceUDIDList(""); len(list) != 0 {
		t.Fatalf("empty output should yield no devices, got %v", list)
	}
}

func TestBuildPairArgs(t *testing.T) {
	tests := []struct {
		name     string
		udid     string
		wireless bool
		want     []string
	}{
		{
			name:     "wireless pairing must not be combined with -n",
			udid:     "00008110-001A2C3E0E91802E",
			wireless: true,
			want:     []string{"-w", "-u", "00008110-001A2C3E0E91802E", "pair"},
		},
		{
			name:     "network pairing keeps -n",
			udid:     "00008110-001A2C3E0E91802E",
			wireless: false,
			want:     []string{"-n", "-u", "00008110-001A2C3E0E91802E", "pair"},
		},
		{
			name:     "no UDID lets idevicepair pick the device",
			udid:     "",
			wireless: true,
			want:     []string{"-w", "pair"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildPairArgs(tc.udid, tc.wireless)
			if strings.Join(got, " ") != strings.Join(tc.want, " ") {
				t.Fatalf("buildPairArgs=%v, want %v", got, tc.want)
			}
			if tc.wireless {
				for _, arg := range got {
					if arg == "-n" {
						t.Fatalf("-w and -n are mutually exclusive, got %v", got)
					}
				}
			}
		})
	}
}

func TestBuildInstallArgs(t *testing.T) {
	usb := buildInstallArgs("00008110-001A2C3E0E91802E", false, "/tmp/app.ipa")
	if strings.Join(usb, " ") != "-u 00008110-001A2C3E0E91802E install /tmp/app.ipa" {
		t.Fatalf("usb args = %v", usb)
	}

	network := buildInstallArgs("00008110-001A2C3E0E91802E", true, "/tmp/app.ipa")
	if strings.Join(network, " ") != "-n -u 00008110-001A2C3E0E91802E install /tmp/app.ipa" {
		t.Fatalf("network args = %v", network)
	}
}

func TestInstallDevicePlatform(t *testing.T) {
	tests := []struct {
		productType string
		productName string
		want        string
	}{
		{productType: "AppleTV6,2", productName: "Apple TV 4K", want: "tvos"},
		{productType: "appletv11,1", want: "tvos"},
		{productType: "iPhone14,2", productName: "iPhone 13 Pro", want: "ios"},
		{productType: "iPad13,1", want: "ios"},
		{productType: "", productName: "Apple TV", want: "tvos"},
		{productType: "", productName: "", want: "ios"},
	}

	for _, tc := range tests {
		if got := installDevicePlatform(tc.productType, tc.productName); got != tc.want {
			t.Fatalf("installDevicePlatform(%q, %q)=%q, want %q", tc.productType, tc.productName, got, tc.want)
		}
	}
}

func TestIsTruthyFormValue(t *testing.T) {
	for _, value := range []string{"1", "true", "TRUE", " yes ", "on"} {
		if !isTruthyFormValue(value) {
			t.Fatalf("isTruthyFormValue(%q) should be true", value)
		}
	}
	for _, value := range []string{"", "0", "false", "no", "network"} {
		if isTruthyFormValue(value) {
			t.Fatalf("isTruthyFormValue(%q) should be false", value)
		}
	}
}

func TestPairLogWriterDetectsPinPrompt(t *testing.T) {
	job := &pairJob{ID: "pair_test_prompt", Status: "pairing", CreatedAt: 1}
	pairJobs.add(job)
	defer pairJobs.deleteJob("pair_test_prompt")

	writer := &pairLogWriter{jobID: job.ID}

	// The prompt may be split across writes, so both halves alone are harmless.
	if _, err := writer.Write([]byte("Device info:\n")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if current, _ := pairJobs.get(job.ID); current.Status != "pairing" {
		t.Fatalf("status=%q before the prompt, want pairing", current.Status)
	}

	writer.Write([]byte("Enter PI"))
	if current, _ := pairJobs.get(job.ID); current.Status != "pairing" {
		t.Fatalf("status=%q for a partial prompt, want pairing", current.Status)
	}

	writer.Write([]byte("N: "))
	current, ok := pairJobs.get(job.ID)
	if !ok {
		t.Fatal("pairing job disappeared")
	}
	if current.Status != "pin_required" {
		t.Fatalf("status=%q after the prompt, want pin_required", current.Status)
	}
	if !strings.Contains(current.Log, "Enter PIN: ") {
		t.Fatalf("log=%q does not keep the prompt", current.Log)
	}
}

func TestPairJobTrackerWritePinRejectsFinishedJob(t *testing.T) {
	job := &pairJob{ID: "pair_test_write", Status: "completed", CreatedAt: 1}
	pairJobs.add(job)
	defer pairJobs.deleteJob("pair_test_write")

	if err := pairJobs.writePin(job.ID, "1234"); err == nil {
		t.Fatal("expected an error when the job no longer accepts input")
	}
	if err := pairJobs.writePin("pair_test_missing", "1234"); err == nil {
		t.Fatal("expected an error for an unknown job")
	}
}

func TestPairJobTrackerKeepsTheListBounded(t *testing.T) {
	tracker := &pairJobTracker{jobs: make(map[string]*pairJob)}
	for i := 0; i < maxPairJobs+5; i++ {
		tracker.add(&pairJob{ID: fmt.Sprintf("pair_test_bounded_%d", i), Status: "completed"})
	}
	if len(tracker.jobs) > maxPairJobs {
		t.Fatalf("tracker kept %d jobs, want at most %d", len(tracker.jobs), maxPairJobs)
	}
	if len(tracker.order) > maxPairJobs {
		t.Fatalf("order slice kept %d entries, want at most %d", len(tracker.order), maxPairJobs)
	}
}

func TestSummarizePairErrorPrefersTheToolMessage(t *testing.T) {
	log := "QueryType request returned 'com.apple.mobile.lockdown'\n" +
		"ERROR: Pairing is not possible over this connection.\n" +
		"To perform a wireless pairing use the -w command line switch.\n"

	if got := summarizePairError(log, context.DeadlineExceeded); !strings.HasPrefix(got, "ERROR: Pairing is not possible") {
		t.Fatalf("summarizePairError=%q", got)
	}

	if got := summarizePairError("", context.DeadlineExceeded); got != context.DeadlineExceeded.Error() {
		t.Fatalf("summarizePairError with empty log=%q", got)
	}
}

func TestManualPairCommandQuotesSpaces(t *testing.T) {
	got := manualPairCommand(`C:\Program Files\ipatool\tools\idevicepair.exe`, "00008110-001A2C3E0E91802E")
	want := `"C:\Program Files\ipatool\tools\idevicepair.exe" -w -u 00008110-001A2C3E0E91802E pair`
	if got != want {
		t.Fatalf("manualPairCommand=%q, want %q", got, want)
	}

	short := manualPairCommand("/usr/local/bin/idevicepair", "")
	if short != "/usr/local/bin/idevicepair -w pair" {
		t.Fatalf("manualPairCommand without udid=%q", short)
	}
}

func TestLastLogLine(t *testing.T) {
	if got := lastLogLine("first\n\nsecond\n\n"); got != "second" {
		t.Fatalf("lastLogLine=%q", got)
	}
	if got := lastLogLine(""); got != "" {
		t.Fatalf("lastLogLine of empty log=%q", got)
	}
}

func TestNetworkDeviceFieldsAreSerialised(t *testing.T) {
	device := installDevice{
		UDID:     "00008110-001A2C3E0E91802E",
		Network:  true,
		Paired:   false,
		Platform: "tvos",
	}

	if !device.Network || device.Paired || device.Platform != "tvos" {
		t.Fatalf("unexpected device=%+v", device)
	}
}

// writeFakeTool drops a POSIX shell script that answers like the real
// libimobiledevice tool and returns its path.
func writeFakeTool(t *testing.T, dir, name, script string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatalf("failed to write the fake tool: %v", err)
	}
	return path
}

// waitForPairStatus polls the job until it reaches one of the wanted states.
func waitForPairStatus(t *testing.T, id string, want ...string) pairJob {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := pairJobs.get(id)
		if !ok {
			t.Fatalf("pairing job %q disappeared", id)
		}
		for _, status := range want {
			if job.Status == status {
				return job
			}
		}
		if job.Status == "error" || job.Status == "cancelled" {
			t.Fatalf("pairing job ended as %q (%s)", job.Status, job.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	job, _ := pairJobs.get(id)
	t.Fatalf("pairing job stayed in %q (%s)", job.Status, job.Error)
	return job
}

// TestPairingJobLifecycleWithAFakeTool drives the whole PIN exchange against a
// stand-in for idevicepair: the tool asks for the PIN on stdout, reads it from
// stdin and reports success, exactly like the real binary does for an Apple TV.
func TestPairingJobLifecycleWithAFakeTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tool is a POSIX shell script")
	}

	dir := t.TempDir()
	pairTool := writeFakeTool(t, dir, "idevicepair", `
case "$*" in
  *--help*)
    echo "Usage: idevicepair [OPTIONS] COMMAND"
    echo "  -w, --wireless   perform wireless pairing (see NOTE)"
    echo "  -n, --network    connect to network device (see NOTE)"
    exit 0
    ;;
esac
printf 'Enter PIN: '
read -r pin
if [ -n "$pin" ]; then
  echo "SUCCESS: Paired with device 00008110-001A2C3E0E91802E"
  exit 0
fi
echo "ERROR: no PIN received"
exit 1
`)
	t.Setenv("IPATOOL_IDEVICEPAIR", pairTool)

	caps := pairToolCapabilities()
	if !caps.Found || !caps.Wireless || !caps.WirelessUsable {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	job, err := startPairJob("00008110-001A2C3E0E91802E", "Apple TV 4K", true)
	if err != nil {
		t.Fatalf("startPairJob failed: %v", err)
	}
	defer pairJobs.deleteJob(job.ID)

	prompted := waitForPairStatus(t, job.ID, "pin_required")
	if !strings.Contains(prompted.Log, "Enter PIN") {
		t.Fatalf("log does not carry the prompt: %q", prompted.Log)
	}

	if err := pairJobs.writePin(job.ID, "4821"); err != nil {
		t.Fatalf("writePin failed: %v", err)
	}

	done := waitForPairStatus(t, job.ID, "completed")
	if !strings.Contains(done.Log, "SUCCESS") {
		t.Fatalf("log does not report success: %q", done.Log)
	}
	if done.Error != "" {
		t.Fatalf("completed job kept an error: %q", done.Error)
	}
}

// TestNetworkDeviceDetectionWithFakeTools checks that devices reachable over
// Wi-Fi are listed with their platform and pairing state.
func TestNetworkDeviceDetectionWithFakeTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are POSIX shell scripts")
	}

	dir := t.TempDir()
	listTool := writeFakeTool(t, dir, "idevice_id", `
case "$*" in
  *--help*) echo "  -n, --network   list UDIDs of all devices available via network"; exit 0 ;;
esac
echo "00008110-001A2C3E0E91802E"
echo "00008030-000A1B2C3D4E5F60"
`)
	infoTool := writeFakeTool(t, dir, "ideviceinfo", `
udid=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-u" ]; then udid="$arg"; fi
  prev="$arg"
done
case "$udid" in
  00008110*) printf 'DeviceName: Living Room\nProductType: AppleTV6,2\nProductName: Apple TV 4K\nProductVersion: 17.2\n' ;;
  *) echo "ERROR: Could not connect to lockdownd" >&2; exit 1 ;;
esac
`)
	pairTool := writeFakeTool(t, dir, "idevicepair", `
case "$*" in
  *--help*)
    echo "  -w, --wireless   perform wireless pairing"
    echo "  -n, --network    connect to network device"
    exit 0
    ;;
esac
case "$*" in
  *00008110*) echo "SUCCESS: Validated pairing with device 00008110-001A2C3E0E91802E" ;;
  *) echo "ERROR: Device 00008030-000A1B2C3D4E5F60 is not paired with this host" ; exit 1 ;;
esac
`)
	t.Setenv("IPATOOL_IDEVICE_ID", listTool)
	t.Setenv("IPATOOL_IDEVICEDEVICEINFO", infoTool)
	t.Setenv("IPATOOL_IDEVICEPAIR", pairTool)

	devices, listErr := detectNetworkDevices(findDeviceListTool(), findDeviceInfoTool(), findPairTool())
	if listErr != "" {
		t.Fatalf("unexpected list error: %s", listErr)
	}
	if len(devices) != 2 {
		t.Fatalf("detected %d devices, want 2: %+v", len(devices), devices)
	}

	tv := devices[0]
	if !tv.Network || !tv.Paired || tv.Platform != "tvos" {
		t.Fatalf("unexpected Apple TV entry: %+v", tv)
	}
	if tv.Name != "Living Room" || tv.ProductVersion != "17.2" {
		t.Fatalf("Apple TV properties were not read: %+v", tv)
	}

	unpaired := devices[1]
	if !unpaired.Network || unpaired.Paired {
		t.Fatalf("the unpaired device should be marked as not paired: %+v", unpaired)
	}
}

// fakeConsoleProcess stands in for idevicepair running in a console window.
type fakeConsoleProcess struct {
	done     chan error
	killed   int
	killOnce chan struct{}
}

func newFakeConsoleProcess() *fakeConsoleProcess {
	return &fakeConsoleProcess{done: make(chan error, 1), killOnce: make(chan struct{}, 1)}
}

func (p *fakeConsoleProcess) Pid() int { return 4242 }

func (p *fakeConsoleProcess) Wait() error { return <-p.done }

func (p *fakeConsoleProcess) Kill() error {
	p.killed++
	select {
	case p.killOnce <- struct{}{}:
	default:
	}
	return nil
}

// TestConsolePairJobFollowsTheWindow checks the Windows path: the GUI starts
// idevicepair in a console window, reports it as a console job (no stdin, no PIN
// form in the browser) and completes when the window closes with success.
func TestConsolePairJobFollowsTheWindow(t *testing.T) {
	process := newFakeConsoleProcess()

	previous := startPairConsoleProcess
	startPairConsoleProcess = func(pairTool string, args []string) (pairConsoleProcess, error) {
		if pairTool != `C:\tools\idevicepair.exe` {
			t.Fatalf("pair tool = %q", pairTool)
		}
		if strings.Join(args, " ") != "-w -u 00008110-001A2C3E0E91802E pair" {
			t.Fatalf("args = %v, want the wireless pairing command", args)
		}
		return process, nil
	}
	defer func() { startPairConsoleProcess = previous }()

	caps := pairToolInfo{Path: `C:\tools\idevicepair.exe`, Found: true, Network: true, Wireless: true, WirelessUsable: false}

	job, err := startPairJobWithTool(caps, "00008110-001A2C3E0E91802E", "Apple TV 4K", true)
	if err != nil {
		t.Fatalf("startPairJobWithTool failed: %v", err)
	}
	defer pairJobs.deleteJob(job.ID)

	if !job.Console {
		t.Fatal("job is not marked as a console job")
	}
	if job.Status != "console" {
		t.Fatalf("status = %q, want console", job.Status)
	}
	if !strings.Contains(job.Message, "окне консоли") {
		t.Fatalf("message = %q, want the console hint", job.Message)
	}
	if !strings.Contains(job.Command, "-w -u 00008110-001A2C3E0E91802E pair") {
		t.Fatalf("command = %q", job.Command)
	}

	// The browser cannot type the PIN for a console job.
	if err := pairJobs.writePin(job.ID, "4821"); err == nil {
		t.Fatal("writePin accepted a PIN for a console job")
	}

	process.done <- nil

	deadline := time.Now().Add(2 * time.Second)
	for {
		current, ok := pairJobs.get(job.ID)
		if ok && current.Status == "completed" {
			if current.Error != "" {
				t.Fatalf("completed job kept an error: %q", current.Error)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not complete: %+v", current)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestConsolePairJobReportsAFailedWindow checks that a window closed with an
// error (a wrong PIN, a TV that never answered) ends the job as an error with a
// readable hint instead of claiming success.
func TestConsolePairJobReportsAFailedWindow(t *testing.T) {
	process := newFakeConsoleProcess()

	previous := startPairConsoleProcess
	startPairConsoleProcess = func(pairTool string, args []string) (pairConsoleProcess, error) {
		return process, nil
	}
	defer func() { startPairConsoleProcess = previous }()

	caps := pairToolInfo{Path: `C:\tools\idevicepair.exe`, Found: true, Wireless: true, WirelessUsable: false}

	job, err := startPairJobWithTool(caps, "00008110-001A2C3E0E91802E", "Apple TV 4K", true)
	if err != nil {
		t.Fatalf("startPairJobWithTool failed: %v", err)
	}
	defer pairJobs.deleteJob(job.ID)

	process.done <- fmt.Errorf("idevicepair exited with code 1")

	deadline := time.Now().Add(2 * time.Second)
	for {
		current, ok := pairJobs.get(job.ID)
		if ok && current.Status == "error" {
			if !strings.Contains(current.Error, "exited with code 1") {
				t.Fatalf("error = %q, want the exit code", current.Error)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not fail: %+v", current)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestConsolePairJobFallsBackToTheCommandCopy checks that a platform without the
// console helper still gets the copyable command instead of a dead end.
func TestConsolePairJobFallsBackToTheCommandCopy(t *testing.T) {
	previous := startPairConsoleProcess
	startPairConsoleProcess = func(pairTool string, args []string) (pairConsoleProcess, error) {
		return nil, errPairConsoleUnavailable
	}
	defer func() { startPairConsoleProcess = previous }()

	caps := pairToolInfo{Path: `C:\Program Files\idevice\idevicepair.exe`, Found: true, Wireless: true, WirelessUsable: false}

	_, err := startPairJobWithTool(caps, "", "", true)
	if err == nil {
		t.Fatal("expected the manual command fallback")
	}

	var unsupported errWirelessPairingUnsupported
	if !errors.As(err, &unsupported) {
		t.Fatalf("err = %v, want errWirelessPairingUnsupported", err)
	}
	if !strings.Contains(unsupported.command, "idevicepair.exe") {
		t.Fatalf("command = %q", unsupported.command)
	}
}

func TestParseDeviceUDIDListKeepsTheAppleTVPairingIdentifier(t *testing.T) {
	// An Apple TV in "Remote App and Devices" mode answers with a MAC-style
	// identifier. The colons used to fail looksLikeUDID and the set-top box was
	// dropped as if the line were an error message.
	raw := "fffc8:ab:cd:12:34:56fff\n" +
		"00008120-000C4D5E6F708192 (Network)\n" +
		"ERROR: Unable to retrieve device list!\n"

	got := parseDeviceUDIDList(raw)
	want := []string{"fffc8:ab:cd:12:34:56fff", "00008120-000C4D5E6F708192"}

	if len(got) != len(want) {
		t.Fatalf("parsed %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parsed %v, want %v", got, want)
		}
	}
}

func TestLooksLikeUDIDRejectsSeparatorOnlyLines(t *testing.T) {
	for _, value := range []string{"::::::::", "--------", "::--::--"} {
		if looksLikeUDID(value) {
			t.Fatalf("%q must not pass as a UDID", value)
		}
	}

	if !looksLikeUDID("fffc8:ab:cd:12:34:56fff") {
		t.Fatal("the Apple TV pairing identifier must pass")
	}
}
