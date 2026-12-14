package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Wi-Fi (network) devices
//
// libimobiledevice reaches devices over the local network through usbmuxd, so
// the same tools work with the network transport (-n) instead of USB:
//
//	idevice_id -n                    list UDIDs available over the network
//	idevicepair -n -u UDID validate  check whether this host is already paired
//	idevicepair -w -u UDID pair      pair an Apple TV (PIN shown on the TV)
//	ideviceinstaller -n -u UDID ...  install/uninstall over Wi-Fi
//
// Apple TV has no USB port at all, so wireless pairing is the only way to reach
// it: the TV is switched into pairing mode (Settings > Remotes and Devices >
// Remote App and Devices), idevicepair prints "Enter PIN:" and waits for the
// code shown on the TV. Every later connection uses the network transport.

const (
	// Wireless pairing waits for a human: the Apple TV has to be put into pairing
	// mode and the PIN typed in, so the timeout is generous.
	wirelessPairTimeout = 10 * time.Minute
	networkPairTimeout  = 2 * time.Minute
	networkListTimeout  = 6 * time.Second
	networkInfoTimeout  = 4 * time.Second
	pairValidateTimeout = 4 * time.Second
	// A device that is listed by usbmuxd but asleep would otherwise stall the
	// whole device list, so probing stops after this budget and the remaining
	// entries are shown with their UDID only.
	networkProbeBudget = 12 * time.Second
	maxPairJobs        = 20

	pairPinPrompt = "Enter PIN"
)

// pairToolInfo reports what the bundled idevicepair can do. The switches are read
// from --help instead of being assumed, because wireless pairing is a build-time
// option and older drops may lack it.
type pairToolInfo struct {
	Path     string `json:"path,omitempty"`
	Found    bool   `json:"found"`
	Network  bool   `json:"network"`
	Wireless bool   `json:"wireless"`
	// WirelessUsable is false on Windows: idevicepair reads the PIN straight from
	// the console there (_getch), so a PIN typed into the browser cannot reach it
	// and pairing has to be started from a console window instead.
	WirelessUsable bool   `json:"wirelessUsable"`
	ManualCommand  string `json:"manualCommand,omitempty"`
}

var (
	toolCapabilityMu    sync.Mutex
	toolHelpCache       = map[string]string{}
	toolFlagCache       = map[string]bool{}
	pairToolInfoCacheMu sync.Mutex
	pairToolInfoCache   = map[string]pairToolInfo{}
)

// findPairTool looks for idevicepair next to the executable (tools/), in PATH and
// in the usual installation directories, mirroring the other device tools.
func findPairTool() string {
	if path := os.Getenv("IPATOOL_IDEVICEPAIR"); path != "" {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	if path := findToolInAppBundle("idevicepair"); path != "" {
		return path
	}

	for _, name := range []string{"idevicepair", "idevicepair.exe"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			return path
		}
	}

	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{
			`C:\Program Files\idevice\idevicepair.exe`,
			`C:\Program Files (x86)\idevice\idevicepair.exe`,
			`C:\Program Files\libimobiledevice\idevicepair.exe`,
			`C:\Program Files (x86)\libimobiledevice\idevicepair.exe`,
		}
	} else {
		candidates = []string{
			"/opt/homebrew/bin/idevicepair",
			"/usr/local/bin/idevicepair",
			"/opt/local/bin/idevicepair",
			"/usr/bin/idevicepair",
		}
	}

	for _, path := range candidates {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	return ""
}

// parsePairToolHelp reads the switches idevicepair advertises.
func parsePairToolHelp(output string) (network bool, wireless bool) {
	return strings.Contains(output, "--network"), strings.Contains(output, "--wireless")
}

// toolHelp returns the --help output of a tool (cached), or "" when the tool
// cannot be started.
func toolHelp(tool string) string {
	if tool == "" {
		return ""
	}

	toolCapabilityMu.Lock()
	defer toolCapabilityMu.Unlock()
	if cached, ok := toolHelpCache[tool]; ok {
		return cached
	}

	output, _ := runInstallCommand(5*time.Second, tool, "--help")
	toolHelpCache[tool] = output
	return output
}

