package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// install device info returned by /api/install/devices.
type installDevice struct {
	UDID           string `json:"udid"`
	Name           string `json:"name,omitempty"`
	ProductType    string `json:"productType,omitempty"`
	ProductName    string `json:"productName,omitempty"`
	ModelName      string `json:"modelName,omitempty"`
	ProductVersion string `json:"productVersion,omitempty"`
	SerialNumber   string `json:"serialNumber,omitempty"`
	// Network marks a device reached over Wi-Fi instead of USB (Apple TV, or an
	// iPhone/iPad with Wi-Fi sync enabled). Paired is only meaningful there: a
	// network device cannot be talked to before idevicepair has paired it.
	Network  bool   `json:"network,omitempty"`
	Paired   bool   `json:"paired,omitempty"`
	Platform string `json:"platform,omitempty"` // "ios" or "tvos"
	// USB and Wireless say how the phone can be reached right now. A phone on a
	// cable and in the same Wi-Fi is listed by both sides - the mux sees it and
	// idevice_id -n sees it - and the two entries used to sit in the list as if
	// they were two devices. They are merged into one card that shows both
	// badges; Network still decides which command installs to it.
	USB      bool `json:"usb,omitempty"`
	Wireless bool `json:"wireless,omitempty"`
	// BatteryPercent and OnPower come from the phone itself. Visibility over
	// Wi-Fi depends on power, so the card can explain a phone that keeps dropping
	// off instead of leaving the user guessing. A device that does not answer
	// (locked, unpaired) reports nothing and the card simply omits the line.
	BatteryPercent int  `json:"batteryPercent,omitempty"`
	OnPower        bool `json:"onPower,omitempty"`
	// CoreDevice marks an Apple TV that devicectl controls. Such a set-top box
	// pairs through RemotePairing, whose records macOS keeps behind a protection
	// libimobiledevice cannot pass, so idevicepair/ideviceinstaller never see it:
	// Xcode installs to it instead.
	CoreDevice bool `json:"coreDevice,omitempty"`
	// CoreDeviceID is the identifier CoreDevice knows the box by, which is not
	// the UDID and not always the one the box advertises while it waits for a
	// pairing. CoreDeviceState is devicectl's own state: "pairing" on a card that
	// exists only because the box is advertising itself, "disconnected" for a
	// working pairing, "unavailable" for a record the box no longer honours.
	CoreDeviceID    string `json:"coreDeviceID,omitempty"`
	CoreDeviceState string `json:"coreDeviceState,omitempty"`
}

// installTool describes one command required for device listing/installation.
type installTool struct {
	Name  string `json:"name"`
	Path  string `json:"path,omitempty"`
	Found bool   `json:"found"`
	Kind  string `json:"kind,omitempty"` // "list", "info" or "install"
}

// installJob tracks an asynchronous .ipa installation on a connected device.
type installJob struct {
	ID         string `json:"id"`
	UDID       string `json:"udid"`
	DeviceName string `json:"deviceName,omitempty"`
	Network    bool   `json:"network,omitempty"`
	FileName   string `json:"fileName,omitempty"`
	FilePath   string `json:"-"`
	// KeepFile marks a package that belongs to the user's library instead of a
	// temporary upload, so it is not deleted after a successful install.
	KeepFile bool `json:"-"`
	// CoreDevice says the target is an Apple TV only Xcode can reach, so the job
	// runs devicectl instead of ideviceinstaller.
	CoreDevice bool `json:"coreDevice,omitempty"`
	// QueuePosition is the 1-based place in the per-device install queue; 0
	// means the job is running or already finished.
	QueuePosition int     `json:"queuePosition,omitempty"`
	Status        string  `json:"status"` // "queued", "installing", "completed", "cancelled", "error"
	Progress      float64 `json:"progress"`
	Message       string  `json:"message,omitempty"`
	Log           string  `json:"log,omitempty"`
	Error         string  `json:"error,omitempty"`
	CreatedAt     int64   `json:"createdAt"`
}

type installJobTracker struct {
	sync.RWMutex
	jobs map[string]*installJob
}

var installJobs = &installJobTracker{
	jobs: make(map[string]*installJob),
}

func (t *installJobTracker) add(job *installJob) {
	t.Lock()
	defer t.Unlock()
	t.jobs[job.ID] = job

	// Keep the in-memory list bounded so long-running sessions do not grow
	// forever.
	const maxJobs = 100
	if len(t.jobs) <= maxJobs {
		return
	}
	ids := make([]string, 0, len(t.jobs))
	for id, job := range t.jobs {
		if job.Status != "queued" && job.Status != "installing" {
			ids = append(ids, id)
		}
	}
	// Keep the newest terminal jobs and always retain active ones.
	keep := len(t.jobs) - maxJobs
	for i := 0; i < len(ids) && keep > 0; i++ {
		delete(t.jobs, ids[i])
		keep--
	}
}

func (t *installJobTracker) get(id string) (*installJob, bool) {
	t.RLock()
	defer t.RUnlock()

	job, ok := t.jobs[id]
	if !ok {
		return nil, false
	}
	copyJob := *job
	return &copyJob, true
}

