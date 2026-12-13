package cmd

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Apple's Apple Mobile Device Service only hands the classic _apple-mobdev2._tcp
// advertisements to tools; iPhones on newer iOS publish a "-supportsRP-<n>" form
// with identifier/authTag TXT records that AMDS ignores. netmuxd is a small
// usbmuxd reimplementation that discovers those devices itself and serves them on
// its own port, so the tools reach them at all.
//
// It runs in shim mode: netmuxd listens on netmuxdPort and forwards everything
// (USB devices included) to Apple's service on usbmuxdPort, so nothing on the
// system is replaced and iTunes keeps working. Only the tool processes this GUI
// spawns get USBMUXD_SOCKET_ADDRESS pointing at the shim.
const (
	netmuxdPort     = 27016
	netmuxdUpstream = "127.0.0.1:27015"
	// netmuxdPortEnv is read by libusbmuxd; it accepts "host:port" and
	// "UNIX:/path" forms.
	netmuxdPortEnv = "USBMUXD_SOCKET_ADDRESS"
	// netmuxdDisableEnv keeps the shim down for anyone who does not want it.
	netmuxdDisableEnv = "IPATOOL_NO_NETMUXD"
)

// netmuxdStatus is what the diagnostics panel shows and what the buttons act on.
type netmuxdStatus struct {
	Available bool   `json:"available"`
	Running   bool   `json:"running"`
	Port      int    `json:"port"`
	Tool      string `json:"tool,omitempty"`
	Log       string `json:"log,omitempty"`
	// Devices lists the UDIDs netmuxd recognised. A phone that advertises itself
	// but never lands here has no pairing record on this PC, so no tool can reach
	// it — the diagnostics say so instead of leaving the user with a shorter list.
	Devices []string `json:"devices,omitempty"`
	// Service says the macOS LaunchDaemon is installed, so the shim lives
	// outside this window and starts with the system.
	Service bool `json:"service,omitempty"`
	// ReasonKey names a translated explanation for a failure the raw log alone
	// does not explain: on macOS 26 the shim panics on the pairing store and the
	// user would otherwise read a Rust backtrace and try harder.
	ReasonKey string `json:"reasonKey,omitempty"`
	Error     string `json:"error,omitempty"`
}

var (
	// netmuxdMu guards the child handle and its log; netmuxdOpMu serialises
	// starting and stopping, which touch the same port.
	netmuxdMu     sync.Mutex
	netmuxdOpMu   sync.Mutex
	netmuxdCmd    *exec.Cmd
	netmuxdOutput *cappedBuffer
)

// cappedBuffer keeps the tail of a process log: long sessions must not grow
// without a bound, and only the last lines are shown anyway.
type cappedBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

func newCappedBuffer(max int) *cappedBuffer {
	return &cappedBuffer{max: max}
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = b.data[len(b.data)-b.max:]
	}

	return len(p), nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return strings.TrimSpace(string(b.data))
}

// findNetmuxdTool looks for the bundled daemon next to the app or on PATH.
func findNetmuxdTool() string {
	if path := os.Getenv("IPATOOL_NETMUXD"); path != "" {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	if path := findToolInAppBundle("netmuxd"); path != "" {
		return path
	}

	for _, name := range []string{"netmuxd", "netmuxd.exe"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			return path
		}
	}

	return ""
}

// netmuxdListening reports whether something answers on the shim port. This is
// the only reliable signal: a crashed child leaves no process handle behind, and
// a daemon started by hand must be recognised too.
func netmuxdListening() bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", netmuxdPort), 700*time.Millisecond)
	if err != nil {
		return false
	}

	_ = conn.Close()

	return true
}

