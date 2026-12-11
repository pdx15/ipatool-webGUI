package cmd

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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
	BrowseCommand string `json:"browseCommand,omitempty"`
	BrowseOutput  string `json:"browseOutput,omitempty"`
	Advertised    int    `json:"advertised"`
	// The advertised service resolves to <UDID>.<service>:<port>; listing that
	// address shows whether the network publishes IPv4 for the device, which is
	// what the tools connect to.
	LookupCommand  string   `json:"lookupCommand,omitempty"`
	LookupOutput   string   `json:"lookupOutput,omitempty"`
	ResolveHost    string   `json:"resolveHost,omitempty"`
	ResolvePort    string   `json:"resolvePort,omitempty"`
	AddressCommand string   `json:"addressCommand,omitempty"`
	AddressOutput  string   `json:"addressOutput,omitempty"`
	IPv4           []string `json:"ipv4,omitempty"`
	// ToolDebug is the output of "idevice_id -d -n": it shows whether the build
	// actually runs an mDNS scan or silently does nothing.
	ToolDebug string `json:"toolDebug,omitempty"`
	// ToolBackend describes what the idevice_id binary contains and whether the
	// DNS-SD library it would load is anywhere on disk.
	ToolBackend toolBackend `json:"toolBackend"`
	// LocalList is the plain "idevice_id -l" answer: Apple's own service can expose
	// a Wi-Fi device through the local mux, which makes it installable without any
	// network support in the tools.
	LocalList string            `json:"localList,omitempty"`
	Attempts  []string          `json:"attempts"`
	Devices   []wifiDebugDevice `json:"devices"`
	Checks    []wifiDebugCheck  `json:"checks"`
	// Verdict is the single actionable line shown above the checklist: eleven
	// green ticks are useless if none of them says what to do next.
	Verdict wifiDebugVerdict `json:"verdict"`
}

// wifiDebugVerdict names the broken link and what to fix.
type wifiDebugVerdict struct {
	ID     string `json:"id"`
	Detail string `json:"detail,omitempty"`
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

	// 3c. Resolve the advertisement: the service target carries the UDID and the
	// port, and the address record tells whether IPv4 exists on this network.
	resolve := resolveAdvertisement(browse.Instance)
	report.LookupCommand = resolve.LookupCommand
	report.LookupOutput = resolve.LookupOutput
	report.ResolveHost = resolve.Host
	report.ResolvePort = resolve.Port
	report.AddressCommand = resolve.AddressCommand
	report.AddressOutput = resolve.AddressOutput
	report.IPv4 = resolve.IPv4

	hostDetail := resolve.Host
	if resolve.Port != "" {
		hostDetail = resolve.Host + ":" + resolve.Port
	}

	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_advert_host",
		OK:     resolve.Host != "",
		Detail: hostDetail,
	})

	ipv4Detail := "no IPv4 address"
	if len(resolve.IPv4) > 0 {
		ipv4Detail = strings.Join(resolve.IPv4, ", ")
	}

	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_advert_ipv4",
		OK:     len(resolve.IPv4) > 0,
		Detail: ipv4Detail,
	})

	// 3d. What does the tool itself do when asked with debug logging? A build
	// without the mDNS backend prints nothing and lists nothing, which looks
	// exactly like an empty network.
	toolDebug := probeNetworkListDebug(listTool)
	report.ToolDebug = toolDebug.Output
	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_tool_mdns",
		OK:     toolDebug.HasMDNS,
		Detail: toolDebug.Detail,
	})

	// 3e. What is inside the tool binary and can it load a DNS-SD library at all?
	backend := inspectNetworkBackend(listTool)
	report.ToolBackend = backend
	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_tool_backend",
		OK:     backend.HasScanCode,
		Detail: backend.Detail,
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

	// 4b. Apple's own service may already expose the Wi-Fi device through the
	// local mux, in which case the tools reach it without any network switch.
	localRaw, _ := runInstallCommand(networkListTimeout, chooseNetworkTool(listTool), "-l")
	report.LocalList = strings.TrimSpace(localRaw)
	localUDIDs := parseDeviceUDIDList(report.LocalList)
	localDetail := strings.Join(localUDIDs, ", ")
	if localDetail == "" {
		// An empty line would look like a rendering bug; "0" says the list is empty.
		localDetail = "0"
	}

	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_local_list",
		OK:     len(localUDIDs) > 0,
		Detail: localDetail,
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

	report.Verdict = wifiDebugVerdictFor(report)

	return report
}