func (t *installJobTracker) update(id string, fn func(*installJob)) {
	t.Lock()
	defer t.Unlock()
	if job, ok := t.jobs[id]; ok {
		fn(job)
	}
}

// findToolInAppBundle checks the tools folder shipped next to the executable and
// the current working directory. It is used so Windows users can simply drop
// ideviceinstaller.exe, idevice_id.exe and idevicedeviceinfo.exe into the tools
// directory without adding anything to PATH.
func findToolInAppBundle(name string) string {
	var candidates []string
	candidates = append(candidates, filepath.Join("tools", name), filepath.Join("tools", name+".exe"))

	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "tools", name),
			filepath.Join(exeDir, "tools", name+".exe"),
			filepath.Join(exeDir, name),
			filepath.Join(exeDir, name+".exe"),
		)
	}

	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "tools", name),
			filepath.Join(wd, "tools", name+".exe"),
		)
	}

	seen := make(map[string]bool)
	for _, path := range candidates {
		if seen[path] {
			continue
		}
		seen[path] = true
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			// pkexec and service managers may run with a different working
			// directory than the GUI, so bundled executables must be absolute.
			if absolutePath, absErr := filepath.Abs(path); absErr == nil {
				return absolutePath
			}

			return path
		}
	}

	return ""
}

func findInstallTool() string {
	if path := os.Getenv("IPATOOL_IDEVICEINSTALLER"); path != "" {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	if path := findToolInAppBundle("ideviceinstaller"); path != "" {
		return path
	}

	for _, name := range []string{"ideviceinstaller", "ideviceinstaller.exe"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			return path
		}
	}

	// Check common installation locations when the tool is not on PATH.
	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{
			`C:\Program Files\idevice\ideviceinstaller.exe`,
			`C:\Program Files (x86)\idevice\ideviceinstaller.exe`,
			`C:\Program Files\libimobiledevice\ideviceinstaller.exe`,
			`C:\Program Files (x86)\libimobiledevice\ideviceinstaller.exe`,
		}
	} else {
		candidates = []string{
			"/opt/homebrew/bin/ideviceinstaller",
			"/usr/local/bin/ideviceinstaller",
			"/opt/local/bin/ideviceinstaller",
			"/usr/bin/ideviceinstaller",
		}
	}

	for _, path := range candidates {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	return ""
}

// deviceListToolCandidates returns every idevice_id this host can use, best
// first. Wi-Fi discovery needs the network switch (-n), which older builds of
// the bundled tool lack, so the network list falls back to the next candidate.
func deviceListToolCandidates() []string {
	candidates := []string{}

	add := func(path string) {
		if path == "" {
			return
		}

		if fi, err := os.Stat(path); err != nil || fi.IsDir() {
			return
		}

		for _, seen := range candidates {
			if seen == path {
				return
			}
		}

		candidates = append(candidates, path)
	}

	add(os.Getenv("IPATOOL_IDEVICE_ID"))
	add(findToolInAppBundle("idevice_id"))

	for _, name := range []string{"idevice_id", "idevice_id.exe"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			add(path)
		}
	}

	if runtime.GOOS == "windows" {
		for _, path := range []string{
			`C:\Program Files\idevice\idevice_id.exe`,
			`C:\Program Files (x86)\idevice\idevice_id.exe`,
			`C:\Program Files\libimobiledevice\idevice_id.exe`,
			`C:\Program Files (x86)\libimobiledevice\idevice_id.exe`,
		} {
			add(path)
		}
	} else {
		for _, path := range hostDeviceListTools() {
			add(path)
		}
	}

	return candidates
}

// hostDeviceListTools lists the idevice_id installs the package managers leave
// behind. They are the fallback, not the first choice: the bundled tool is what
// a user gets without installing anything, but it carries whatever
// libimobiledevice the release was built with, and an older build cannot list
// devices over the network at all. The Homebrew install is usually newer, so it
// stays in the list behind the bundle.
func hostDeviceListTools() []string {
	if runtime.GOOS == "windows" {
		return nil
	}

	return []string{
		"/opt/homebrew/bin/idevice_id",
		"/usr/local/bin/idevice_id",
		"/opt/local/bin/idevice_id",
		"/usr/bin/idevice_id",
	}
}

func findDeviceListTool() string {
	candidates := deviceListToolCandidates()
	if len(candidates) == 0 {
		return ""
	}

	return candidates[0]
}