// netmuxdStatusNow builds the status without starting or stopping anything.
func netmuxdStatusNow() netmuxdStatus {
	tool := findNetmuxdTool()

	installed := netmuxdServiceInstalled()

	status := netmuxdStatus{
		Available: tool != "" || installed,
		Running:   netmuxdListening(),
		Port:      netmuxdPort,
		Tool:      tool,
		Service:   installed,
	}

	netmuxdMu.Lock()
	if netmuxdOutput != nil {
		status.Log = tailLines(netmuxdOutput.String(), 8)
		status.Devices = netmuxdDevices(netmuxdOutput.String())
	}
	netmuxdMu.Unlock()

	// A daemon started by launchd writes its own log; the in-memory buffer of
	// this process stays empty for it.
	if installed && status.Log == "" {
		if log := netmuxdServiceLogTail(8); log != "" {
			status.Log = log
			status.Devices = netmuxdDevices(log)
		}
	}

	if netmuxdPairingStoreUnreadable(status.Log) {
		status.ReasonKey = "netmuxd_reason_plist_unreadable"
	}

	return status
}

// netmuxdPairingStoreUnreadable recognises the macOS failure that no permission
// fix repairs: the shim panics while opening the system pairing records, because
// macOS protects that store from everything outside its own framework. Detecting
// it turns a Rust backtrace into a sentence, and stops the panel from offering a
// button that can only produce the same panic again.
func netmuxdPairingStoreUnreadable(log string) bool {
	return strings.Contains(log, "Plist storage is unreadable")
}

// netmuxdDevices returns the UDIDs from the daemon's "Adding network device
// <udid>" lines, in the order they were added and without duplicates.
func netmuxdDevices(log string) []string {
	var devices []string

	seen := map[string]bool{}

	for _, line := range strings.Split(log, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] != "Adding" || fields[1] != "network" || fields[2] != "device" {
			continue
		}

		udid := strings.TrimSpace(fields[3])
		if udid == "" || seen[udid] {
			continue
		}

		seen[udid] = true

		devices = append(devices, udid)
	}

	return devices
}

// tailLines returns the last n lines of a log.
func tailLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}

	return strings.Join(lines[len(lines)-n:], "\n")
}

// startNetmuxd launches the shim. An already running daemon is left alone: it may
// have been started by the user with different options.
func startNetmuxd() netmuxdStatus {
	netmuxdOpMu.Lock()
	defer netmuxdOpMu.Unlock()

	if netmuxdListening() {
		return netmuxdStatusNow()
	}

	tool := findNetmuxdTool()
	if tool == "" {
		status := netmuxdStatusNow()
		status.Error = "netmuxd was not found"

		return status
	}

	// macOS: the shim needs the pairing records, so it runs as root under
	// launchd instead of as a child of this window.
	if runtime.GOOS == "darwin" {
		status := netmuxdStatusNow()
		if err := installNetmuxdService(tool); err != nil {
			status.Error = err.Error()

			return status
		}

		return netmuxdStatusNow()
	}

	output := newCappedBuffer(16 * 1024)

	cmd := exec.Command(tool,
		"--upstream-usbmuxd", netmuxdUpstream,
		"-p", fmt.Sprintf("%d", netmuxdPort),
		"--disable-usb",
	)
	cmd.Stdout = output
	cmd.Stderr = output
	// A daemon outliving the GUI would keep the port busy for the next start.
	cmd.WaitDelay = 3 * time.Second

	if err := cmd.Start(); err != nil {
		status := netmuxdStatusNow()
		status.Error = err.Error()

		return status
	}

	netmuxdMu.Lock()
	netmuxdCmd = cmd
	netmuxdOutput = output
	netmuxdMu.Unlock()

	// Reap the child when it dies so the status does not keep a zombie handle.
	go func(running *exec.Cmd) {
		_ = running.Wait()
	}(cmd)

	// Give it a moment to bind the port: the tools would otherwise talk to a
	// closed socket.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if netmuxdListening() {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	status := netmuxdStatusNow()
	if !status.Running {
		status.Error = "netmuxd did not start listening"
		if log := output.String(); log != "" {
			status.Error += ": " + tailLines(log, 3)
		}
	}

	return status
}

