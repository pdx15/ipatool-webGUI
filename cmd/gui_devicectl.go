package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Xcode's CoreDevice client ("devicectl") is the only third-party route to an
// Apple TV on tvOS 26 and later. The set-top box pairs through RemotePairing,
// whose records live in the centre of /var/db/lockdown/RemotePairing - a
// directory macOS protects from every process that does not carry Apple's own
// entitlements. libimobiledevice reads that directory, so on a current Mac it
// reports no Apple TV at all, and netmuxd dies on the same read.
//
// devicectl does carry those entitlements, which is why installing through it
// works on a machine where ideviceinstaller sees nothing. The GUI therefore asks
// devicectl for the set-top boxes on the network and, when one is picked, hands
// the installation to it instead of to ideviceinstaller. iPhones and iPads keep
// their existing path: devicectl can see them too, but the mux already lists
// them and two entries per phone would be worse than none.
//
// The pairing side is not ours to install: remoted, the Remote Service Discovery
// daemon every macOS runs from boot, is what discovers the set-top box, and
// devicectl only talks to it. On current macOS devicectl is a system tool, so a
// Mac without Xcode can still pair and install; older systems keep it inside
// Xcode, which is why the candidates below cover both.
const (
	devicectlListTimeout    = 25 * time.Second
	devicectlInstallTimeout = 15 * time.Minute
	devicectlDeveloperEnv   = "DEVELOPER_DIR"
	devicectlXcodeDeveloper = "/Applications/Xcode.app/Contents/Developer"
	// devicectlOverrideEnv points the GUI at a different devicectl, for a host
	// with Xcode somewhere unusual and for the tests.
	devicectlOverrideEnv = "IPATOOL_DEVICECTL"
	// devicectlCacheTTL keeps one device list from calling devicectl dozens of
	// times while a single page refresh is in flight.
	devicectlCacheTTL = 3 * time.Second
)

var (
	errDevicectlUnsupported = errors.New("devicectl is only available on macOS")
	errDevicectlMissing     = errors.New("devicectl was not found on this Mac")
)

// devicectlTool is the argv prefix that runs devicectl plus the environment it
// needs. The prefix is a slice because "xcrun devicectl" is two words.
type devicectlTool struct {
	Prefix []string
	Env    []string
}

// CommandLine is the prefix as one line, for tool lists and error messages.
func (t devicectlTool) CommandLine() string {
	return strings.Join(t.Prefix, " ")
}

// devicectlToolCandidates lists every devicectl this host can use, best first:
// an explicit override, the xcrun shim (which honours xcode-select), then the
// binary inside a stock Xcode installation.
func devicectlToolCandidates() []devicectlTool {
	candidates := []devicectlTool{}

	add := func(tool devicectlTool) {
		if len(tool.Prefix) == 0 {
			return
		}

		for _, seen := range candidates {
			if seen.CommandLine() == tool.CommandLine() {
				return
			}
		}

		candidates = append(candidates, tool)
	}

	if override := strings.TrimSpace(os.Getenv(devicectlOverrideEnv)); override != "" {
		add(devicectlTool{
			Prefix: []string{override},
			Env:    []string{devicectlDeveloperEnv + "=" + devicectlXcodeDeveloper},
		})
	}

	if runtime.GOOS != "darwin" {
		return candidates
	}

	// Newer macOS ships CoreDevice itself, so devicectl is a system tool and no
	// Xcode is needed. Older systems only have it inside Xcode, hence the list.
	for _, system := range []string{
		"/usr/bin/devicectl",
		"/Library/Developer/PrivateFrameworks/CoreDevice.framework/Versions/A/Resources/bin/devicectl",
	} {
		if fi, err := os.Stat(system); err == nil && !fi.IsDir() {
			add(devicectlTool{Prefix: []string{system}})
		}
	}

	if path, err := exec.LookPath("xcrun"); err == nil && path != "" {
		add(devicectlTool{Prefix: []string{path, "devicectl"}})
	}

	direct := filepath.Join(devicectlXcodeDeveloper, "usr", "bin", "devicectl")
	if fi, err := os.Stat(direct); err == nil && !fi.IsDir() {
		add(devicectlTool{
			Prefix: []string{direct},
			Env:    []string{devicectlDeveloperEnv + "=" + devicectlXcodeDeveloper},
		})
	}

	return candidates
}

