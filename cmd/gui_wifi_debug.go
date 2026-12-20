package cmd

import (
	"errors"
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
	ID string `json:"id"`
	// LabelKey replaces ID as the row title when the same check is worded
	// differently in some state, e.g. whoever answers the tool call.
	LabelKey       string `json:"labelKey,omitempty"`
	OK             bool   `json:"ok"`
	Informational  bool   `json:"informational,omitempty"`
	InfoKey        string `json:"infoKey,omitempty"`
	Detail         string `json:"detail,omitempty"`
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
	// ToolDebug is the raw output of "idevice_id -d -n": useful when the tool
	// complains about the mux service, useless for anything else.
	ToolDebug string `json:"toolDebug,omitempty"`
	// LocalList is the plain "idevice_id -l" answer: Apple's own service can expose
	// a Wi-Fi device through the local mux, which makes it installable without any
	// network support in the tools.
	LocalList string `json:"localList,omitempty"`
	// Advertisements lists every _apple-mobdev2._tcp instance the browser saw: one
	// line per phone, so a phone that never advertises is easy to spot.
	Advertisements []wifiDebugAdvertisement `json:"advertisements,omitempty"`
	// ClassicAdvertisements counts the instances the tools can actually use.
	ClassicAdvertisements int `json:"classicAdvertisements"`
	// CoreDevice is Xcode's device stack: the only route to an Apple TV on
	// tvOS 26+, whose pairing records macOS keeps behind a protection the local
	// tools cannot pass. It is only filled on macOS, where CoreDevice exists at
	// all; a nil section keeps the block out of the report on Windows.
	CoreDevice *coreDeviceDebug `json:"coreDevice,omitempty"`
	// PairableCommand/Pairable show the second service an Apple TV publishes
	// while it waits for a CoreDevice pairing. That advertisement is the only
	// handle on such a box: devicectl cannot list it until the pairing exists, so
	// "the Apple TV is not here" and "the Apple TV is waiting to be paired" look
	// identical in the device list.
	PairableCommand string   `json:"pairableCommand,omitempty"`
	Pairable        []string `json:"pairable,omitempty"`
	// PairingRecordsReadable says the Lockdown directory could be read, so a
	// mismatch really means "not paired" instead of "could not look it up".
	PairingRecordsReadable bool `json:"-"`
	// ModernAdvertising says the phones publish identifier/authTag, the scheme
	// Apple's service ignores and netmuxd understands.
	ModernAdvertising bool `json:"modernAdvertising,omitempty"`
	// Netmuxd is the optional shim that discovers the devices Apple's service
	// ignores; while it runs, every tool call goes through it.
	Netmuxd  netmuxdStatus     `json:"netmuxd"`
	Attempts []string          `json:"attempts"`
	Devices  []wifiDebugDevice `json:"devices"`
	Checks   []wifiDebugCheck  `json:"checks"`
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
	report.Advertisements = browse.Instances
	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_advert",
		OK:     browse.Advertised > 0,
		Detail: browse.Detail,
	})

	// 3b2. Only the plain instance is what the tools can reach: iOS 17+ devices
	// additionally publish a "-supportsRP-<n>" form for Remote Pairing.
	classic := 0
	for _, advertisement := range browse.Instances {
		if !advertisement.RemotePairing {
			classic++
		}
	}

	report.ClassicAdvertisements = classic
	report.Checks = append(report.Checks, wifiDebugCheck{
		ID:     "wifi_check_advert_classic",
		OK:     classic > 0,
		Detail: fmt.Sprintf("%d/%d", classic, browse.Advertised),
	})

	// 3c. Resolve the advertisement: the service target carries the UDID and the
	// port, and the address record tells whether IPv4 exists on this network.
	resolve := resolveAdvertisement(browse.Instance)
	report.LookupCommand = resolve.LookupCommand
	report.LookupOutput = resolve.LookupOutput
	report.ModernAdvertising = hasAdvertisementTXT(resolve.LookupOutput)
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

	// 3d. The tool log is information only: the client has no mDNS code, so an
	// empty log says nothing about the network.
	toolDebug := probeNetworkListDebug(listTool)
	report.ToolDebug = toolDebug.Output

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
	// "-l" alone hides network devices (the tool skips CONNECTION_NETWORK unless
	// -n is given), so ask for every transport the mux service knows about.
	report.Netmuxd = netmuxdStatusNow()
	if runtime.GOOS == "linux" {
		if report.Netmuxd.Running && len(result.UDIDs) > 0 {
			// On Linux netmuxd uses Avahi's mDNS discovery. A successful `-n` list
			// through its live shim proves the useful network path even when this
			// host has no Bonjour-compatible dns-sd browser or IPv4 classic service.
			markLinuxNetmuxdChecksInformational(report.Checks)
		} else if browse.Detail == "dns-sd not found" {
			// Without a Bonjour browser, zero advertisements means "not checked",
			// not that the phone failed to announce itself.
			markLinuxBrowseChecksUnavailable(report.Checks)
		}
	}

	localRaw, _ := runInstallCommand(networkListTimeout, chooseNetworkTool(listTool), "-l", "-n")
	report.LocalList = strings.TrimSpace(localRaw)
	localUDIDs := parseDeviceUDIDList(report.LocalList)
	localDetail := strings.Join(localUDIDs, ", ")
	if localDetail == "" {
		// An empty line would look like a rendering bug; "0" says the list is empty.
		localDetail = "0"
	}

	localCheck := wifiDebugCheck{
		ID:     "wifi_check_local_list",
		OK:     len(localUDIDs) > 0,
		Detail: localDetail,
	}
	if report.Netmuxd.Running {
		// With the shim up this list comes from netmuxd, not from Apple's service.
		localCheck.LabelKey = "wifi_check_local_list_shim"
	}

	report.Checks = append(report.Checks, localCheck)

	// 4b1. Which phone is behind each advertisement? The UDID comes from a
	// pairing record here, so this is also the answer to "why is it not listed":
	// no record, no UDID, and nothing can reach the phone. The records come from
	// the mux service and from the Lockdown directory, because on macOS only the
	// mux can hand them out.
	known := append([]string{}, localUDIDs...)
	known = append(known, result.UDIDs...)
	known = append(known, report.Netmuxd.Devices...)
	records := pairingRecordsFor(known)
	report.PairingRecordsReadable = pairingRecordsReadable()

	report.Advertisements = matchAdvertisements(report.Advertisements, records)
	report.Advertisements = matchAdvertisementsByTXT(report.Advertisements, records)

	if browse.Advertised > 0 {
		pairedAdvertisements := 0
		for _, advertisement := range report.Advertisements {
			if advertisement.UDID != "" {
				pairedAdvertisements++
			}
		}

		report.Checks = append(report.Checks, wifiDebugCheck{
			ID:     "wifi_check_advert_pairing",
			OK:     pairedAdvertisements == browse.Advertised,
			Detail: fmt.Sprintf("%d/%d", pairedAdvertisements, browse.Advertised),
		})
	}

	// 4b2. netmuxd recognises devices on its own, so the advertisements it could
	// not turn into a device are the ones this PC holds no pairing record for.
	// Apple's service never lists those either, and no switch in the GUI changes
	// that, so say it plainly instead of showing a shorter list without a word.
	if report.Netmuxd.Running && browse.Advertised > 0 {
		// Only phones this computer recognises can be counted: counting every
		// device netmuxd lists would call a mismatch a success whenever some
		// other phone happens to be in the list.
		reachable := countReachableAdvertisements(report.Advertisements, report.Netmuxd.Devices)

		report.Checks = append(report.Checks, wifiDebugCheck{
			ID:     "wifi_check_netmuxd_devices",
			OK:     reachable == browse.Advertised,
			Detail: fmt.Sprintf("%d/%d", reachable, browse.Advertised),
		})
	}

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

	// 6. CoreDevice. An Apple TV on tvOS 26 pairs through RemotePairing, so the
	// Wi-Fi chain above says nothing about it: the panel adds a section of its
	// own instead of leaving the user with a list that stops at the phones.
	// Windows has no CoreDevice, so there it adds nothing at all.
	coreChecks, coreSection := coreDeviceSection(runtime.GOOS)
	report.CoreDevice = coreSection
	report.Checks = append(report.Checks, coreChecks...)

	// 6b. A set-top box in pairing mode announces itself to nobody devicectl
	// knows about, so the report asks the air directly.
	if runtime.GOOS == "darwin" {
		if browser := findMDNSBrowser(); browser != "" {
			report.PairableCommand = fmt.Sprintf("%s -B %s local", browser, coreDevicePairableService)
		}

		for _, box := range browsePairableSetTopBoxes() {
			report.Pairable = append(report.Pairable, fmt.Sprintf("%s · %s", firstNonEmpty(box.Name, box.Instance), box.Identifier))
		}
	}

	report.Verdict = wifiDebugVerdictFor(report)

	return report
}