func findDeviceInfoTool() string {
	if path := os.Getenv("IPATOOL_IDEVICEDEVICEINFO"); path != "" {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	if path := findToolInAppBundle("idevicedeviceinfo"); path != "" {
		return path
	}
	// Older/alternative builds ship ideviceinfo instead of idevicedeviceinfo.
	if path := findToolInAppBundle("ideviceinfo"); path != "" {
		return path
	}

	for _, name := range []string{"idevicedeviceinfo", "idevicedeviceinfo.exe", "ideviceinfo", "ideviceinfo.exe"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			return path
		}
	}

	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{
			`C:\Program Files\idevice\idevicedeviceinfo.exe`,
			`C:\Program Files (x86)\idevice\idevicedeviceinfo.exe`,
			`C:\Program Files\libimobiledevice\idevicedeviceinfo.exe`,
			`C:\Program Files (x86)\libimobiledevice\idevicedeviceinfo.exe`,
			`C:\Program Files\idevice\ideviceinfo.exe`,
			`C:\Program Files (x86)\idevice\ideviceinfo.exe`,
			`C:\Program Files\libimobiledevice\ideviceinfo.exe`,
			`C:\Program Files (x86)\libimobiledevice\ideviceinfo.exe`,
		}
	} else {
		candidates = []string{
			"/opt/homebrew/bin/idevicedeviceinfo",
			"/usr/local/bin/idevicedeviceinfo",
			"/opt/local/bin/idevicedeviceinfo",
			"/usr/bin/idevicedeviceinfo",
			"/opt/homebrew/bin/ideviceinfo",
			"/usr/local/bin/ideviceinfo",
			"/opt/local/bin/ideviceinfo",
			"/usr/bin/ideviceinfo",
		}
	}

	for _, path := range candidates {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	return ""
}

func runInstallCommand(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	// Every tool call goes through netmuxd while its shim is up, which is the only
	// way the newer iOS devices appear in the list at all.
	cmd.Env = append(os.Environ(), toolEnv()...)
	// A tool that hangs (or keeps a helper process alive) must not stall the GUI
	// after its timeout: the pipes are closed instead of waited on forever.
	cmd.WaitDelay = 2 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func listInstallDevices() ([]installDevice, string, string, string) {
	listTool := findDeviceListTool()
	infoTool := findDeviceInfoTool()
	installTool := findInstallTool()

	if listTool == "" {
		return nil, "", infoTool, installTool
	}

	raw, err := runInstallCommand(5*time.Second, listTool, "-l")
	if err != nil {
		// idevice_id prints its error to stderr; report it if there is any.
		return nil, raw, infoTool, installTool
	}

	var devices []installDevice
	for _, line := range strings.Split(raw, "\n") {
		udid := strings.TrimSpace(line)
		if udid == "" || strings.HasPrefix(udid, "ERROR:") {
			continue
		}

		device := installDevice{UDID: udid}

		// Whether this computer may talk to the phone at all, and what the phone
		// is. An unpaired phone still shows up in this list, so both probes run
		// together: a locked phone answers nothing and must not double the delay.
		var (
			wg     sync.WaitGroup
			info   map[string]string
			paired bool
		)
		wg.Add(1)

		go func(udid string) {
			defer wg.Done()

			paired = validateUSBPairing(findPairTool(), udid)
		}(udid)

		if infoTool != "" {
			wg.Add(1)

			go func(udid string) {
				defer wg.Done()

				info = readInstallDeviceInfo(infoTool, udid)
			}(udid)
		}

		wg.Wait()

		device.Paired = paired
		if info != nil {
			device.Name = firstNonEmpty(
				info["DeviceName"],
				info["ProductName"],
				info["MarketingName"],
			)
			device.ProductType = info["ProductType"]
			device.ProductName = info["ProductName"]
			device.ProductVersion = info["ProductVersion"]
			device.SerialNumber = info["SerialNumber"]
			device.ModelName = deviceModelName(info["ProductType"], info["ProductName"], device.Name)
			applyBatteryInfo(&device, info)
		}
		device.Platform = installDevicePlatform(device.ProductType, device.ProductName)
		devices = append(devices, device)
	}

	return devices, "", infoTool, installTool
}

// validateUSBPairing asks idevicepair whether the phone on the cable already
// trusts this computer.
func validateUSBPairing(pairTool, udid string) bool {
	if pairTool == "" {
		return false
	}

	out, err := runInstallCommand(3*time.Second, pairTool, "-u", udid, "validate")

	return err == nil && strings.Contains(out, "SUCCESS")
}

func readInstallDeviceInfo(tool, udid string) map[string]string {
	info := make(map[string]string)

	// Most builds use "-u UDID"; some only accept "-u UDID" as the only
	// argument or "-o" for pairing. Try the full output first.
	raw, _ := runInstallCommand(5*time.Second, tool, "-u", udid)
	mergeKeyValueLines(info, raw)

	// Some builds return empty unless "-k" is supplied per key.
	for _, key := range []string{"DeviceName", "ProductName", "ProductType", "ProductVersion", "SerialNumber"} {
		if info[key] == "" {
			value, _ := runInstallCommand(3*time.Second, tool, "-u", udid, "-k", key)
			if strings.TrimSpace(value) != "" {
				info[key] = strings.TrimSpace(value)
			}
		}
	}

	// The battery lives in its own domain, and one call answers the whole domain.
	// A build that does not know -q just returns nothing.
	if info["BatteryCurrentCapacity"] == "" {
		if raw, err := runInstallCommand(3*time.Second, tool, "-u", udid, "-q", batteryDomain); err == nil {
			mergeKeyValueLines(info, raw)
		}
	}

	return info
}

// mergeKeyValueLines adds the "Key: Value" lines of an ideviceinfo dump to the
// map, so every probe can share the same parser.
func mergeKeyValueLines(info map[string]string, raw string) {
	for _, line := range strings.Split(raw, "\n") {
		if idx := strings.Index(line, ":"); idx > 0 {
			key := strings.TrimSpace(line[:idx])
			value := strings.TrimSpace(line[idx+1:])
			if key != "" && value != "" {
				info[key] = value
			}
		}
	}
}

// batteryDomain is where iOS keeps the power state of the device.
const batteryDomain = "com.apple.mobile.battery"

// parseBatteryInfo reads the charge in percent and whether the phone is on
// external power. BatteryIsCharging is true only while the charge is rising, so
// ExternalConnected is what decides "on a charger" - a full phone on a cable
// stops charging but stays connected.
func parseBatteryInfo(info map[string]string) (percent int, onPower bool) {
	if value := strings.TrimSpace(info["BatteryCurrentCapacity"]); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed >= 0 && parsed <= 100 {
			percent = parsed
		}
	}

	for _, key := range []string{"ExternalConnected", "BatteryIsCharging"} {
		if strings.EqualFold(strings.TrimSpace(info[key]), "true") {
			onPower = true
		}
	}

	return percent, onPower
}