// wifiDebugVerdictFor reduces the checklist to the first thing worth fixing. The
// order matters: a missing binary explains more than an empty list, and a phone
// that Apple's own service already exposes makes the network scan irrelevant.
func wifiDebugVerdictFor(report wifiDebugReport) wifiDebugVerdict {
	checks := map[string]wifiDebugCheck{}
	for _, check := range report.Checks {
		checks[check.ID] = check
	}

	if check, ok := checks["wifi_check_tools"]; ok && !check.OK {
		return wifiDebugVerdict{ID: "wifi_verdict_tools", Detail: check.Detail}
	}

	if check, ok := checks["wifi_check_devices"]; ok && check.OK {
		if pairing, ok := checks["wifi_check_pairing"]; ok && !pairing.OK {
			return wifiDebugVerdict{ID: "wifi_verdict_pairing", Detail: pairing.Detail}
		}

		return wifiDebugVerdict{ID: "wifi_verdict_ok"}
	}

	// Apple's own service reaches the device over Wi-Fi, so the install path works
	// without any network support in the bundled tools.
	if check, ok := checks["wifi_check_local_list"]; ok && check.OK {
		return wifiDebugVerdict{ID: "wifi_verdict_local"}
	}

	if check, ok := checks["wifi_check_tool_backend"]; ok && !check.OK {
		return wifiDebugVerdict{ID: "wifi_verdict_no_scan", Detail: report.ToolBackend.Tool}
	}

	if check, ok := checks["wifi_check_advert"]; ok && !check.OK {
		return wifiDebugVerdict{ID: "wifi_verdict_no_advert"}
	}

	return wifiDebugVerdict{ID: "wifi_verdict_no_devices"}
}

// mdnsBrowseResult is what the Bonjour browser saw on the network.
type mdnsBrowseResult struct {
	Command    string
	Output     string
	Advertised int
	// Instance is the service instance name the resolve step needs.
	Instance string
	Detail   string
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
		if result.Instance == "" {
			if instance := parseAdvertisementInstance(line); instance != "" {
				result.Instance = instance
			}
		}
	}

	if result.Advertised == 0 {
		result.Detail = "no advertisement"
	} else {
		result.Detail = fmt.Sprintf("%d", result.Advertised)
	}

	return result
}

// parseAdvertisementInstance pulls the instance name out of a dns-sd browse line,
// e.g. "... Add 2 5 local. _apple-mobdev2._tcp. ac:1f:74:3d:a6:c6@fe80::1".
func parseAdvertisementInstance(line string) string {
	const service = "_apple-mobdev2._tcp."

	idx := strings.LastIndex(strings.ToLower(line), service)
	if idx < 0 {
		return ""
	}

	instance := strings.TrimSpace(line[idx+len(service):])
	lower := strings.ToLower(instance)
	if instance == "" || strings.HasPrefix(lower, "instance") || lower == "local" || lower == "local." {
		return ""
	}

	return instance
}

// mdnsResolveResult is the resolved service: the target hostname carries the
// UDID and the port the device listens on, the address record carries the IP.
type mdnsResolveResult struct {
	LookupCommand  string
	LookupOutput   string
	Host           string
	Port           string
	AddressCommand string
	AddressOutput  string
	IPv4           []string
}

// resolveAdvertisement resolves the advertised service and its host address.
func resolveAdvertisement(instance string) mdnsResolveResult {
	result := mdnsResolveResult{IPv4: []string{}}

	tool := findMDNSBrowser()
	if tool == "" || instance == "" {
		return result
	}

	result.LookupCommand = fmt.Sprintf("dns-sd -L %q _apple-mobdev2._tcp local", instance)
	raw, _ := runInstallCommand(3*time.Second, tool, "-L", instance, "_apple-mobdev2._tcp", "local")
	result.LookupOutput = strings.TrimSpace(raw)
	result.Host, result.Port = parseReachableAddress(result.LookupOutput)

	if result.Host == "" {
		return result
	}

	result.AddressCommand = "dns-sd -G v4 " + result.Host
	addressRaw, _ := runInstallCommand(3*time.Second, tool, "-G", "v4", result.Host)
	result.AddressOutput = strings.TrimSpace(addressRaw)
	result.IPv4 = parseIPv4Addresses(result.AddressOutput)

	return result
}