// runDevicectl runs one devicectl command and returns everything it printed.
// Stdout and stderr are merged: on failure the message is the only thing worth
// showing, and on success the JSON is read from the file devicectl was told to
// write.
func runDevicectl(ctx context.Context, tool devicectlTool, args ...string) (string, error) {
	full := append(append([]string{}, tool.Prefix[1:]...), args...)
	cmd := exec.CommandContext(ctx, tool.Prefix[0], full...)
	cmd.Env = append(os.Environ(), tool.Env...)
	cmd.WaitDelay = 3 * time.Second

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()

	return strings.TrimSpace(out.String()), err
}

// devicectlDeviceList is the shape of "devicectl list devices --json-output":
// one result object with the devices inside. Versions up to Xcode 26 wrote the
// properties into hardwareProperties/deviceProperties/connectionProperties,
// Xcode 27 moved them under properties. Both are read, the new one first.
type devicectlDeviceList struct {
	Result struct {
		Devices []devicectlEntry `json:"devices"`
	} `json:"result"`
}

type devicectlEntry struct {
	Identifier string              `json:"identifier"`
	Hardware   devicectlHardware   `json:"hardwareProperties"`
	Software   devicectlSoftware   `json:"deviceProperties"`
	Connection devicectlConnection `json:"connectionProperties"`
	Properties struct {
		Hardware   devicectlHardware   `json:"hardware"`
		Software   devicectlSoftware   `json:"software"`
		Connection devicectlConnection `json:"connection"`
	} `json:"properties"`
}

type devicectlHardware struct {
	// UDID went away on the builds that write jsonVersion 6: the identifier
	// survived in the CoreDevice hostname instead, which is why isAppleTV and the
	// UDID lookup below read more than one field.
	UDID          string      `json:"udid"`
	ECID          json.Number `json:"ecid"`
	Platform      string      `json:"platform"`
	OSPlatform    string      `json:"osPlatform"`
	ProductFamily string      `json:"productFamily"`
	DeviceType    string      `json:"deviceType"`
	ProductType   string      `json:"productType"`
	Marketing     string      `json:"marketingName"`
	Reality       string      `json:"reality"`
	Fidelity      string      `json:"fidelity"`
	Serial        string      `json:"serialNumber"`
}

// devicectlVersion is the version field, which devicectl writes two ways:
// "27.3" in deviceProperties and an object with a stringValue under properties.
// Decoding the object into a string failed the whole list, so the Apple TV
// disappeared from an answer that plainly contained it.
type devicectlVersion struct {
	Value string
}

func (v *devicectlVersion) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		v.Value = text

		return nil
	}

	var object struct {
		StringValue string `json:"stringValue"`
	}

	// An unknown shape leaves the version empty rather than throwing the whole
	// device list away: a device without a version is still a device.
	_ = json.Unmarshal(data, &object)
	v.Value = object.StringValue

	return nil
}

type devicectlSoftware struct {
	Name          string           `json:"name"`
	OSVersion     devicectlVersion `json:"osVersionNumber"`
	DeveloperMode string           `json:"developerModeStatus"`
}

type devicectlConnection struct {
	PairingState string `json:"pairingState"`
	// State is the one field that tells a working pairing from a leftover
	// record: CoreDevice keeps pairingState "paired" after an unpair and after a
	// bogus "manage pair" by UDID, while State reads "unavailable".
	State         string `json:"state"`
	TransportType string `json:"transportType"`
	TunnelState   string `json:"tunnelState"`
	// PotentialHostnames holds "<udid>.coredevice.local" next to the two names
	// the framework made up, so it is the last place the UDID survives.
	PotentialHostnames []string `json:"potentialHostnames"`
}

// hardware merges the two layouts, preferring whichever copy knows the field.
func (e devicectlEntry) hardware() devicectlHardware {
	merged := e.Properties.Hardware

	fallbacks := []string{e.Hardware.UDID, e.Hardware.Platform, e.Hardware.DeviceType,
		e.Hardware.ProductType, e.Hardware.Marketing, e.Hardware.Reality, e.Hardware.Serial,
		e.Hardware.OSPlatform, e.Hardware.ProductFamily, e.Hardware.Fidelity}
	current := []*string{&merged.UDID, &merged.Platform, &merged.DeviceType,
		&merged.ProductType, &merged.Marketing, &merged.Reality, &merged.Serial,
		&merged.OSPlatform, &merged.ProductFamily, &merged.Fidelity}

	for i, value := range fallbacks {
		if *current[i] == "" {
			*current[i] = value
		}
	}

	return merged
}

// software merges the two layouts the same way.
func (e devicectlEntry) software() devicectlSoftware {
	merged := e.Properties.Software

	fallbacks := []string{e.Software.Name, e.Software.DeveloperMode}
	current := []*string{&merged.Name, &merged.DeveloperMode}

	for i, value := range fallbacks {
		if *current[i] == "" {
			*current[i] = value
		}
	}

	if merged.OSVersion.Value == "" {
		merged.OSVersion = e.Software.OSVersion
	}

	return merged
}