// applyBatteryInfo copies the power state onto the device. Nothing is written
// when the phone stayed silent, so an unknown charge is not shown as 0 %.
func applyBatteryInfo(device *installDevice, info map[string]string) {
	if device == nil || info == nil {
		return
	}

	percent, onPower := parseBatteryInfo(info)
	if percent <= 0 {
		return
	}

	device.BatteryPercent = percent
	device.OnPower = onPower
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// deviceModelName maps Apple product type / product name strings to a friendly
// user-facing model label. Unknown identifiers fall back to the raw values.
func deviceModelName(productType, productName, name string) string {
	product := strings.ToLower(strings.TrimSpace(productType))
	productName = strings.TrimSpace(productName)
	name = strings.TrimSpace(name)

	byProductType := map[string]string{
		"iphone9,1":  "iPhone 7",
		"iphone9,2":  "iPhone 7 Plus",
		"iphone9,3":  "iPhone 7",
		"iphone9,4":  "iPhone 7 Plus",
		"iphone10,1": "iPhone 8",
		"iphone10,2": "iPhone 8 Plus",
		"iphone10,3": "iPhone X",
		"iphone10,4": "iPhone 8",
		"iphone10,5": "iPhone 8 Plus",
		"iphone10,6": "iPhone X",
		"iphone11,2": "iPhone XS",
		"iphone11,4": "iPhone XS Max",
		"iphone11,6": "iPhone XS Max",
		"iphone11,8": "iPhone XR",
		"iphone12,1": "iPhone 11",
		"iphone12,3": "iPhone 11 Pro",
		"iphone12,5": "iPhone 11 Pro Max",
		"iphone12,8": "iPhone SE (2nd generation)",
		"iphone13,1": "iPhone 12 mini",
		"iphone13,2": "iPhone 12",
		"iphone13,3": "iPhone 12 Pro",
		"iphone13,4": "iPhone 12 Pro Max",
		"iphone14,2": "iPhone 13 Pro",
		"iphone14,3": "iPhone 13 Pro Max",
		"iphone14,4": "iPhone 13 mini",
		"iphone14,5": "iPhone 13",
		"iphone14,7": "iPhone SE (3rd generation)",
		"iphone15,2": "iPhone 14 Pro",
		"iphone15,3": "iPhone 14 Pro Max",
		"iphone15,4": "iPhone 14",
		"iphone15,5": "iPhone 14 Plus",
		"iphone16,1": "iPhone 15 Pro",
		"iphone16,2": "iPhone 15 Pro Max",
		"iphone16,3": "iPhone 15",
		"iphone16,4": "iPhone 15 Plus",
		"iphone17,1": "iPhone 16 Pro",
		"iphone17,2": "iPhone 16 Pro Max",
		"iphone17,3": "iPhone 16",
		"iphone17,4": "iPhone 16 Plus",
		"iphone17,5": "iPhone 16e",
		"iphone1,1":  "iPhone",
		"iphone1,2":  "iPhone 3G",
		"iphone2,1":  "iPhone 3GS",
		"iphone3,1":  "iPhone 4",
		"iphone3,2":  "iPhone 4",
		"iphone3,3":  "iPhone 4 CDMA",
		"iphone4,1":  "iPhone 4S",
		"iphone5,1":  "iPhone 5",
		"iphone5,2":  "iPhone 5",
		"iphone5,3":  "iPhone 5c",
		"iphone5,4":  "iPhone 5c",
		"iphone6,1":  "iPhone 5s",
		"iphone6,2":  "iPhone 5s",
		"iphone7,1":  "iPhone 6 Plus",
		"iphone7,2":  "iPhone 6",
		"iphone8,1":  "iPhone 6s",
		"iphone8,2":  "iPhone 6s Plus",
		"iphone8,4":  "iPhone SE (1st generation)",
	}

	if product != "" {
		// ProductType is the hardware identifier; trust it before the often
		// user-renamed DeviceName (e.g. iPhone9,3 -> "iPhone 7").
		if model, ok := byProductType[product]; ok {
			return model
		}

		if strings.HasPrefix(product, "ipad") || strings.HasPrefix(product, "iphone") ||
			strings.HasPrefix(product, "watch") || strings.HasPrefix(product, "appletv") {
			if productName != "" {
				return productName
			}
			return strings.ToUpper(productType)
		}
	}

	if productName != "" {
		return productName
	}

	return name
}

// checkAppleMobileDeviceSupport reports whether the USB driver/service required
// to talk to iOS devices over Windows is installed. On macOS/Linux it is
// considered already available because libimobiledevice does not need it.
func checkAppleMobileDeviceSupport() map[string]interface{} {
	if runtime.GOOS != "windows" {
		return map[string]interface{}{
			"installed":   true,
			"required":    false,
			"message":     "Проверка драйвера Apple Mobile Device Support требуется только на Windows.",
			"downloadUrl": "",
		}
	}

	var paths []string
	programFiles := os.Getenv("ProgramFiles")
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	programFilesX86 := os.Getenv("ProgramFiles(x86)")
	if programFilesX86 == "" {
		programFilesX86 = `C:\Program Files (x86)`
	}

	common64 := filepath.Join(programFiles, "Common Files", "Apple", "Mobile Device Support")
	common86 := filepath.Join(programFilesX86, "Common Files", "Apple", "Mobile Device Support")
	itunes64 := filepath.Join(programFiles, "iTunes", "iTunes.exe")
	itunes86 := filepath.Join(programFilesX86, "iTunes", "iTunes.exe")

	paths = append(paths,
		filepath.Join(common64, "MobileDevice.dll"),
		filepath.Join(common64, "drivers", "usbaapl64.sys"),
		filepath.Join(common64, "usbaapl64.sys"),
		filepath.Join(common86, "MobileDevice.dll"),
		filepath.Join(common86, "drivers", "usbaapl64.sys"),
		filepath.Join(common86, "usbaapl64.sys"),
		itunes64,
		itunes86,
	)

	foundPath := ""
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			foundPath = p
			break
		}
	}

	// Also check the Apple Mobile Device service (newer iTunes still installs
	// "Apple Mobile Device Service").
	serviceInstalled := false
	for _, service := range []string{"Apple Mobile Device Service", "Apple Mobile Device"} {
		if _, ok := queryWindowsService(service); ok {
			serviceInstalled = true
			break
		}
	}

	installed := foundPath != "" || serviceInstalled

	return map[string]interface{}{
		"installed":   installed,
		"required":    true,
		"path":        foundPath,
		"service":     serviceInstalled,
		"message":     "Драйвер и служба Apple Mobile Device Support не найдены. Установите iTunes (встроенный Apple Mobile Device Support) или обновите драйвер USB.",
		"downloadUrl": "https://support.apple.com/en-us/HT210384",
		"itunesUrl":   "https://www.apple.com/itunes/",
	}
}