// toolSupportsFlag reports whether a tool advertises a long option such as
// "--network". A missing tool always reports false.
func toolSupportsFlag(tool, flag string) bool {
	if tool == "" {
		return false
	}

	toolCapabilityMu.Lock()
	key := tool + "\x00" + flag
	if cached, ok := toolFlagCache[key]; ok {
		toolCapabilityMu.Unlock()
		return cached
	}
	toolCapabilityMu.Unlock()

	supported := strings.Contains(toolHelp(tool), flag)

	toolCapabilityMu.Lock()
	toolFlagCache[key] = supported
	toolCapabilityMu.Unlock()
	return supported
}

// pairToolCapabilities returns the capabilities of the bundled idevicepair.
func pairToolCapabilities() pairToolInfo {
	path := findPairTool()
	if path == "" {
		return pairToolInfo{}
	}

	pairToolInfoCacheMu.Lock()
	defer pairToolInfoCacheMu.Unlock()
	if cached, ok := pairToolInfoCache[path]; ok {
		return cached
	}

	network, wireless := parsePairToolHelp(toolHelp(path))
	info := pairToolInfo{
		Path:           path,
		Found:          true,
		Network:        network,
		Wireless:       wireless,
		WirelessUsable: wireless && runtime.GOOS != "windows",
	}
	if wireless && runtime.GOOS == "windows" {
		info.ManualCommand = manualPairCommand(path, "")
	}
	pairToolInfoCache[path] = info
	return info
}

// manualPairCommand is the command a Windows user runs in a console window to
// pair an Apple TV, because the PIN prompt there cannot be driven by the GUI.
func manualPairCommand(pairTool, udid string) string {
	quoted := pairTool
	if strings.Contains(quoted, " ") {
		quoted = `"` + quoted + `"`
	}
	if udid == "" {
		return fmt.Sprintf("%s -w pair", quoted)
	}
	return fmt.Sprintf("%s -w -u %s pair", quoted, udid)
}

// parseDeviceUDIDList turns the one-UDID-per-line output of idevice_id into a
// list, skipping blank lines and the ERROR/Trace lines the tool may prepend.
func parseDeviceUDIDList(raw string) []string {
	var udids []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" {
			continue
		}

		// "-l -n" appends the transport: "00008120-... (Network)". The UDID is the
		// first field, so split instead of dropping every line with a space.
		udid := strings.Fields(line)[0]

		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "error") || strings.HasPrefix(lower, "trace") ||
			strings.HasPrefix(lower, "usage") || !looksLikeUDID(udid) {
			continue
		}

		udids = append(udids, udid)
	}
	return udids
}

// looksLikeUDID accepts the forms idevice_id prints: 40 hex characters, 24 hex
// characters, the 25-character dashed variant, and the MAC-style identifier an
// Apple TV answers with while it sits in "Remote App and Devices" pairing mode
// ("fffc8:ab:cd:12:34:56fff"). That last form carries colons, and dropping it as
// an error line is what kept the set-top box out of the list. Anything without a
// run of identifier characters is still treated as an error line.
func looksLikeUDID(value string) bool {
	if len(value) < 8 {
		return false
	}

	hex := 0

	for _, r := range value {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
			hex++
		case r == '-' || r == ':':
		default:
			return false
		}
	}

	// A line of separators (":::::") is not a device.
	return hex >= 8
}

// networkListResult is the outcome of the "idevice_id -n" call that fills the
// Wi-Fi part of the device list.
type networkListResult struct {
	Tool   string
	Output string
	// Err holds the raw tool output when the call failed, empty on success.
	Err   string
	UDIDs []string
}

// networkDeviceUDIDs lists the UDIDs reachable over the network, together with
// the raw tool output when the call failed (used for the GUI hint).
func networkDeviceUDIDs(listTool string) ([]string, string) {
	result := probeNetworkDevices(listTool)
	return result.UDIDs, result.Err
}