// markLinuxNetmuxdChecksInformational prevents Apple Bonjour-specific probes from
// reading as failures when Linux netmuxd has already returned network devices.
// The original details stay intact so the raw diagnostics remain useful.
func markLinuxNetmuxdChecksInformational(checks []wifiDebugCheck) {
	informationalIDs := map[string]struct{}{
		"wifi_check_mdns":            {},
		"wifi_check_advert":          {},
		"wifi_check_advert_classic":  {},
		"wifi_check_advert_host":     {},
		"wifi_check_advert_ipv4":     {},
	}
	for i := range checks {
		if _, ok := informationalIDs[checks[i].ID]; ok && !checks[i].OK {
			checks[i].OK = true
			checks[i].Informational = true
			checks[i].InfoKey = "wifi_check_linux_netmuxd_info"
		}
	}
}

// markLinuxBrowseChecksUnavailable records that the Bonjour-specific browser is
// absent on Linux. The raw "dns-sd not found" detail remains visible, but it is
// not treated as evidence that the phone did not advertise itself.
func markLinuxBrowseChecksUnavailable(checks []wifiDebugCheck) {
	informationalIDs := map[string]struct{}{
		"wifi_check_advert":         {},
		"wifi_check_advert_classic": {},
		"wifi_check_advert_host":    {},
		"wifi_check_advert_ipv4":    {},
	}
	for i := range checks {
		if _, ok := informationalIDs[checks[i].ID]; ok && !checks[i].OK {
			checks[i].OK = true
			checks[i].Informational = true
			checks[i].InfoKey = "wifi_check_linux_dns_sd_info"
		}
	}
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

	// A phone that announces itself but has no pairing record here cannot be
	// reached by anything, so this beats every other finding. Without a readable
	// record directory the mismatch only means "could not look it up".
	if check, ok := checks["wifi_check_advert_pairing"]; ok && !check.OK && report.PairingRecordsReadable {
		return wifiDebugVerdict{ID: "wifi_verdict_advert_unpaired", Detail: check.Detail}
	}

	if check, ok := checks["wifi_check_devices"]; ok && check.OK {
		if pairing, ok := checks["wifi_check_pairing"]; ok && !pairing.OK {
			return wifiDebugVerdict{ID: "wifi_verdict_pairing", Detail: pairing.Detail}
		}

		// One phone works, another only advertises itself: the second one has no
		// pairing record here and needs to be paired once over the cable.
		if shim, ok := checks["wifi_check_netmuxd_devices"]; ok && !shim.OK {
			return wifiDebugVerdict{ID: "wifi_verdict_netmuxd_partial", Detail: shim.Detail}
		}

		return wifiDebugVerdict{ID: "wifi_verdict_ok"}
	}

	// Apple's own service reaches the device over Wi-Fi, so the install path works
	// without any network support in the bundled tools.
	if check, ok := checks["wifi_check_local_list"]; ok && check.OK {
		return wifiDebugVerdict{ID: "wifi_verdict_local"}
	}

	if check, ok := checks["wifi_check_advert"]; ok && !check.OK {
		return wifiDebugVerdict{ID: "wifi_verdict_no_advert"}
	}

	// Devices advertise, but only in the Remote Pairing form: Apple's service has
	// nothing to connect to. A phone that publishes identifier/authTag cannot be
	// helped by the iTunes checkbox at all — only netmuxd understands it.
	if check, ok := checks["wifi_check_advert_classic"]; ok && !check.OK {
		if report.ModernAdvertising && !report.Netmuxd.Running {
			return wifiDebugVerdict{ID: "wifi_verdict_modern_advert"}
		}

		return wifiDebugVerdict{ID: "wifi_verdict_rp_only"}
	}

	return wifiDebugVerdict{ID: "wifi_verdict_no_devices"}
}