// parseReachableAddress reads "can be reached at <host>:<port>" out of the
// dns-sd lookup output.
func parseReachableAddress(output string) (string, string) {
	const marker = "can be reached at "

	for _, line := range strings.Split(output, "\n") {
		idx := strings.Index(strings.ToLower(line), strings.ToLower(marker))
		if idx < 0 {
			continue
		}

		rest := strings.TrimSpace(line[idx+len(marker):])
		// The interface is appended in parentheses on some builds.
		if paren := strings.Index(rest, " ("); paren > 0 {
			rest = strings.TrimSpace(rest[:paren])
		}

		host, port := rest, ""
		if colon := strings.LastIndex(rest, ":"); colon > 0 {
			candidate := rest[colon+1:]
			if candidate != "" && strings.Trim(candidate, "0123456789") == "" {
				host = rest[:colon]
				port = candidate
			}
		}

		return strings.TrimSuffix(strings.TrimSpace(host), "."), port
	}

	return "", ""
}

// parseIPv4Addresses keeps the dotted quads of the dns-sd -G output and drops
// the IPv6 rows.
func parseIPv4Addresses(output string) []string {
	found := []string{}
	seen := map[string]bool{}

	for _, line := range strings.Split(output, "\n") {
		for _, field := range strings.Fields(line) {
			if !looksLikeIPv4(field) {
				continue
			}

			if !seen[field] {
				seen[field] = true
				found = append(found, field)
			}
		}
	}

	return found
}

func looksLikeIPv4(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 4 {
		return false
	}

	for _, part := range parts {
		if part == "" || len(part) > 3 {
			return false
		}

		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}

	return true
}

// toolBackend is what an idevice_id binary contains and which DNS-SD library the
// system could give it.
type toolBackend struct {
	Tool string `json:"tool,omitempty"`
	// HasScanCode is true when the binary carries the network scan code at all.
	HasScanCode bool `json:"hasScanCode"`
	// NeedsDNSSD is true when the binary imports Apple's DNS-SD library.
	NeedsDNSSD bool `json:"needsDnsSd"`
	// DNSSDLL is the dns_sd.dll found next to the tool, in Bonjour or on PATH.
	DNSSDLL string `json:"dnsSdDll,omitempty"`
	// DNSSDNextToTool is true when the library sits in the tool folder, which is
	// the only place Windows searches by default before PATH.
	DNSSDNextToTool bool   `json:"dnsSdNextToTool"`
	Detail          string `json:"detail,omitempty"`
}

// inspectNetworkBackend looks for the strings that prove the binary can scan the
// network and for the DNS-SD library it needs at run time. A build compiled
// without the mDNS backend answers "idevice_id -n" with nothing at all - no list,
// no error, not even debug output - which is impossible to tell apart from an
// empty network without looking inside the file.
func inspectNetworkBackend(listTool string) toolBackend {
	tool := chooseNetworkTool(listTool)
	if tool == "" {
		return toolBackend{Detail: "idevice_id was not found"}
	}

	backend := toolBackend{Tool: tool}

	if !fileExists(tool) {
		backend.Detail = "idevice_id is not a file"

		return backend
	}

	mentions := toolBinaryMentions(tool, []string{
		"_apple-mobdev2",
		"DNSServiceBrowse",
		"DNSServiceResolve",
		"dns_sd.dll",
		"dns_sd",
	})

	backend.HasScanCode = mentions["_apple-mobdev2"] || mentions["DNSServiceBrowse"] || mentions["DNSServiceResolve"]
	backend.NeedsDNSSD = mentions["dns_sd.dll"] || mentions["dns_sd"]

	backend.DNSSDLL = findDnsSdLibrary()
	if backend.DNSSDLL != "" {
		backend.DNSSDNextToTool = strings.EqualFold(filepath.Dir(backend.DNSSDLL), filepath.Dir(tool))
	}

	parts := []string{}
	if backend.HasScanCode {
		parts = append(parts, "network scan code: yes")
	} else {
		parts = append(parts, "network scan code: no (build without mDNS)")
	}

	if backend.NeedsDNSSD {
		switch {
		case backend.DNSSDLL == "":
			parts = append(parts, "dns_sd.dll: not found")
		case backend.DNSSDNextToTool:
			parts = append(parts, "dns_sd.dll: "+backend.DNSSDLL)
		default:
			parts = append(parts, "dns_sd.dll: "+backend.DNSSDLL+" (not next to the tool)")
		}
	}

	backend.Detail = strings.Join(parts, "; ")

	return backend
}