// connection merges the two layouts the same way.
func (e devicectlEntry) connection() devicectlConnection {
	merged := e.Properties.Connection

	fallbacks := []string{e.Connection.PairingState, e.Connection.State,
		e.Connection.TransportType, e.Connection.TunnelState}
	current := []*string{&merged.PairingState, &merged.State,
		&merged.TransportType, &merged.TunnelState}

	for i, value := range fallbacks {
		if *current[i] == "" {
			*current[i] = value
		}
	}

	// The hostnames are a list, and they are where the UDID hides on the builds
	// that dropped hardwareProperties.udid: dropping them here lost the device.
	if len(merged.PotentialHostnames) == 0 {
		merged.PotentialHostnames = e.Connection.PotentialHostnames
	}

	return merged
}

// isAppleTV reports whether a devicectl entry describes a set-top box. The
// platform is the reliable field; productType ("AppleTV18,1") and deviceType
// ("appleTV") cover the builds that leave the platform out.
func (e devicectlEntry) isAppleTV() bool {
	hardware := e.hardware()

	// "platform" is deprecated in favour of "osPlatform", and the release notes
	// for Xcode 27 say the old key will go: read both, and the product family as
	// well, because a build that drops one of them keeps the others.
	for _, platform := range []string{hardware.Platform, hardware.OSPlatform} {
		if strings.EqualFold(strings.TrimSpace(platform), "tvos") {
			return true
		}
	}

	for _, family := range []string{hardware.ProductFamily, hardware.DeviceType} {
		lower := strings.ToLower(strings.TrimSpace(family))
		if strings.Contains(lower, "appletv") || lower == "tvos" {
			return true
		}
	}

	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(hardware.ProductType)), "appletv")
}

// coreDeviceUDID is the identifier devicectl answers for a set-top box. Newer
// builds stopped writing hardwareProperties.udid, so the fallbacks are not a
// nicety: without them every entry looks unusable and the panel claims the Apple
// TV is not there while its JSON sits right next to the claim.
func (e devicectlEntry) coreDeviceUDID() string {
	hardware := e.hardware()

	if udid := strings.TrimSpace(hardware.UDID); udid != "" {
		return udid
	}

	if identifier := strings.TrimSpace(e.Identifier); identifier != "" && looksLikeUDID(identifier) {
		return identifier
	}

	// "<udid>.coredevice.local" is one of the three names the framework publishes.
	for _, hostname := range e.connection().PotentialHostnames {
		name := strings.TrimSuffix(strings.TrimSpace(hostname), ".coredevice.local")
		if looksLikeUDID(name) {
			return name
		}
	}

	if identifier := strings.TrimSpace(e.Identifier); identifier != "" {
		return identifier
	}

	return strings.TrimSpace(hardware.ECID.String())
}

// parseDevicectlDevices turns the JSON of "devicectl list devices" into the
// device cards the install tab draws. Only Apple TV entries come back: the mux
// already lists every phone and tablet, and a second card for the same device
// would make the install target ambiguous.
func parseDevicectlDevices(raw []byte) ([]installDevice, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("devicectl printed nothing")
	}

	// The JSON may be followed by a human table when both streams were merged.
	start := bytes.IndexByte(trimmed, '{')
	if start < 0 {
		return nil, fmt.Errorf("devicectl printed no JSON: %s", firstLine(string(trimmed)))
	}

	trimmed = trimmed[start:]

	var list devicectlDeviceList
	if err := json.Unmarshal(trimmed, &list); err != nil {
		// A trailing table or warning breaks the parse: cut at the last closing
		// brace of the outermost object and try once more.
		if brace := bytes.LastIndexByte(trimmed, '}'); brace > 0 {
			if retry := json.Unmarshal(trimmed[:brace+1], &list); retry == nil {
				return coreDevicesFromList(list), nil
			}
		}

		return nil, fmt.Errorf("devicectl printed unreadable JSON: %v", err)
	}

	return coreDevicesFromList(list), nil
}