// probeNetworkDevices asks idevice_id for the network devices. A bundled build
// without the network switch answers with a usage error instead of a list, so
// the next candidate on the host is tried before the GUI reports "nothing
// found" - that is the difference between "no device" and "this build cannot
// see network devices at all".
//
// An empty list is not the last word either: the host's own idevice_id (Homebrew
// keeps it in /opt/homebrew/bin) is usually newer than the one packed into the
// release, and a newer libimobiledevice is what finds an Apple TV advertising a
// protocol the bundled build never learned. So the next candidate gets the same
// question, and the first answer with a device wins.
func probeNetworkDevices(listTool string) networkListResult {
	candidates := networkListCandidates(listTool)
	if len(candidates) == 0 {
		return networkListResult{Err: "idevice_id was not found"}
	}

	var last networkListResult

	for _, tool := range candidates {
		raw, err := runInstallCommand(networkListTimeout, tool, "-n")
		result := networkListResult{
			Tool:   tool,
			Output: strings.TrimSpace(raw),
			UDIDs:  parseDeviceUDIDList(raw),
		}
		if err != nil {
			result.Err = result.Output
		}

		if result.Err == "" && len(result.UDIDs) > 0 {
			return result
		}

		// Keep the answer worth reporting: a tool that ran and found nothing
		// describes the host better than a tool that failed, so it replaces it.
		if last.Tool == "" || result.Err == "" {
			last = result
		}
	}

	return last
}

// maxNetworkListTools caps how many idevice_id builds the network list tries.
// Every candidate is a subprocess, and a host where nothing is on the air would
// otherwise wait out the timeout several times.
const maxNetworkListTools = 3

// networkListCandidates returns the idevice_id builds worth trying for the
// network list: the one the GUI picked first, then the other builds on the host.
func networkListCandidates(listTool string) []string {
	all := deviceListToolCandidates()
	if listTool != "" {
		all = append([]string{listTool}, all...)
	}

	candidates := []string{}
	seen := map[string]bool{}

	for _, tool := range all {
		if tool == "" || seen[tool] {
			continue
		}

		seen[tool] = true
		candidates = append(candidates, tool)
	}

	return limitNetworkListCandidates(candidates)
}

// limitNetworkListCandidates applies the cap without throwing away the host's
// own idevice_id: the bundled build comes first, and cutting the list at three
// used to drop the Homebrew one - the build most likely to understand a set-top
// box the bundle cannot see.
func limitNetworkListCandidates(candidates []string) []string {
	if len(candidates) <= maxNetworkListTools {
		return candidates
	}

	kept := candidates[:maxNetworkListTools-1]
	rest := candidates[maxNetworkListTools-1:]

	for _, tool := range rest {
		if isHomebrewDeviceListTool(tool) {
			return append(append([]string{}, kept...), tool)
		}
	}

	return append([]string{}, candidates[:maxNetworkListTools]...)
}