var (
	networkBackendMu    sync.Mutex
	networkBackendCache *toolBackend
	networkBackendKey   string
)

// cachedNetworkBackend inspects the idevice_id binary once per file: the device
// list is polled every few seconds and reading a 20 MB executable each time is
// wasteful. The cache is keyed by the path and its modification time, so
// replacing the tool takes effect without a restart.
func cachedNetworkBackend() toolBackend {
	tool := findDeviceListTool()

	key := tool
	if info, err := os.Stat(tool); err == nil {
		key = fmt.Sprintf("%s|%d|%d", tool, info.ModTime().UnixNano(), info.Size())
	}

	networkBackendMu.Lock()
	defer networkBackendMu.Unlock()

	if networkBackendCache != nil && networkBackendKey == key {
		return *networkBackendCache
	}

	backend := inspectNetworkBackend(tool)
	networkBackendCache = &backend
	networkBackendKey = key

	return backend
}

// toolBinaryMentions reports which of the needles appear in the file. Reads are
// capped so a huge tool cannot stall the diagnostics.
func toolBinaryMentions(path string, needles []string) map[string]bool {
	found := map[string]bool{}

	file, err := os.Open(path)
	if err != nil {
		return found
	}
	defer file.Close()

	const maxRead = 48 << 20

	data, err := io.ReadAll(io.LimitReader(file, maxRead))
	if err != nil {
		return found
	}

	lower := bytes.ToLower(data)

	for _, needle := range needles {
		found[needle] = bytes.Contains(lower, bytes.ToLower([]byte(needle)))
	}

	return found
}

// findDnsSdLibrary returns the dns_sd.dll the tools would load: next to the
// executable first (that is what Windows finds without any PATH change), then in
// the Bonjour folder iTunes installed, then on PATH.
func findDnsSdLibrary() string {
	const library = "dns_sd.dll"

	if exe, err := os.Executable(); err == nil {
		if path := filepath.Join(filepath.Dir(exe), library); fileExists(path) {
			return path
		}
	}

	if tool := firstDeviceListTool(); tool != "" {
		if path := filepath.Join(filepath.Dir(tool), library); fileExists(path) {
			return path
		}
	}

	for _, path := range []string{
		`C:\Program Files\Bonjour\` + library,
		`C:\Program Files (x86)\Bonjour\` + library,
		`C:\Windows\System32\` + library,
	} {
		if fileExists(path) {
			return path
		}
	}

	if path, err := exec.LookPath(library); err == nil {
		return path
	}

	return ""
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// chooseNetworkTool picks the idevice_id the network probes use: the preferred
// tool, or the first candidate when none was found.
func chooseNetworkTool(listTool string) string {
	if listTool != "" {
		return listTool
	}

	if candidates := networkListCandidates(listTool); len(candidates) > 0 {
		return candidates[0]
	}

	return ""
}

// firstDeviceListTool returns the first idevice_id on the host.
func firstDeviceListTool() string {
	candidates := deviceListToolCandidates()
	if len(candidates) == 0 {
		return ""
	}

	return candidates[0]
}

// networkListDebug is the output of "idevice_id -d -n" and whether it shows an
// mDNS scan at all.
type networkListDebug struct {
	Output  string
	HasMDNS bool
	Detail  string
}

// probeNetworkListDebug runs the list command with debug logging. A build
// compiled without the mDNS backend answers nothing and logs nothing about
// dns_sd, which is exactly what a silent "no devices" looks like.
func probeNetworkListDebug(listTool string) networkListDebug {
	tool := chooseNetworkTool(listTool)
	if tool == "" {
		return networkListDebug{Detail: "idevice_id was not found"}
	}

	raw, _ := runInstallCommand(networkListTimeout, tool, "-d", "-n")
	output := strings.TrimSpace(raw)

	result := networkListDebug{Output: output}

	lower := strings.ToLower(output)
	for _, marker := range []string{"dns_sd", "dnsservice", "_apple-mobdev2", "mdns"} {
		if strings.Contains(lower, marker) {
			result.HasMDNS = true
			result.Detail = "dns_sd activity found"

			break
		}
	}

	if !result.HasMDNS {
		if output == "" {
			result.Detail = "no debug output: the build has no mDNS backend"
		} else {
			result.Detail = "no dns_sd activity in the debug output"
		}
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