func queryWindowsService(service string) (string, bool) {
	out, err := runInstallCommand(2*time.Second, "sc", "query", service)
	if err != nil {
		// sc may exit non-zero for "not found"; that is fine.
		return "", false
	}
	return out, strings.Contains(strings.ToLower(out), "running") || strings.Contains(strings.ToLower(out), "stopped")
}

func handleAPIInstallDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	devices, listErr, infoTool, installerTool := listInstallDevices()

	listTool := findDeviceListTool()
	pairTool := findPairTool()

	// Network devices are appended after the USB ones. When network discovery is
	// unavailable (old idevice_id, no usbmuxd) the list simply stays as it was and
	// the hint in the response explains why.
	networkDevices, networkListErr := detectNetworkDevices(listTool, infoTool, pairTool)
	devices = append(devices, networkDevices...)

	// An Apple TV on tvOS 26+ only pairs through RemotePairing, which the local
	// tools cannot read, so Xcode's devicectl is asked for those separately.
	coreDevices, coreDeviceErr := listCoreDeviceDevices()
	devices = append(devices, coreDevices...)

	// A set-top box that waits for a CoreDevice pairing may be missing from
	// devicectl's list altogether: it only knows devices it holds a record for.
	// The box does say so in the air, so the card that can pair it comes from
	// there - and the phantom that named the same television is dropped with it,
	// so one box never shows as two cards.
	if shouldBrowsePairableSetTopBoxes(devices) {
		if cards := pairableCoreDeviceCards(devices); len(cards) > 0 {
			devices = append(supersedeClassicSetTopBoxPhantoms(devices, cards), cards...)
		}
	}

	devices = dropClassicSetTopBoxPhantoms(mergeInstallDevices(devices))

	networkSupport := networkSupportTools(networkListErr)
	coreDeviceAvailable := len(coreDevices) > 0 || coreDeviceErr == ""

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"devices": devices,
		"tools": []installTool{
			{Name: "idevice_id", Path: listTool, Found: listTool != "", Kind: "list"},
			{Name: "idevicedeviceinfo", Path: findDeviceInfoTool(), Found: findDeviceInfoTool() != "", Kind: "info"},
			{Name: "ideviceinstaller", Path: installerTool, Found: installerTool != "", Kind: "install"},
			{Name: "idevicepair", Path: pairTool, Found: pairTool != "", Kind: "pair"},
		},
		"driver":    checkAppleMobileDeviceSupport(),
		"listError": listErr,
		"hostOS":    runtime.GOOS,
		// The install tab offers to turn the discovery shim on when it is off:
		// without it a phone on iOS 17+ is missing from the list with no reason.
		"netmuxd":        netmuxdStatusNow(),
		"infoTool":       infoTool,
		"installTool":    installerTool,
		"toolsAvailable": installerTool != "" || coreDeviceAvailable,
		"network":        networkSupport,
		// devicectl is Xcode's device client: the only route to an Apple TV on
		// tvOS 26+, and the reason an install button can be offered on a Mac
		// without libimobiledevice.
		"devicectl": map[string]interface{}{
			"available": coreDeviceAvailable,
			"devices":   len(coreDevices),
			"error":     coreDeviceErr,
		},
	})
}