// stopNetmuxd stops the daemon started by this GUI. A daemon started elsewhere is
// reported as still running instead of being killed blindly.
func stopNetmuxd() netmuxdStatus {
	netmuxdOpMu.Lock()
	defer netmuxdOpMu.Unlock()

	if runtime.GOOS == "darwin" && netmuxdServiceInstalled() {
		if err := removeNetmuxdService(); err != nil {
			status := netmuxdStatusNow()
			status.Error = err.Error()

			return status
		}

		return netmuxdStatusNow()
	}

	running := netmuxdTakeCmd()
	if running != nil && running.Process != nil {
		killNetmuxdProcess(running)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !netmuxdListening() {
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	status := netmuxdStatusNow()
	if status.Running && running == nil {
		status.Error = "netmuxd was started outside this window"
	}

	return status
}

// toolEnv is the extra environment for tool processes: while the shim is up every
// call goes through it, otherwise the tools keep talking to Apple's service.
func toolEnv() []string {
	if !netmuxdListening() {
		return nil
	}

	return []string{fmt.Sprintf("%s=127.0.0.1:%d", netmuxdPortEnv, netmuxdPort)}
}

// handleAPINetmuxdStart starts the shim.
func handleAPINetmuxdStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, startNetmuxd())
}

// handleAPINetmuxdStop stops the shim.
func handleAPINetmuxdStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, stopNetmuxd())
}

// netmuxdTakeCmd hands the child handle over and forgets it, so a second stop
// does not try to kill a pid that may have been reused.
func netmuxdTakeCmd() *exec.Cmd {
	netmuxdMu.Lock()
	defer netmuxdMu.Unlock()

	running := netmuxdCmd
	netmuxdCmd = nil

	return running
}

// killNetmuxdProcess stops the shim we started. A daemon started elsewhere has no
// handle here and is left alone.
func killNetmuxdProcess(running *exec.Cmd) {
	if runtime.GOOS == "windows" {
		// Kill the whole tree: a shim may spawn helpers.
		_ = exec.Command("taskkill", "/pid", fmt.Sprintf("%d", running.Process.Pid), "/T", "/F").Run()

		return
	}

	_ = running.Process.Kill()
}

// startNetmuxdOnLaunch brings the shim up together with the GUI. It is what
// makes a phone on recent iOS reachable at all, and a user who first has to find
// a button for it simply sees a short device list and no reason for it.
func startNetmuxdOnLaunch() {
	if os.Getenv(netmuxdDisableEnv) != "" {
		return
	}

	// macOS keeps the shim in a LaunchDaemon: it starts with the system, and
	// starting it from here would only ask for a password again on every launch.
	if runtime.GOOS == "darwin" {
		return
	}

	if findNetmuxdTool() == "" || netmuxdListening() {
		return
	}

	// Binding a port and waiting for it must not hold up the window.
	go startNetmuxd()
}

// restartNetmuxdAfterPairing makes a freshly paired phone visible: netmuxd reads
// the pairing records to turn an advertisement into a UDID, and a daemon that is
// already running may have cached the set from before the phone was trusted.
func restartNetmuxdAfterPairing() {
	// Restarting the macOS daemon needs root; the pairing flow runs as the user,
	// so the shim there re-reads records on its own schedule instead.
	if runtime.GOOS == "darwin" {
		return
	}

	netmuxdMu.Lock()
	running := netmuxdCmd != nil
	netmuxdMu.Unlock()

	if !running {
		return
	}

	stopNetmuxd()
	startNetmuxd()
}

// stopNetmuxdOnExit makes sure no daemon is left behind when the GUI closes.
func stopNetmuxdOnExit() {
	// The macOS daemon must outlive the window: it is what makes phones reachable
	// before the GUI is even open.
	if runtime.GOOS == "darwin" {
		return
	}

	netmuxdOpMu.Lock()
	defer netmuxdOpMu.Unlock()

	if running := netmuxdTakeCmd(); running != nil && running.Process != nil {
		killNetmuxdProcess(running)
	}
}