// isHomebrewDeviceListTool reports whether the path is the host's own install of
// idevice_id rather than the one packed into the release.
func isHomebrewDeviceListTool(path string) bool {
	for _, prefix := range []string{"/opt/homebrew/", "/usr/local/", "/opt/local/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}

	return false
}

// validateNetworkPairing reports whether this host is already paired with the
// given network device.
func validateNetworkPairing(pairTool, udid string) bool {
	if pairTool == "" || udid == "" {
		return false
	}
	out, err := runInstallCommand(pairValidateTimeout, pairTool, "-n", "-u", udid, "validate")
	if err != nil {
		return false
	}
	return strings.Contains(out, "SUCCESS")
}

// buildPairArgs returns the idevicepair arguments for the requested pairing mode.
// Wireless pairing (-w) is Apple TV only and implies the network transport, so -w
// and -n must never be combined.
func buildPairArgs(udid string, wireless bool) []string {
	args := []string{"-n"}
	if wireless {
		args = []string{"-w"}
	}
	if udid != "" {
		args = append(args, "-u", udid)
	}
	return append(args, "pair")
}

// buildInstallArgs returns the ideviceinstaller arguments for an install. Network
// installs add -n so the tool picks the device up over Wi-Fi instead of USB.
func buildInstallArgs(udid string, network bool, ipaPath string) []string {
	args := []string{}
	if network {
		args = append(args, "-n")
	}
	if udid != "" {
		args = append(args, "-u", udid)
	}
	return append(args, "install", ipaPath)
}

// isTruthyFormValue reads the boolean-ish form fields the GUI sends ("1", "true").
func isTruthyFormValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// installDevicePlatform reports "tvos" for Apple TV hardware and "ios" otherwise.
// classicSetTopBoxUDID reports whether the identifier is the one an Apple TV
// answers with while it sits in the classic "Remote App and Devices" pairing
// mode: "fffc8:ab:cd:12:34:56fff". No phone or tablet prints colons, and a
// set-top box on tvOS 26.4+ keeps advertising this form even though the classic
// pairing it belongs to no longer completes.
func classicSetTopBoxUDID(udid string) bool {
	return strings.Contains(udid, ":")
}

func installDevicePlatform(productType, productName string) string {
	product := strings.ToLower(strings.TrimSpace(productType))
	name := strings.ToLower(strings.TrimSpace(productName))
	if strings.HasPrefix(product, "appletv") || strings.Contains(name, "apple tv") {
		return "tvos"
	}
	return "ios"
}

// pairJob tracks an asynchronous pairing with a network device.
type pairJob struct {
	ID         string `json:"id"`
	UDID       string `json:"udid"`
	DeviceName string `json:"deviceName,omitempty"`
	Wireless   bool   `json:"wireless"`
	// Console marks a Windows job whose PIN is typed into a console window: the
	// browser cannot feed idevicepair there, so the GUI only follows the window.
	Console bool   `json:"console,omitempty"`
	Command string `json:"command,omitempty"`
	Status  string `json:"status"` // "pairing", "pin_required", "console", "completed", "error", "cancelled"
	Message string `json:"message,omitempty"`
	Log     string `json:"log,omitempty"`
	Error   string `json:"error,omitempty"`
	// Everything the dialog says is sent twice: as the Russian sentence above,
	// and as a locale key, which is what the page translates. A device failure
	// adds the code and the protocol name behind it, and - for the classic Apple
	// TV dialog - the key of the sentence that names the route that works.
	MessageKey     string `json:"messageKey,omitempty"`
	ErrorKey       string `json:"errorKey,omitempty"`
	ErrorCode      int    `json:"errorCode,omitempty"`
	ErrorName      string `json:"errorName,omitempty"`
	ErrorAdviceKey string `json:"errorAdviceKey,omitempty"`
	ErrorParam     string `json:"errorParam,omitempty"`
	CreatedAt      int64  `json:"createdAt"`

	stdin  io.WriteCloser
	cancel context.CancelFunc
}

type pairJobTracker struct {
	sync.RWMutex
	jobs  map[string]*pairJob
	order []string
}

var pairJobs = &pairJobTracker{jobs: make(map[string]*pairJob)}

func (t *pairJobTracker) add(job *pairJob) {
	t.Lock()
	defer t.Unlock()
	t.jobs[job.ID] = job
	t.order = append(t.order, job.ID)

	for len(t.order) > maxPairJobs {
		oldest := t.order[0]
		t.order = t.order[1:]
		if existing, ok := t.jobs[oldest]; ok {
			if existing.cancel != nil {
				existing.cancel()
			}
			delete(t.jobs, oldest)
		}
	}
}

// get returns a copy so callers never read fields a running job updates.
func (t *pairJobTracker) get(id string) (pairJob, bool) {
	t.RLock()
	defer t.RUnlock()
	job, ok := t.jobs[id]
	if !ok {
		return pairJob{}, false
	}
	return *job, true
}

// deleteJob drops a job from the tracker (used by the tests).
func (t *pairJobTracker) deleteJob(id string) {
	t.Lock()
	defer t.Unlock()
	delete(t.jobs, id)
	for i, existing := range t.order {
		if existing == id {
			t.order = append(t.order[:i], t.order[i+1:]...)
			return
		}
	}
}

func (t *pairJobTracker) update(id string, fn func(*pairJob)) {
	t.Lock()
	defer t.Unlock()
	if job, ok := t.jobs[id]; ok {
		fn(job)
	}
}

// writePin feeds the PIN displayed on the device to the running idevicepair.
func (t *pairJobTracker) writePin(id, pin string) error {
	t.Lock()
	defer t.Unlock()

	job, ok := t.jobs[id]
	if !ok {
		return newPairPinError(pairErrNoJobKey, "")
	}
	if job.stdin == nil {
		return newPairPinError(pairErrNoPINInputKey, "")
	}
	if _, err := job.stdin.Write([]byte(pin + "\n")); err != nil {
		return newPairPinError(pairErrPINSendKey, err.Error())
	}
	job.setMessage(pairMsgPINSentKey)
	return nil
}

// cancel stops a running pairing.
func (t *pairJobTracker) cancel(id string) bool {
	t.Lock()
	defer t.Unlock()

	job, ok := t.jobs[id]
	if !ok || job.cancel == nil {
		return false
	}
	job.cancel()
	return true
}

// pairLogWriter copies command output into the job and switches the job to
// "pin_required" as soon as idevicepair asks for the PIN. The prompt arrives on
// stdout and may be split across writes, so the whole buffer is inspected.
type pairLogWriter struct {
	jobID     string
	mu        sync.Mutex
	buf       strings.Builder
	sawPrompt bool
}

func (w *pairLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Write(p)
	log := w.buf.String()
	prompt := false
	if !w.sawPrompt && strings.Contains(log, pairPinPrompt) {
		w.sawPrompt = true
		prompt = true
	}
	w.mu.Unlock()

	lastLine := lastLogLine(log)
	pairJobs.update(w.jobID, func(j *pairJob) {
		j.Log = log
		if prompt && j.Status == "pairing" {
			j.Status = "pin_required"
			j.setMessage(pairMsgEnterPINKey)
		}
		if lastLine != "" && j.Status == "pairing" {
			j.Message = lastLine
		}
	})
	return len(p), nil
}

func (w *pairLogWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// lastLogLine returns the last non-empty line of the accumulated output.
func lastLogLine(log string) string {
	lines := strings.Split(log, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			return line
		}
	}
	return ""
}

// summarizePairError turns idevicepair output into a single readable line.
func summarizePairError(log string, runErr error) string {
	return summarizePairErrorFor(log, runErr, false)
}

// summarizePairErrorFor is summarizePairError with the pairing route at hand:
// wireless is the classic Apple TV dialog, the one that runs to the end and then
// stops on a code whose way out is known.
func summarizePairErrorFor(log string, runErr error, wireless bool) string {
	return describePairError(log, runErr, wireless).Text
}

// errWirelessPairingUnsupported is returned when wireless pairing is requested on
// a platform where the PIN cannot be typed in from the browser.
type errWirelessPairingUnsupported struct {
	command string
}

func (e errWirelessPairingUnsupported) Error() string {
	return "wireless pairing has to be started from a console on this platform"
}

// startPairJob launches idevicepair and keeps its stdin open for the PIN.
func startPairJob(udid, deviceName string, wireless bool) (*pairJob, error) {
	caps := pairToolCapabilities()
	if !caps.Found {
		return nil, errors.New("idevicepair was not found")
	}

	return startPairJobWithTool(caps, udid, deviceName, wireless)
}

// startPairJobWithTool runs the pairing with the capabilities that were already
// probed, so the tests can exercise both the browser flow and the console flow
// without a tool on the host.
func startPairJobWithTool(caps pairToolInfo, udid, deviceName string, wireless bool) (*pairJob, error) {
	if wireless && !caps.WirelessUsable {
		job, err := startConsolePairJob(caps, udid, deviceName)
		if err == nil {
			return job, nil
		}

		// A console could not be opened (or this is not Windows): the modal then
		// shows the command to run by hand.
		return nil, errWirelessPairingUnsupported{command: manualPairCommand(caps.Path, udid)}
	}

	timeout := networkPairTimeout
	if wireless {
		timeout = wirelessPairTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)

	cmd := exec.CommandContext(ctx, caps.Path, buildPairArgs(udid, wireless)...)
	cmd.Env = append(os.Environ(), toolEnv()...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to open the pairing input: %w", err)
	}

	writer := &pairLogWriter{}
	cmd.Stdout = writer
	cmd.Stderr = writer

	job := &pairJob{
		ID:         uniqueID("pair_"),
		UDID:       udid,
		DeviceName: deviceName,
		Wireless:   wireless,
		Status:     "pairing",
		CreatedAt:  time.Now().Unix(),
		stdin:      stdin,
		cancel:     cancel,
	}
	job.setMessage(pairMsgWaitingDeviceKey)
	writer.jobID = job.ID
	pairJobs.add(job)

	go func() {
		defer cancel()

		runErr := cmd.Run()
		_ = stdin.Close()
		log := writer.String()

		paired := false

		pairJobs.update(job.ID, func(j *pairJob) {
			j.stdin = nil
			j.cancel = nil
			j.Log = log
			switch {
			case strings.Contains(log, "SUCCESS"):
				j.Status = "completed"
				j.clearError()
				j.setMessage(pairMsgSuccessKey)
			case runErr == nil:
				j.Status = "completed"
				j.clearError()
				j.setMessage(pairMsgSuccessKey)
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				j.Status = "error"
				j.setError(pairErrTimeoutKey, "")
			case errors.Is(ctx.Err(), context.Canceled):
				j.Status = "cancelled"
				j.setMessage(pairMsgCancelledKey)
			default:
				failure := describePairError(log, runErr, wireless)
				j.Status = "error"
				j.Error = failure.Text
				j.ErrorKey = failure.Key
				j.ErrorCode = failure.Code
				j.ErrorName = failure.Name
				j.ErrorAdviceKey = failure.AdviceKey
			}

			paired = j.Status == "completed"
		})

		// A new pairing record is exactly what netmuxd needs to recognise the
		// phone over the network, and it reads them when it starts. The restart
		// waits for a port, so it runs outside the job lock.
		if paired {
			restartNetmuxdAfterPairing()
		}
	}()

	return job, nil
}

// startConsolePairJob runs idevicepair in a console window. On Windows the PIN
// prompt is read with getch(), which only sees keystrokes from a real console, so
// a pipe is useless there and the window is the working equivalent of running the
// command by hand - with the process followed by the GUI.
func startConsolePairJob(caps pairToolInfo, udid, deviceName string) (*pairJob, error) {
	args := buildPairArgs(udid, true)
	process, err := startPairConsoleProcess(caps.Path, args)
	if err != nil {
		return nil, err
	}

	job := &pairJob{
		ID:         uniqueID("pair_"),
		UDID:       udid,
		DeviceName: deviceName,
		Wireless:   true,
		Console:    true,
		Command:    manualPairCommand(caps.Path, udid),
		Status:     "console",
		CreatedAt:  time.Now().Unix(),
		cancel:     func() { _ = process.Kill() },
	}
	job.setMessage(pairMsgConsolePINKey)
	pairJobs.add(job)

	go func() {
		runErr := process.Wait()

		pairJobs.update(job.ID, func(j *pairJob) {
			j.cancel = nil
			switch {
			case runErr == nil:
				j.Status = "completed"
				j.clearError()
				j.setMessage(pairMsgSuccessKey)
			case errors.Is(runErr, errPairConsoleStopped):
				j.Status = "cancelled"
				j.setMessage(pairMsgCancelledKey)
			default:
				j.Status = "error"
				j.setError(pairErrConsoleClosedKey, runErr.Error())
			}
		})

		if runErr == nil {
			restartNetmuxdAfterPairing()
		}
	}()

	return job, nil
}

// installNetworkSupport is the diagnostics block returned by
// /api/install/devices so the GUI can explain what is missing instead of only
// failing on install.
type installNetworkSupport struct {
	PairTool         pairToolInfo `json:"pairTool"`
	ListSupported    bool         `json:"listSupported"`
	InstallSupported bool         `json:"installSupported"`
	WirelessPairing  bool         `json:"wirelessPairing"`
	ManualCommand    string       `json:"manualCommand,omitempty"`
	ListError        string       `json:"listError,omitempty"`
}

// networkSupportTools probes the network capabilities of the bundled tools.
func networkSupportTools(listError string) installNetworkSupport {
	caps := pairToolCapabilities()

	return installNetworkSupport{
		PairTool:         caps,
		ListSupported:    toolSupportsFlag(findDeviceListTool(), "--network"),
		InstallSupported: toolSupportsFlag(findInstallTool(), "--network"),
		WirelessPairing:  caps.WirelessUsable,
		ManualCommand:    caps.ManualCommand,
		ListError:        listError,
	}
}

// detectNetworkDevices lists the devices reachable over Wi-Fi and enriches them
// the same way the USB list is enriched. A sleeping device answers nothing, so the
// per-device probes run in parallel under a shared time budget.
func detectNetworkDevices(listTool, infoTool, pairTool string) ([]installDevice, string) {
	udids, listErr := networkDeviceUDIDs(listTool)

	devices := make([]installDevice, 0, len(udids))
	deadline := time.Now().Add(networkProbeBudget)

	for _, udid := range udids {
		device := installDevice{UDID: udid, Network: true, Platform: "ios"}

		if time.Now().Before(deadline) {
			var (
				wg     sync.WaitGroup
				info   map[string]string
				paired bool
			)
			wg.Add(2)
			go func(udid string) {
				defer wg.Done()
				paired = validateNetworkPairing(pairTool, udid)
			}(udid)
			go func(udid string) {
				defer wg.Done()
				if infoTool != "" {
					info = readNetworkDeviceInfo(infoTool, udid)
				}
			}(udid)
			wg.Wait()

			device.Paired = paired
			if info == nil && classicSetTopBoxUDID(udid) {
				// tvOS 26.4+ refuses the classic pairing this identifier belongs to,
				// so it answers nothing; naming it keeps the card honest instead of
				// showing an unknown device with a MAC address for a name.
				device.Platform = "tvos"
				device.ModelName = "Apple TV"
			}

			if info != nil {
				device.Name = firstNonEmpty(info["DeviceName"], info["ProductName"], info["MarketingName"])
				device.ProductType = info["ProductType"]
				device.ProductName = info["ProductName"]
				device.ProductVersion = info["ProductVersion"]
				device.SerialNumber = info["SerialNumber"]
				device.ModelName = deviceModelName(info["ProductType"], info["ProductName"], device.Name)
				device.Platform = installDevicePlatform(device.ProductType, device.ProductName)
				applyBatteryInfo(&device, info)
			}
		}

		devices = append(devices, device)
	}

	return devices, listErr
}

// readNetworkDeviceInfo reads the device properties over the network transport.
// An unpaired or sleeping device answers nothing, so an empty map is a normal
// result; ideviceinfo prints every key at once, so one call is enough.
func readNetworkDeviceInfo(tool, udid string) map[string]string {
	info := make(map[string]string)

	raw, _ := runInstallCommand(networkInfoTimeout, tool, "-n", "-u", udid)
	mergeKeyValueLines(info, raw)

	// The same run over Wi-Fi: the charge and the charger explain why a phone
	// keeps dropping off the network, so the card can show them.
	if info["BatteryCurrentCapacity"] == "" {
		if battery, err := runInstallCommand(networkInfoTimeout, tool, "-n", "-u", udid, "-q", batteryDomain); err == nil {
			mergeKeyValueLines(info, battery)
		}
	}

	return info
}

// handleAPIInstallPair starts pairing with a network device.
func handleAPIInstallPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		UDID       string `json:"udid"`
		DeviceName string `json:"deviceName"`
		Wireless   bool   `json:"wireless"`
		// CoreDevice marks an Apple TV that Xcode pairs over RemotePairing. Such
		// a box has no lockdown record, so idevicepair cannot pair it at all.
		CoreDevice bool `json:"coreDevice"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, fmt.Sprintf("invalid request body: %v", err))
		return
	}

	req.UDID = strings.TrimSpace(req.UDID)
	if req.UDID == "" {
		jsonError(w, http.StatusBadRequest, "device UDID is required")
		return
	}

	var job *pairJob
	var err error
	if req.CoreDevice {
		// The identifier, not the UDID: "manage pair" answers "Paired with
		// device" for a UDID without asking for a PIN and leaves a record the box
		// does not honour.
		target, targetErr := pairingTarget(req.UDID, strings.TrimSpace(req.DeviceName))
		if targetErr != nil {
			jsonResponse(w, http.StatusConflict, map[string]interface{}{
				"success":    false,
				"message":    pairText(pairErrCoreDevicePairingModeKey, ""),
				"messageKey": pairErrCoreDevicePairingModeKey,
			})
			return
		}

		job, err = startCoreDevicePairJob(target.Identifier, firstNonEmpty(target.Name, strings.TrimSpace(req.DeviceName)))
	} else {
		job, err = startPairJob(req.UDID, strings.TrimSpace(req.DeviceName), req.Wireless)
	}
	if err != nil {
		var unsupported errWirelessPairingUnsupported
		if errors.As(err, &unsupported) {
			jsonResponse(w, http.StatusConflict, map[string]interface{}{
				"success":       false,
				"message":       pairText(pairErrManualConsoleKey, ""),
				"messageKey":    pairErrManualConsoleKey,
				"manualCommand": unsupported.command,
			})
			return
		}
		jsonError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"jobId":   job.ID,
	})
}

// handleAPIInstallPairPin forwards the PIN shown on the device to idevicepair.
func handleAPIInstallPairPin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		JobID string `json:"jobId"`
		PIN   string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, fmt.Sprintf("invalid request body: %v", err))
		return
	}

	// Keep only the digits a pairing PIN can contain.
	var cleaned strings.Builder
	for _, ch := range req.PIN {
		if ch >= '0' && ch <= '9' {
			cleaned.WriteRune(ch)
		}
	}
	if cleaned.Len() == 0 {
		jsonError(w, http.StatusBadRequest, "PIN must contain digits")
		return
	}

	if err := pairJobs.writePin(strings.TrimSpace(req.JobID), cleaned.String()); err != nil {
		payload := map[string]interface{}{"success": false, "message": err.Error()}

		// The page shows the sentence by its key; the text stays for anything
		// reading the API on its own.
		var pinErr pairPinError
		if errors.As(err, &pinErr) {
			payload["messageKey"] = pinErr.Key
			payload["messageParam"] = pinErr.Param
		}

		jsonResponse(w, http.StatusConflict, payload)
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{"success": true})
}

// handleAPIInstallPairStatus reports the state of a pairing job.
func handleAPIInstallPairStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jobID := strings.TrimSpace(r.URL.Query().Get("jobId"))
	if jobID == "" {
		jsonError(w, http.StatusBadRequest, "jobId is required")
		return
	}

	job, ok := pairJobs.get(jobID)
	if !ok {
		jsonError(w, http.StatusNotFound, "pairing job not found")
		return
	}

	jsonResponse(w, http.StatusOK, job)
}

// handleAPIInstallPairCancel stops a running pairing.
func handleAPIInstallPairCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		JobID string `json:"jobId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, fmt.Sprintf("invalid request body: %v", err))
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"stopped": pairJobs.cancel(strings.TrimSpace(req.JobID)),
	})
}