// dropClassicSetTopBoxPhantoms removes the identifier a set-top box advertises
// while it waits in pairing mode, once CoreDevice already lists the box itself.
// The two entries carry different identifiers, so merging cannot collapse them,
// and the classic one is a dead end on tvOS 26.4+: clicking it can only produce
// "Pairing is not possible over this connection", because the pairing it belongs
// to no longer completes. CoreDevice paired the box already, so the phantom is
// dropped instead of offered.
func dropClassicSetTopBoxPhantoms(devices []installDevice) []installDevice {
	coreDeviceSetTopBox := false

	for _, device := range devices {
		if device.CoreDevice && strings.EqualFold(strings.TrimSpace(device.Platform), "tvos") {
			coreDeviceSetTopBox = true

			break
		}
	}

	if !coreDeviceSetTopBox {
		return devices
	}

	kept := make([]installDevice, 0, len(devices))

	for _, device := range devices {
		if device.CoreDevice || !classicSetTopBoxUDID(device.UDID) {
			kept = append(kept, device)
		}
	}

	return kept
}

// mergeInstallDevices collapses the same phone listed twice - once by the mux,
// once over the network - into a single card that carries both badges. The
// fields the copies disagree on are filled from whichever copy knows them.
func mergeInstallDevices(devices []installDevice) []installDevice {
	merged := make([]installDevice, 0, len(devices))
	seen := make(map[string]int, len(devices))

	for _, device := range devices {
		device.USB = !device.Network
		device.Wireless = device.Network

		at, found := seen[device.UDID]
		if !found {
			seen[device.UDID] = len(merged)
			merged = append(merged, device)

			continue
		}

		base := &merged[at]
		base.USB = base.USB || device.USB
		base.Wireless = base.Wireless || device.Wireless
		base.Paired = base.Paired || device.Paired
		base.OnPower = base.OnPower || device.OnPower
		// A set-top box that devicectl knows stays a devicectl device even when
		// the mux happened to list it too: that is the path an install works on.
		base.CoreDevice = base.CoreDevice || device.CoreDevice

		if base.Name == "" {
			base.Name = device.Name
		}

		if base.ProductType == "" {
			base.ProductType = device.ProductType
		}

		if base.ProductName == "" {
			base.ProductName = device.ProductName
		}

		if base.ModelName == "" {
			base.ModelName = device.ModelName
		}

		if base.ProductVersion == "" {
			base.ProductVersion = device.ProductVersion
		}

		if base.SerialNumber == "" {
			base.SerialNumber = device.SerialNumber
		}

		if base.Platform == "" {
			base.Platform = device.Platform
		}

		if base.BatteryPercent == 0 {
			base.BatteryPercent = device.BatteryPercent
		}
	}

	return merged
}

// installUploadMemory limits the amount of an IPA kept in RAM before it is
// streamed to a temporary file on disk.
const installUploadMemory = 64 << 20

func handleAPIInstallUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	if err := r.ParseMultipartForm(installUploadMemory); err != nil {
		jsonError(w, http.StatusBadRequest, fmt.Sprintf("failed to parse upload: %v", err))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	udid := strings.TrimSpace(r.FormValue("udid"))
	deviceName := strings.TrimSpace(r.FormValue("deviceName"))
	// A device reached over Wi-Fi needs ideviceinstaller -n; USB is the default.
	network := isTruthyFormValue(r.FormValue("network"))
	if udid == "" {
		jsonError(w, http.StatusBadRequest, "device UDID is required")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		jsonError(w, http.StatusBadRequest, "an .ipa file is required")
		return
	}
	defer file.Close()

	if !strings.EqualFold(filepath.Ext(header.Filename), ".ipa") {
		jsonError(w, http.StatusBadRequest, "only .ipa files can be installed")
		return
	}

	installer := findInstallTool()
	// An Apple TV that Xcode controls needs no libimobiledevice at all: devicectl
	// carries the pairing and the installer instead.
	coreDevice := isCoreDeviceUDID(udid)
	if installer == "" && !coreDevice {
		jsonError(w, http.StatusServiceUnavailable,
			"ideviceinstaller is not installed. Install libimobiledevice (e.g. on macOS: brew install libimobiledevice, on Windows: iDevice Suite / libimobiledevice Windows build) and reconnect the device.")
		return
	}

	dir := filepath.Join(os.TempDir(), "ipatool-gui-installs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to create upload directory: %v", err))
		return
	}

	tmp, err := os.CreateTemp(dir, "install-*.ipa")
	if err != nil {
		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to create temporary file: %v", err))
		return
	}
	finalPath := tmp.Name()

	if _, err := io.Copy(tmp, file); err != nil {
		_ = tmp.Close()
		_ = os.Remove(finalPath)
		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to save uploaded file: %v", err))
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(finalPath)
		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to close uploaded file: %v", err))
		return
	}

	job := &installJob{
		ID:         uniqueID("install_"),
		UDID:       udid,
		DeviceName: deviceName,
		Network:    network || coreDevice,
		FileName:   filepath.Base(header.Filename),
		FilePath:   finalPath,
		CoreDevice: coreDevice,
		Status:     "queued",
		CreatedAt:  time.Now().Unix(),
	}
	installJobs.add(job)

	// The queue runs one install per device, so a second upload waits instead of
	// fighting the first one for lockdownd.
	enqueueInstall(job, installer, udid, network || coreDevice)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":       true,
		"jobId":         job.ID,
		"queuePosition": installQueuePosition(job.ID),
	})
}