// coreDevicesFromList turns the parsed entries into install devices.
func coreDevicesFromList(list devicectlDeviceList) []installDevice {
	devices := make([]installDevice, 0, len(list.Result.Devices))

	for _, entry := range list.Result.Devices {
		if !entry.isAppleTV() {
			continue
		}

		hardware := entry.hardware()
		if hardware.Reality == "simulated" || hardware.Fidelity == "simulated" {
			continue
		}

		udid := entry.coreDeviceUDID()
		if udid == "" {
			continue
		}

		software := entry.software()
		connection := entry.connection()

		productType := strings.TrimSpace(hardware.ProductType)
		modelName := strings.TrimSpace(hardware.Marketing)
		if modelName == "" {
			modelName = devicectlDeviceTypeLabel(hardware.DeviceType)
		}
		if modelName == "" {
			// Last resort: the hardware identifier the set-top box reports, so the
			// card names something instead of showing a blank line.
			modelName = productType
		}

		devices = append(devices, installDevice{
			UDID:            udid,
			Name:            strings.TrimSpace(software.Name),
			ProductType:     productType,
			ModelName:       modelName,
			ProductVersion:  strings.TrimSpace(software.OSVersion.Value),
			SerialNumber:    strings.TrimSpace(hardware.Serial),
			Platform:        "tvos",
			Network:         true,
			Paired:          coreDeviceUsable(connection),
			CoreDevice:      true,
			CoreDeviceID:    strings.TrimSpace(entry.Identifier),
			CoreDeviceState: strings.TrimSpace(connection.State),
		})
	}

	return devices
}

// coreDeviceUsable reports whether this Mac can actually talk to the device.
// CoreDevice keeps a record after the box was unpaired on the television, and it
// writes another one when "manage pair" is handed a UDID instead of an
// identifier; both read pairingState=paired while the device answers nothing.
// State says "unavailable" for them and "disconnected" (or "connected") for a
// pairing that works, so the state decides. An empty state is trusted, for the
// devicectl builds that do not write it at all.
func coreDeviceUsable(connection devicectlConnection) bool {
	if !strings.EqualFold(strings.TrimSpace(connection.PairingState), "paired") {
		return false
	}

	switch strings.ToLower(strings.TrimSpace(connection.State)) {
	case "", "connected", "disconnected":
		return true
	default:
		return false
	}
}

// devicectlDeviceTypeLabel turns devicectl's deviceType into the label a card can
// show. Only the set-top box is translated; anything else keeps whatever
// marketingName said, and an empty result lets the caller fall back.
func devicectlDeviceTypeLabel(deviceType string) string {
	if strings.EqualFold(strings.TrimSpace(deviceType), "appletv") {
		return "Apple TV"
	}

	return ""
}

// firstLine keeps error messages short: a tool that fails prints pages of usage.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}

	return ""
}

// devicectlCache remembers the working tool and the last list, so one page
// refresh calls devicectl once instead of once per device.
type devicectlCacheEntry struct {
	tool      devicectlTool
	found     bool
	devices   []installDevice
	err       error
	fetchedAt time.Time
}

var (
	devicectlCacheMu   sync.Mutex
	devicectlCacheData devicectlCacheEntry
)

// listCoreDeviceDevices returns the Apple TV devices devicectl can see. The
// second result is a message for the UI when devicectl is missing or broken;
// an empty list with no message simply means no set-top box is around.
func listCoreDeviceDevices() ([]installDevice, string) {
	devicectlCacheMu.Lock()
	cached := devicectlCacheData
	devicectlCacheMu.Unlock()

	if !cached.fetchedAt.IsZero() && time.Since(cached.fetchedAt) < devicectlCacheTTL {
		return cached.devices, coreDeviceErrorMessage(cached)
	}

	devices, err := fetchCoreDeviceDevices()

	devicectlCacheMu.Lock()
	devicectlCacheData.fetchedAt = time.Now()
	devicectlCacheData.devices = devices
	devicectlCacheData.err = err
	devicectlCacheMu.Unlock()

	return devices, coreDeviceErrorMessage(devicectlCacheEntry{devices: devices, err: err})
}

// coreDeviceErrorMessage turns the fetch result into the one sentence the UI can
// show. A host without Xcode says so once instead of pretending the Apple TV is
// offline, and a working devicectl with no set-top box says nothing.
func coreDeviceErrorMessage(entry devicectlCacheEntry) string {
	if entry.err == nil {
		return ""
	}

	if errors.Is(entry.err, errDevicectlUnsupported) || errors.Is(entry.err, errDevicectlMissing) {
		return entry.err.Error()
	}

	return fmt.Sprintf("devicectl: %v", entry.err)
}

// coreDeviceFetch is the outcome of one fresh "list devices" run, including the
// tool that answered and what it wrote: the diagnostics panel shows all three.
type coreDeviceFetch struct {
	Devices []installDevice
	Tool    devicectlTool
	Output  string
	Err     error
}

// fetchCoreDeviceDevices walks the candidates until one of them answers with
// JSON, and remembers the winner.
func fetchCoreDeviceDevices() ([]installDevice, error) {
	fetch := fetchCoreDeviceDetails()

	return fetch.Devices, fetch.Err
}