// mdnsBrowseResult is what the Bonjour browser saw on the network.
type mdnsBrowseResult struct {
	Command    string
	Output     string
	Advertised int
	// Instances holds every advertised service instance, in the order the
	// browser reported them: one per phone that has Wi-Fi sync enabled and is
	// awake, so a second phone without an entry here never got that far.
	Instances []wifiDebugAdvertisement
	// Instance is the instance the resolve step uses: the first classic one.
	Instance string
	// classic marks Instance as a plain (non Remote Pairing) advertisement.
	classic bool
	Detail  string
}

// wifiDebugAdvertisement is one _apple-mobdev2._tcp instance. iOS 17+ devices
// publish a "-supportsRP-<n>" variant for Remote Pairing; the classic Wi-Fi mux
// that Apple's service hands to idevice_id uses the plain "<mac>@<ipv6>" form, so
// a device that only advertises the RP variant never shows up in the tool list.
type wifiDebugAdvertisement struct {
	Instance string `json:"instance"`
	// RemotePairing is true for the "-supportsRP-<n>" form.
	RemotePairing bool `json:"remotePairing"`
	// ProtocolVersion is the number in "-supportsRP-<n>" (empty for classic).
	ProtocolVersion string `json:"protocolVersion,omitempty"`
	// UDID is the phone this advertisement belongs to, when a pairing record
	// here matches it. An empty UDID means this computer never paired with the
	// phone that is advertising itself, so nothing can reach it.
	UDID string `json:"udid,omitempty"`
}