// A second install over Wi-Fi fails more often than the first one: a phone that
// has just finished an install leaves the network for a moment (the screen
// locks, the radio sleeps), and an ideviceinstaller started right then finds no
// device and exits with "exit status 1". The queue therefore waits for the
// device before a network install, and gives a failed one a second run instead
// of reporting that status to the user.
const (
	// installDeviceWaitEnv shortens or lengthens the wait, for a phone that is
	// slow to come back.
	installDeviceWaitEnv     = "IPATOOL_INSTALL_WAIT"
	installDeviceWaitDefault = 90 * time.Second
)

// These two are variables so the tests do not have to wait for seconds.
var (
	installDevicePollEvery = 2 * time.Second
	installRetryDelay      = 3 * time.Second
)

// installDeviceWait is how long a network install waits for its phone.
func installDeviceWait() time.Duration {
	raw := strings.TrimSpace(os.Getenv(installDeviceWaitEnv))
	if raw != "" {
		if value, err := time.ParseDuration(raw); err == nil && value > 0 {
			return value
		}
	}

	return installDeviceWaitDefault
}

// executeInstallJobContext runs ideviceinstaller for one job. Cancelling ctx
// kills the process, which is what the install queue does when the user drops a
// job that is already running.
func executeInstallJobContext(ctx context.Context, job *installJob, installer, udid string, network bool) {
	// An Apple TV pairs through RemotePairing, which leaves no lockdown record
	// this host can read: ideviceinstaller would report "no device" no matter how
	// long it waited, so Xcode installs to it instead.
	if job.CoreDevice {
		executeCoreDeviceInstallJob(ctx, job)

		return
	}

	wireless := network || deviceAnswersOverNetwork(udid)

	// A package from the library keeps the app's name, and the Windows installer
	// cannot open a name with non-ASCII characters (see gui_install_path.go).
	// Falling back to the original path keeps a failing copy from blocking an
	// install that would have worked anyway.
	installPath := job.FilePath
	if path, cleanup, err := libraryInstallPath(job.FilePath, runtime.GOOS == "windows"); err == nil {
		installPath = path
		defer cleanup()
	}

	message := "Подключение и установка .IPA на устройство..."
	if wireless {
		message = "Подключение по Wi-Fi и установка .IPA..."
	}
	installJobs.update(job.ID, func(j *installJob) {
		j.Status = "installing"
		j.Message = message
	})

	// The request's network flag only says which card the user pressed: a phone
	// that is also reachable over Wi-Fi appears in the mux list as well, and then
	// the library's own entry is the wired-looking one. The network list above
	// already told whether that is the case, so the wait and the retry cover
	// those installs too - they run over the air just the same.
	deviceSeen := true
	if wireless {
		deviceSeen = waitForInstallDevice(ctx, job, udid)
	}

	log, err := runInstallAttempt(ctx, job, installer, udid, network, installPath)
	attempts := 1

	if err != nil && wireless && ctx.Err() == nil {
		installJobs.update(job.ID, func(j *installJob) {
			j.Message = "Установка по Wi-Fi прервалась — ждём телефон и пробуем ещё раз…"
		})

		if sleepInstallDelay(ctx, installRetryDelay) && waitForInstallDevice(ctx, job, udid) {
			attempts = 2

			firstLog := log
			retryLog, retryErr := runInstallAttempt(ctx, job, installer, udid, network, installPath)
			log = firstLog + "\n--- повторная попытка ---\n" + retryLog
			err = retryErr
		}
	}

	if !job.KeepFile {
		_ = os.Remove(job.FilePath)
	}

	// Read the full log before acquiring the tracker lock to avoid holding two
	// locks at once while the writer may still be emitting data.
	installJobs.update(job.ID, func(j *installJob) {
		j.Log = log
		if err != nil {
			j.Status = "error"
			j.Message = "Ошибка установки"
			j.Error = installFailureText(err, log, attempts, wireless, deviceSeen)

			return
		}
		j.Status = "completed"
		j.Progress = 100.0
		j.Message = "Приложение успешно установлено"
	})
}