// fetchCoreDeviceDetails is fetchCoreDeviceDevices with the tool and the raw
// output kept, which is what a bug report needs.
func fetchCoreDeviceDetails() coreDeviceFetch {
	candidates := devicectlToolCandidates()
	if len(candidates) == 0 {
		if runtime.GOOS != "darwin" {
			return coreDeviceFetch{Err: errDevicectlUnsupported}
		}

		return coreDeviceFetch{Err: errDevicectlMissing}
	}

	fetch := coreDeviceFetch{}

	for _, tool := range candidates {
		devices, output, err := devicectlDeviceListOnce(tool)
		if err == nil {
			return coreDeviceFetch{Devices: devices, Tool: tool, Output: output}
		}

		fetch.Tool = tool
		fetch.Output = output
		fetch.Err = err
	}

	return fetch
}

// devicectlDeviceListOnce runs one "list devices" and parses what it wrote. The
// JSON comes back too, so the diagnostics can show exactly what devicectl said.
func devicectlDeviceListOnce(tool devicectlTool) ([]installDevice, string, error) {
	tmp, err := os.CreateTemp("", "ipatool-devicectl-*.json")
	if err != nil {
		return nil, "", err
	}

	path := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(path) }()

	ctx, cancel := context.WithTimeout(context.Background(), devicectlListTimeout)
	defer cancel()

	output, runErr := runDevicectl(ctx, tool, "list", "devices", "--json-output", path)

	raw, readErr := os.ReadFile(path)
	if readErr == nil && len(bytes.TrimSpace(raw)) > 0 {
		devices, parseErr := parseDevicectlDevices(raw)
		if parseErr == nil {
			return devices, string(raw), nil
		}

		if runErr != nil {
			return nil, string(raw), fmt.Errorf("%v (%s)", parseErr, firstLine(output))
		}

		return nil, string(raw), parseErr
	}

	if runErr != nil {
		if message := firstLine(output); message != "" {
			return nil, output, errors.New(message)
		}

		return nil, output, runErr
	}

	if message := firstLine(output); message != "" {
		return nil, output, errors.New(message)
	}

	return nil, output, errors.New("devicectl wrote no device list")
}

// coreDeviceUDIDs answers whether a UDID belongs to a devicectl device. The
// install queue asks this to pick the runner, so a request that carries only a
// UDID still ends up in the right place.
func coreDeviceUDIDs() map[string]bool {
	devices, _ := listCoreDeviceDevices()

	known := make(map[string]bool, len(devices))
	for _, device := range devices {
		known[strings.ToUpper(device.UDID)] = true
	}

	return known
}

// isCoreDeviceUDID reports whether that UDID is an Apple TV devicectl controls.
func isCoreDeviceUDID(udid string) bool {
	udid = strings.ToUpper(strings.TrimSpace(udid))
	if udid == "" {
		return false
	}

	return coreDeviceUDIDs()[udid]
}

// buildDevicectlInstallArgs returns the devicectl arguments for one install.
func buildDevicectlInstallArgs(udid, ipaPath string) []string {
	args := []string{"device", "install", "app"}
	if udid != "" {
		args = append(args, "--device", udid)
	}

	return append(args, ipaPath)
}

// resetDevicectlCache drops the cached tool and device list; the install tab's
// refresh button calls it so a freshly installed Xcode shows up at once.
func resetDevicectlCache() {
	devicectlCacheMu.Lock()
	devicectlCacheData = devicectlCacheEntry{}
	devicectlCacheMu.Unlock()
}

// executeCoreDeviceInstallJob installs to an Apple TV through Xcode. It mirrors
// executeInstallJobContext: same job states, same log, same cleanup of an
// uploaded temporary package. The network wait and the retry are left out on
// purpose - devicectl reaches the set-top box through its own pairing, so a
// missing answer from idevice_id says nothing about it.
func executeCoreDeviceInstallJob(ctx context.Context, job *installJob) {
	installPath := job.FilePath
	if path, cleanup, err := libraryInstallPath(job.FilePath, runtime.GOOS == "windows"); err == nil {
		installPath = path
		defer cleanup()
	}

	installJobs.update(job.ID, func(j *installJob) {
		j.Status = "installing"
		j.Message = "Установка на Apple TV через Xcode…"
	})

	log, err := runDevicectlInstallAttempt(ctx, job, installPath)

	if !job.KeepFile {
		_ = os.Remove(job.FilePath)
	}

	installJobs.update(job.ID, func(j *installJob) {
		j.Log = log
		if err != nil {
			j.Status = "error"
			j.Message = "Ошибка установки"
			j.Error = installFailureText(err, log, 1, true, true)

			return
		}

		j.Status = "completed"
		j.Progress = 100.0
		j.Message = "Приложение успешно установлено"
	})
}

