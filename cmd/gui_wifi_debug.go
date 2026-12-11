package cmd

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Wi-Fi diagnostics
//
// "The phone is not found over Wi-Fi" has very different causes: the device does
// not advertise itself (Wi-Fi sync off, wrong subnet), the mDNS responder is not
// running (Bonjour on Windows/macOS, Avahi on Linux), the bundled idevice_id
// predates the network switch, or the host is simply not paired with the device
// yet. The GUI cannot guess which one it is, so this endpoint runs every step by
// hand and returns the raw output; the browser shows it behind the "why is my
// device not listed over Wi-Fi" button.

// wifiDebugCheck is one link of the chain, with an id the browser translates.
type wifiDebugCheck struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// wifiDebugDevice is one network device with the raw probe results.
type wifiDebugDevice struct {
	UDID       string `json:"udid"`
	Paired     bool   `json:"paired"`
	PairOutput string `json:"pairOutput,omitempty"`
	InfoOutput string `json:"infoOutput,omitempty"`
}

// wifiDebugReport explains why the network part of the device list is empty (or
// partial): the tools that were used, the exact command output and the checks
// the GUI can make on its own.
type wifiDebugReport struct {
	Success      bool              `json:"success"`
	HostOS       string            `json:"hostOS"`
	Tools        map[string]string `json:"tools"`
	NetworkFlags map[string]bool   `json:"networkFlags"`
	ListCommand  string            `json:"listCommand"`
	ListOutput   string            `json:"listOutput,omitempty"`
	ListError    string            `json:"listError,omitempty"`
	// BrowseCommand/BrowseOutput show what the phone advertises on the network:
	// no advertisement at all means Wi-Fi sync is off, not a broken tool.
	BrowseCommand string            `json:"browseCommand,omitempty"`
	BrowseOutput  string            `json:"browseOutput,omitempty"`
	Advertised    int               `json:"advertised"`
	Attempts      []string          `json:"attempts"`
	Devices       []wifiDebugDevice `json:"devices"`
	Checks        []wifiDebugCheck  `json:"checks"`
}

// handleAPIWifiDebug reports what the Wi-Fi discovery does on this machine.
func handleAPIWifiDebug(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, buildWifiDebugReport())
}

func buildWifiDebugReport() wifiDebugReport {
	listTool := findDeviceListTool()
	infoTool := findDeviceInfoTool()
	installTool := findInstallTool()
	pairTool := findPairTool()

	report := wifiDebugReport{
		Success: true,
		HostOS:  runtime.GOOS,
		Tools: map[string]string{
			"idevice_id":        listTool,
			"idevicedeviceinfo": infoTool,
			"ideviceinstaller":  installTool,
			"idevicepair":       pairTool,
		},
		NetworkFlags: map[string]bool{
			"idevice_id":       supportsNetworkSwitch(listTool),
			"ideviceinstaller": toolSupportsFlag(installTool, "--network"),
			"idevicepair":      supportsPairNetworkSwitch(pairTool),
		},
		Attempts: []string{},
		Devices:  []wifiDebugDevice{},
		Checks:   []wifiDebugCheck{},
	}

	// 1. Are the tools there at all?
	missing := []string{}
	for _, tool := range []struct {
		name string
		path string
	}{
		{name: "idevice_id", path: listTool},
		{name: "idevicedeviceinfo", path: infoTool},
		{name: "ideviceinstaller", path: installTool},
		{name: "idevicepair", path: pairTool},
	} {
		if tool.path == "" {
			missing = append(missing, tool.name)
		}
	}

	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_tools",
		OK:     len(missing) == 0,
		Detail: strings.Join(missing, ", "),
	})

	// 2. Can this build of idevice_id list network devices?
	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_network_flag",
		OK:     report.NetworkFlags["idevice_id"],
		Detail: listTool,
	})

	// 3. Is there an mDNS responder to hear the device announce itself?
	report.Checks = append(report.Checks, mdnsResponderCheck())

	// 3b. Does the phone announce itself as _apple-mobdev2._tcp? Without that
	// advertisement no tool can find it, whatever the rest of the setup is.
	browse := browseDeviceAdvertisements()
	report.BrowseCommand = browse.Command
	report.BrowseOutput = browse.Output
	report.Advertised = browse.Advertised
	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_advert",
		OK:     browse.Advertised > 0,
		Detail: browse.Detail,
	})

	// 4. What does the tool actually answer?
	result := probeNetworkDevices(listTool)

	report.ListCommand = "idevice_id -n"
	if result.Tool != "" && result.Tool != listTool {
		report.ListCommand = fmt.Sprintf("idevice_id -n (%s)", result.Tool)
	}

	report.ListOutput = result.Output
	report.ListError = result.Err
	report.Attempts = networkListCandidates(listTool)

	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_devices",
		OK:     len(result.UDIDs) > 0,
		Detail: result.Tool,
	})

	// 5. Is this host paired with the devices it can see? An unpaired device is
	// listed but answers nothing, which looks exactly like "not found".
	paired := 0
	for _, udid := range result.UDIDs {
		device := wifiDebugDevice{UDID: udid}

		if pairTool != "" {
			out, err := runInstallCommand(pairValidateTimeout, pairTool, "-n", "-u", udid, "validate")
			device.PairOutput = strings.TrimSpace(out)
			device.Paired = err == nil && strings.Contains(out, "SUCCESS")
		}

		if infoTool != "" {
			out, _ := runInstallCommand(networkInfoTimeout, infoTool, "-n", "-u", udid)
			lines := strings.Split(strings.TrimSpace(out), "\n")
			if len(lines) > 12 {
				lines = lines[:12]
			}

			device.InfoOutput = strings.TrimSpace(strings.Join(lines, "\n"))
		}

		if device.Paired {
			paired++
		}

		report.Devices = append(report.Devices, device)
	}

	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_pairing",
		OK:     paired > 0,
		Detail: fmt.Sprintf("%d/%d", paired, len(result.UDIDs)),
	})

	return report
}