// runInstallAttempt runs the installer once and returns everything it printed.
func runInstallAttempt(ctx context.Context, job *installJob, installer, udid string, network bool, path string) (string, error) {
	cmd := exec.CommandContext(ctx, installer, buildInstallArgs(udid, network, path)...)
	cmd.Env = append(os.Environ(), toolEnv()...)
	// A cancelled install kills the process; without a limit Run could block on
	// the pipes of a child that refuses to die.
	cmd.WaitDelay = 5 * time.Second

	writer := &installLogWriter{
		jobID: job.ID,
	}
	cmd.Stdout = writer
	cmd.Stderr = writer

	err := cmd.Run()

	return writer.String(), err
}

// waitForInstallDevice waits until the phone answers over the network, so a
// network install is not started against a device that just fell off the Wi-Fi.
// It reports whether the phone was seen; a host without idevice_id cannot tell,
// and then the installer gets its chance anyway.
func waitForInstallDevice(ctx context.Context, job *installJob, udid string) bool {
	tool := findDeviceListTool()
	if tool == "" {
		return true
	}

	// The first probe also answers a different question: can this build of
	// idevice_id list network devices at all? A build without the switch fails
	// instead of printing an empty list, and waiting for it would only delay the
	// install that the installer can still attempt.
	first := probeNetworkDevices(tool)
	if len(first.UDIDs) == 0 && first.Err != "" {
		return true
	}

	if containsUDID(first.UDIDs, udid) {
		return true
	}

	deadline := time.Now().Add(installDeviceWait())
	warned := false

	for {
		udids, _ := networkDeviceUDIDs(tool)
		if containsUDID(udids, udid) {
			return true
		}

		if !warned {
			warned = true

			installJobs.update(job.ID, func(j *installJob) {
				j.Message = "Телефон не виден в Wi-Fi — ждём, пока он вернётся…"
			})
		}

		if ctx.Err() != nil || time.Now().After(deadline) {
			return false
		}

		if !sleepInstallDelay(ctx, installDevicePollEvery) {
			return false
		}
	}
}

// deviceAnswersOverNetwork reports whether the phone is reachable over Wi-Fi
// right now, whatever the UI called its transport.
func deviceAnswersOverNetwork(udid string) bool {
	if strings.TrimSpace(udid) == "" {
		return false
	}

	tool := findDeviceListTool()
	if tool == "" {
		return false
	}

	udids, _ := networkDeviceUDIDs(tool)

	return containsUDID(udids, udid)
}

// containsUDID reports whether the list holds this device.
func containsUDID(udids []string, udid string) bool {
	for _, candidate := range udids {
		if candidate == udid {
			return true
		}
	}

	return false
}

// sleepInstallDelay waits, unless the job is cancelled in the meantime.
func sleepInstallDelay(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// installFailureText says why an install failed. "exit status 1" alone tells
// nobody anything, so the last line the tool printed wins: it names the missing
// device, the refused pairing or the reason the phone gave.
func installFailureText(err error, log string, attempts int, network, deviceSeen bool) string {
	if network && !deviceSeen {
		return fmt.Sprintf(
			"Телефон не появился в Wi-Fi за %s — разблокируйте его или поставьте на зарядку и повторите установку",
			formatInstallTimeout(installDeviceWait()),
		)
	}

	if line := lastInstallErrorLine(log); line != "" {
		if attempts > 1 {
			return fmt.Sprintf("%s (после %d попыток)", line, attempts)
		}

		return line
	}

	if attempts > 1 {
		return fmt.Sprintf("%s (после %d попыток)", err.Error(), attempts)
	}

	return err.Error()
}

// lastInstallErrorLine is the last line the installer wrote that looks like a
// message rather than a progress step, or the last non-empty line when it wrote
// nothing else.
func lastInstallErrorLine(log string) string {
	lines := strings.Split(log, "\n")

	last := ""

	for _, raw := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "\r"))
		if line == "" || strings.HasPrefix(line, "Install: ") {
			continue
		}

		last = line

		if strings.HasPrefix(strings.ToUpper(line), "ERROR") {
			return line
		}
	}

	return last
}

// installLogWriter accumulates command output and copies the latest line to the
// job message so the GUI can show simple, non-blocking install progress.
type installLogWriter struct {
	jobID string
	mu    sync.Mutex
	buf   strings.Builder
}

func (w *installLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Write(p)
	lines := strings.Split(w.buf.String(), "\n")
	line := ""
	if len(lines) > 0 {
		line = strings.TrimSpace(lines[len(lines)-1])
		// ideviceinstaller uses carriage returns for in-place progress updates.
		if parts := strings.Split(line, "\r"); len(parts) > 1 {
			line = strings.TrimSpace(parts[len(parts)-1])
		}
	}
	log := w.buf.String()
	w.mu.Unlock()

	installJobs.update(w.jobID, func(j *installJob) {
		j.Log = log
		if line != "" && j.Status != "completed" && j.Status != "error" {
			j.Message = line
		}
	})
	return len(p), nil
}

func (w *installLogWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func handleAPIInstallStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jobID := r.URL.Query().Get("jobId")
	if jobID == "" {
		jsonError(w, http.StatusBadRequest, "jobId is required")
		return
	}

	job, found := installJobs.get(jobID)
	if !found {
		jsonError(w, http.StatusNotFound, "install job not found")
		return
	}

	job.QueuePosition = installQueuePosition(job.ID)

	jsonResponse(w, http.StatusOK, job)
}