// runDevicectlInstallAttempt runs one devicectl install and returns everything
// it printed. When the first candidate turns out not to exist (a Mac where
// xcode-select points at the command line tools), the next one gets a chance
// instead of failing an install that would have worked.
func runDevicectlInstallAttempt(ctx context.Context, job *installJob, path string) (string, error) {
	candidates := devicectlToolCandidates()
	if len(candidates) == 0 {
		return "", errDevicectlMissing
	}

	var logs []string

	var lastErr error

	for _, tool := range candidates {
		log, err := runDevicectlInstallOnce(ctx, job, tool, path)
		if err == nil {
			return strings.Join(append(logs, log), "\n"), nil
		}

		lastErr = err
		logs = append(logs, log)

		// Only a tool that never started is worth a second candidate; a real
		// install failure (bad signature, TV locked) would fail the same way.
		if strings.TrimSpace(log) != "" {
			break
		}
	}

	return strings.Join(logs, "\n"), lastErr
}

// runDevicectlInstallOnce runs devicectl for one candidate tool.
func runDevicectlInstallOnce(ctx context.Context, job *installJob, tool devicectlTool, path string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, devicectlInstallTimeout)
	defer cancel()

	args := append(append([]string{}, tool.Prefix[1:]...), buildDevicectlInstallArgs(job.UDID, path)...)
	cmd := exec.CommandContext(runCtx, tool.Prefix[0], args...)
	cmd.Env = append(os.Environ(), tool.Env...)
	cmd.WaitDelay = 5 * time.Second

	writer := &installLogWriter{jobID: job.ID}
	cmd.Stdout = writer
	cmd.Stderr = writer

	err := cmd.Run()

	return writer.String(), err
}

// coreDevicePairTimeout bounds one CoreDevice pairing: the code has to be read
// off the television and typed in, so it is generous but not endless.
const coreDevicePairTimeout = 5 * time.Minute

// buildCoreDevicePairArgs returns the devicectl arguments that pair an Apple TV
// over the network ("manage pair" is documented as pairing Apple TV and Vision
// Pro wirelessly).
func buildCoreDevicePairArgs(identifier string) []string {
	args := []string{"manage", "pair"}
	if identifier != "" {
		args = append(args, "--device", identifier)
	}

	return args
}

// startCoreDevicePairJob launches "devicectl manage pair" and keeps its stdin
// open for the code the television displays. The job starts in "pin_required":
// unlike idevicepair, devicectl does not print a prompt this GUI could rely on,
// and the code is typed on the Mac while the box shows it, so the form is ready
// the moment the pairing starts.
func startCoreDevicePairJob(identifier, deviceName string) (*pairJob, error) {
	// A UDID is not a pairing key: "manage pair" answers "Paired with device"
	// for one, without a PIN, and leaves a record the box does not honour. The
	// dialog resolves the identifier first, so anything else here is a bug - and
	// a bug that must not turn into a false success.
	if !looksLikeCoreDeviceIdentifier(identifier) {
		return nil, errCoreDevicePairingMode
	}

	candidates := devicectlToolCandidates()
	if len(candidates) == 0 {
		if runtime.GOOS != "darwin" {
			return nil, errDevicectlUnsupported
		}

		return nil, errDevicectlMissing
	}

	var lastErr error

	for _, tool := range candidates {
		job, err := startCoreDevicePairWithTool(tool, identifier, deviceName)
		if err == nil {
			return job, nil
		}

		lastErr = err
	}

	return nil, lastErr
}