// mdnsBrowseResult is what the Bonjour browser saw on the network.
type mdnsBrowseResult struct {
	Command    string
	Output     string
	Advertised int
	Detail     string
}

// browseDeviceAdvertisements looks for the _apple-mobdev2._tcp service the phone
// publishes once "sync over Wi-Fi" is enabled for this computer. The browser runs
// forever, so it is stopped after a few seconds; the services found until then
// are exactly the devices the tools could reach.
func browseDeviceAdvertisements() mdnsBrowseResult {
	const service = "_apple-mobdev2._tcp"

	tool := findMDNSBrowser()
	if tool == "" {
		return mdnsBrowseResult{Detail: "dns-sd not found"}
	}

	result := mdnsBrowseResult{Command: "dns-sd -B " + service}

	// The discovery window is deliberately short: the advertisement repeats
	// every second, so three seconds are more than one full announcement.
	raw, _ := runInstallCommand(3*time.Second, tool, "-B", service, "local")
	result.Output = strings.TrimSpace(raw)

	for _, line := range strings.Split(result.Output, "\n") {
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "_apple-mobdev2._tcp") || !strings.Contains(lower, "add") {
			continue
		}

		result.Advertised++
	}

	if result.Advertised == 0 {
		result.Detail = "no advertisement"
	} else {
		result.Detail = fmt.Sprintf("%d", result.Advertised)
	}

	return result
}

// findMDNSBrowser returns the Bonjour command line browser: dns-sd ships with
// iTunes on Windows and with macOS itself.
func findMDNSBrowser() string {
	if path := os.Getenv("IPATOOL_DNSSD"); path != "" {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	candidates := []string{}

	if runtime.GOOS == "windows" {
		candidates = append(candidates,
			`C:\Program Files\Bonjour\dns-sd.exe`,
			`C:\Program Files (x86)\Bonjour\dns-sd.exe`,
			`C:\Windows\System32\dns-sd.exe`,
		)
	} else {
		candidates = append(candidates, "/usr/bin/dns-sd", "/usr/sbin/dns-sd")
	}

	for _, name := range []string{"dns-sd", "dns-sd.exe"} {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			candidates = append(candidates, path)
		}
	}

	for _, path := range candidates {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	return ""
}

// supportsNetworkSwitch reports whether a tool advertises the network switch,
// looking at the short option too because not every build prints long ones.
func supportsNetworkSwitch(tool string) bool {
	if tool == "" {
		return false
	}

	help := toolHelp(tool)
	if help == "" {
		return false
	}

	return helpMentionsFlag(help, "--network") || helpMentionsFlag(help, "-n")
}

// supportsPairNetworkSwitch reports whether idevicepair can talk to a device on
// the network; the parse is shared with the pairing UI.
func supportsPairNetworkSwitch(tool string) bool {
	if tool == "" {
		return false
	}

	network, _ := parsePairToolHelp(toolHelp(tool))
	return network
}

// helpMentionsFlag matches a switch in a usage text. Options are listed as
// "-n, --network" or "--network=UDID", so the flag is compared as a whole word:
// "-n" matches the first form and never "-nodeps".
func helpMentionsFlag(help, flag string) bool {
	for _, line := range strings.Split(help, "\n") {
		fields := strings.FieldsFunc(line, func(r rune) bool {
			return r == ' ' || r == '\t' || r == ',' || r == '='
		})

		for _, field := range fields {
			if field == flag {
				return true
			}
		}
	}

	return false
}

// mdnsResponderCheck looks for the mDNS responder that carries the "this device
// is on Wi-Fi" advertisement. Without it no tool can see network devices.
func mdnsResponderCheck() wifiDebugCheck {
	check := wifiDebugCheck{ID: "wifi_check_mdns"}

	switch runtime.GOOS {
	case "windows":
		states := []string{}
		for _, service := range []string{"Bonjour Service", "Apple Mobile Device Service"} {
			out, _ := runInstallCommand(2*time.Second, "sc", "query", service)
			state := "not installed"
			lower := strings.ToLower(out)
			if strings.Contains(lower, "running") {
				state = "running"
				if strings.Contains(service, "Bonjour") {
					check.OK = true
				}
			} else if strings.Contains(lower, "stopped") {
				state = "stopped"
			}

			states = append(states, fmt.Sprintf("%s: %s", service, state))
		}

		check.Detail = strings.Join(states, "; ")
		if !check.OK {
			check.Detail += " (Bonjour comes with iTunes)"
		}

		return check
	case "darwin":
		for _, path := range []string{"/usr/bin/dns-sd", "/usr/sbin/dns-sd"} {
			if _, err := os.Stat(path); err == nil {
				check.OK = true
				check.Detail = path

				return check
			}
		}

		check.Detail = "dns-sd not found"

		return check
	default:
		path, err := exec.LookPath("avahi-daemon")
		if err != nil {
			check.Detail = "avahi-daemon not found"

			return check
		}

		if err := exec.Command("systemctl", "is-active", "--quiet", "avahi-daemon").Run(); err == nil {
			check.OK = true
			check.Detail = path + " (active)"

			return check
		}

		check.Detail = path + " (not active)"

		return check
	}
}