// classifyAdvertisement reads the Remote Pairing suffix, if there is one.
func classifyAdvertisement(instance string) wifiDebugAdvertisement {
	advertisement := wifiDebugAdvertisement{Instance: instance}

	lower := strings.ToLower(instance)
	idx := strings.Index(lower, "-supportsrp")
	if idx < 0 {
		return advertisement
	}

	advertisement.RemotePairing = true

	version := instance[idx+len("-supportsrp"):]
	version = strings.TrimPrefix(version, "-")
	for len(version) > 0 && (version[len(version)-1] < '0' || version[len(version)-1] > '9') {
		version = version[:len(version)-1]
	}

	advertisement.ProtocolVersion = version

	return advertisement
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
		if instance := parseAdvertisementInstance(line); instance != "" {
			advertisement := classifyAdvertisement(instance)
			result.Instances = append(result.Instances, advertisement)

			// Resolve a classic instance first: the RP variant belongs to another
			// protocol and says nothing about the mux the tools use.
			if result.Instance == "" || (!advertisement.RemotePairing && !result.classic) {
				result.Instance = instance
				result.classic = !advertisement.RemotePairing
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

// networkListDebug is the output of "idevice_id -d -n" plus the same command
// without -d. The client tools have no mDNS code of their own: they ask the
// usbmux service (Apple's AMDS on Windows) for the device list, and that service
// does the Bonjour discovery. So the useful question is not what the binary
// contains but what the service answers.
type networkListDebug struct {
	Output string
}

// probeNetworkListDebug runs the list command with debug logging.
func probeNetworkListDebug(listTool string) networkListDebug {
	tool := chooseNetworkTool(listTool)
	if tool == "" {
		return networkListDebug{}
	}

	raw, _ := runInstallCommand(networkListTimeout, tool, "-d", "-n")

	return networkListDebug{Output: strings.TrimSpace(raw)}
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

// wifiServiceName is the Windows service that does the Bonjour discovery for the
// tools. It sometimes loses an unlocked phone (the device shows up for a few
// seconds after a restart and then drops out); starting it again brings the
// device back, which is why the diagnostics offer a button for it.
const wifiServiceName = "Apple Mobile Device Service"

// wifiServiceRestart is the answer of POST /api/install/wifi-service/restart.
type wifiServiceRestart struct {
	Success bool   `json:"success"`
	Service string `json:"service"`
	Command string `json:"command,omitempty"`
	Output  string `json:"output,omitempty"`
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`
}

// restartWifiServiceFn is the platform action behind the button. Tests replace it
// so that they never raise a UAC prompt.
var restartWifiServiceFn = restartWifiServicePlatform

// handleAPIWifiServiceRestart restarts the mux service that owns Wi-Fi discovery.
func handleAPIWifiServiceRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	jsonResponse(w, http.StatusOK, restartWifiService())
}

func restartWifiService() wifiServiceRestart {
	result := wifiServiceRestart{Service: wifiServiceName}

	output, err := restartWifiServiceFn()
	result.Output = strings.TrimSpace(output)
	if err != nil {
		result.Error = err.Error()
	}

	if runtime.GOOS == "windows" {
		// The service state is the only proof: an elevated window may close before
		// net start reports anything useful.
		result.Running = wifiServiceRunning()
		result.Success = result.Running
	} else {
		result.Running = err == nil
		result.Success = err == nil
	}

	if result.Success {
		result.Error = ""
	}

	return result
}

// restartWifiServicePlatform stops and starts the service. Windows needs
// elevation, which is why the commands run through UAC in a single hidden
// console: one prompt for both steps instead of two.
func restartWifiServicePlatform() (string, error) {
	switch runtime.GOOS {
	case "windows":
		script := fmt.Sprintf("@echo off\r\nnet stop %q\r\nnet start %q\r\n", wifiServiceName, wifiServiceName)

		file, err := os.CreateTemp("", "ipatool-restart-service-*.bat")
		if err != nil {
			return "", err
		}

		path := file.Name()
		defer func() { _ = os.Remove(path) }()

		if _, err := file.WriteString(script); err != nil {
			_ = file.Close()
			return "", err
		}

		if err := file.Close(); err != nil {
			return "", err
		}

		// Start-Process -Verb RunAs shows the UAC prompt; -Wait keeps the request
		// open until the service is back so the UI can report the result.
		elevated := fmt.Sprintf(
			`Start-Process -FilePath %s -Verb RunAs -Wait -WindowStyle Hidden`,
			psQuote(path),
		)

		return runInstallCommand(60*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", elevated)
	case "darwin":
		// macOS keeps Wi-Fi devices in usbmuxd, which cannot be restarted without
		// root; the phone reappears on its own once it is unlocked.
		return "", errors.New("not needed on macOS: usbmuxd picks the device up by itself")
	default:
		return runInstallCommand(30*time.Second, "systemctl", "restart", "usbmuxd")
	}
}

// psQuote wraps a path in single quotes for PowerShell.
func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// wifiServiceRunning reports whether the mux service is up right now.
func wifiServiceRunning() bool {
	if runtime.GOOS != "windows" {
		// On macOS and Linux Wi-Fi devices do not depend on a service we can query
		// this way, so a restart that returned no error counts as done.
		return true
	}

	out, err := runInstallCommand(10*time.Second, "sc", "query", wifiServiceName)
	if err != nil {
		out, err = runInstallCommand(10*time.Second, "powershell", "-NoProfile", "-Command",
			fmt.Sprintf("(Get-Service -Name %s).Status", psQuote(wifiServiceName)))
		if err != nil {
			return false
		}
	}

	upper := strings.ToUpper(out)

	return strings.Contains(upper, "RUNNING") && !strings.Contains(upper, "STOP_PENDING")
}