// startCoreDevicePairWithTool runs the pairing with one candidate tool.
func startCoreDevicePairWithTool(tool devicectlTool, identifier, deviceName string) (*pairJob, error) {
	ctx, cancel := context.WithTimeout(context.Background(), coreDevicePairTimeout)

	fullArgs := append(append([]string{}, tool.Prefix[1:]...), buildCoreDevicePairArgs(identifier)...)
	cmd := exec.CommandContext(ctx, tool.Prefix[0], fullArgs...)
	cmd.Env = append(os.Environ(), tool.Env...)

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
		UDID:       identifier,
		DeviceName: deviceName,
		Wireless:   true,
		Status:     "pin_required",
		CreatedAt:  time.Now().Unix(),
		stdin:      stdin,
		cancel:     cancel,
	}
	job.setMessage(pairMsgEnterCodeTVKey)
	writer.jobID = job.ID
	pairJobs.add(job)

	go func() {
		defer cancel()

		runErr := cmd.Run()
		_ = stdin.Close()
		log := writer.String()

		// "manage pair" exits 0 even when all it did was confirm a leftover
		// record, so a zero exit code is not the answer: the device list is.
		var confirmErr error
		if runErr == nil {
			confirmErr = coreDevicePairConfirm(identifier, deviceName)
		}

		pairJobs.update(job.ID, func(j *pairJob) {
			j.stdin = nil
			j.cancel = nil
			j.Log = log
			switch {
			case confirmErr != nil:
				j.Status = "error"
				j.setError(pairErrCoreDeviceNotPairedKey, "")
			case runErr == nil:
				j.Status = "completed"
				j.clearError()
				j.setMessage(pairMsgSuccessKey)
			case ctx.Err() == context.DeadlineExceeded:
				j.Status = "error"
				j.setError(pairErrTimeoutKey, "")
			case ctx.Err() == context.Canceled:
				j.Status = "cancelled"
				j.setMessage(pairMsgCancelledKey)
			default:
				j.Status = "error"
				j.Error = summarizePairError(log, runErr)
			}
		})
	}()

	return job, nil
}

// coreDevicePairConfirm is the step that decides whether "manage pair" really
// paired the box. It is a variable so the pairing job can be tested without a
// Mac, a television and a device list in the air.
var coreDevicePairConfirm = confirmCoreDevicePairing

// coreDeviceDebug is the CoreDevice section of the diagnostics panel: which
// devicectl the GUI would use, what it answered, and which set-top boxes it can
// see. Without it "the Apple TV is missing" looks identical to "devicectl is
// missing", and those two have completely different fixes.
type coreDeviceDebug struct {
	// Available says devicectl was found on this Mac.
	Available bool `json:"available"`
	// Tool is the command line the GUI would run, Candidates everything it
	// tried, in order.
	Tool       string   `json:"tool,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
	Command    string   `json:"command,omitempty"`
	Output     string   `json:"output,omitempty"`
	Devices    []string `json:"devices,omitempty"`
	// Seen lists every device devicectl returned, phones included: "0 set-top
	// boxes" next to the iPhone it did find says where to look next.
	Seen  []string `json:"seen,omitempty"`
	Error string   `json:"error,omitempty"`
}

// coreDeviceDebugOutputLimit keeps the JSON dump from flooding the panel. It is
// generous because the dump is compacted first: devicectl spends more room on the
// deprecation notice, the capability catalogue and the CPU tables of one device
// than on the device itself, and the first report of a real Apple TV ran out of
// the old limit before the set-top box was printed at all.
const coreDeviceDebugOutputLimit = 20000

// coreDeviceDebugInfo probes CoreDevice for the diagnostics panel. It reads the
// device list afresh: a cached answer would hide the Apple TV that was just put
// into pairing mode.
func coreDeviceDebugInfo() coreDeviceDebug {
	info := coreDeviceDebug{}

	for _, tool := range devicectlToolCandidates() {
		info.Candidates = append(info.Candidates, tool.CommandLine())
	}

	info.Available = len(info.Candidates) > 0

	fetch := fetchCoreDeviceDetails()
	if fetch.Tool.CommandLine() != "" {
		info.Tool = fetch.Tool.CommandLine()
		info.Command = fetch.Tool.CommandLine() + " list devices --json-output -"
	}

	info.Output = coreDeviceDebugDump(fetch.Output, coreDeviceDebugOutputLimit)
	info.Seen = coreDeviceSeenDevices(fetch.Output)

	for _, device := range fetch.Devices {
		info.Devices = append(info.Devices, coreDeviceDebugDeviceLine(device))
	}

	if fetch.Err != nil {
		info.Error = fetch.Err.Error()
	} else if !info.Available {
		info.Error = errDevicectlMissing.Error()
	}

	return info
}

// coreDeviceDebugDump compacts devicectl's answer for the panel. The keys dropped
// here are identical for every device and describe the same deprecation once per
// entry; the rest is kept, because the whole point of the block is that a user can
// see what devicectl actually said about their Apple TV.
func coreDeviceDebugDump(raw string, limit int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	var document any
	if err := json.Unmarshal([]byte(trimmed), &document); err != nil {
		return truncateText(trimmed, limit)
	}

	document = stripDevicectlNoise(document)

	compact, err := json.Marshal(document)
	if err != nil {
		return truncateText(trimmed, limit)
	}

	return truncateText(string(compact), limit)
}

// stripDevicectlNoise removes the per-device boilerplate in place.
func stripDevicectlNoise(value any) any {
	const (
		noticeKey       = "_deprecationNotice"
		capabilitiesKey = "capabilities"
		cpuTypesKey     = "supportedCPUTypes"
		familiesKey     = "supportedDeviceFamilies"
	)

	switch typed := value.(type) {
	case map[string]any:
		delete(typed, noticeKey)
		delete(typed, capabilitiesKey)
		delete(typed, cpuTypesKey)
		delete(typed, familiesKey)

		for key, nested := range typed {
			typed[key] = stripDevicectlNoise(nested)
		}

		return typed
	case []any:
		for i := range typed {
			typed[i] = stripDevicectlNoise(typed[i])
		}

		return typed
	default:
		return value
	}
}

// truncateText cuts the dump at the limit and says so, so a missing Apple TV can
// never be mistaken for a device that was simply not printed.
func truncateText(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}

	return text[:limit] + "\n…"
}

// coreDeviceSeenDevices lists every entry devicectl returned, whatever the
// platform. It is what the panel shows next to an empty set-top box list: the
// iPhone or the Mac in that list says whether devicectl worked at all.
func coreDeviceSeenDevices(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}

	start := strings.IndexByte(trimmed, '{')
	if start < 0 {
		return nil
	}

	trimmed = trimmed[start:]

	var list devicectlDeviceList
	if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
		if brace := strings.LastIndexByte(trimmed, '}'); brace > 0 {
			if retry := json.Unmarshal([]byte(trimmed[:brace+1]), &list); retry != nil {
				return nil
			}
		} else {
			return nil
		}
	}

	seen := make([]string, 0, len(list.Result.Devices))

	for _, entry := range list.Result.Devices {
		hardware := entry.hardware()

		var parts []string

		if name := strings.TrimSpace(entry.software().Name); name != "" {
			parts = append(parts, name)
		}

		model := strings.TrimSpace(hardware.ProductType)
		if model == "" {
			model = strings.TrimSpace(hardware.DeviceType)
		}

		if model != "" {
			parts = append(parts, model)
		}

		if version := strings.TrimSpace(entry.software().OSVersion.Value); version != "" {
			parts = append(parts, version)
		}

		if len(parts) == 0 {
			continue
		}

		seen = append(seen, strings.Join(parts, " · "))
	}

	return seen
}

// coreDeviceDebugDeviceLine is one row of the panel's device list: the name the
// owner gave the box, its UDID and its tvOS version.
func coreDeviceDebugDeviceLine(device installDevice) string {
	parts := []string{}
	if device.Name != "" {
		parts = append(parts, device.Name)
	}

	parts = append(parts, device.UDID)

	if device.ProductVersion != "" {
		parts = append(parts, "tvOS "+device.ProductVersion)
	}

	return strings.Join(parts, " · ")
}

// coreDeviceSection is the CoreDevice part of the diagnostics report for a given
// host. Only macOS has CoreDevice at all: on Windows (and Linux) the Wi-Fi chain
// above is the whole story, and a permanent "devicectl is not here" row would be
// noise about a tool that cannot exist there.
func coreDeviceSection(hostOS string) ([]wifiDebugCheck, *coreDeviceDebug) {
	if hostOS != "darwin" {
		return nil, nil
	}

	info := coreDeviceDebugInfo()

	return coreDeviceChecks(info), &info
}

// coreDeviceChecks turns the CoreDevice report into diagnostics rows. The rows
// never say the set-top box is out of reach: without devicectl it is paired the
// classic way, with idevicepair -w and the PIN from "Remote App and Devices",
// which is the only route older macOS and Windows ever had.
func coreDeviceChecks(info coreDeviceDebug) []wifiDebugCheck {
	toolDetail := info.Tool
	if toolDetail == "" {
		toolDetail = info.Error
	}

	toolCheck := wifiDebugCheck{
		ID:     "wifi_check_coredevice_tool",
		OK:     info.Available,
		Detail: toolDetail,
	}
	if !info.Available {
		toolCheck.LabelKey = "wifi_check_coredevice_tool_classic"
	}

	devices := "0"
	if len(info.Devices) > 0 {
		devices = strings.Join(info.Devices, ", ")
	}

	deviceCheck := wifiDebugCheck{
		ID:     "wifi_check_coredevice_devices",
		OK:     len(info.Devices) > 0,
		Detail: devices,
	}
	if len(info.Devices) == 0 {
		deviceCheck.LabelKey = "wifi_check_coredevice_devices_empty"

		// A bare "0" reads as "devicectl found nothing", which is a different
		// problem from "devicectl found everything except the Apple TV".
		if len(info.Seen) > 0 {
			deviceCheck.Detail = strings.Join(info.Seen, ", ")
		}
	}

	return []wifiDebugCheck{toolCheck, deviceCheck}
}
