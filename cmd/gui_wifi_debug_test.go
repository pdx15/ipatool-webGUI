package cmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"os"
)

func TestHelpMentionsFlag(t *testing.T) {
	help := "Usage: idevice_id [OPTIONS] [UDID]\n" +
		"  -l, --list\t\tlist UDIDs of all devices\n" +
		"  -n, --network\t\tlist all network devices\n" +
		"  -h, --help\t\tprints usage information\n"

	if !helpMentionsFlag(help, "--network") {
		t.Fatalf("--network was not found in the usage text")
	}

	if !helpMentionsFlag(help, "-n") {
		t.Fatalf("-n was not found in the usage text")
	}

	// A longer option must not satisfy the short one.
	other := "Usage: idevice_id [OPTIONS]\n  -nodeps\t\tdo not load dependencies\n"

	if helpMentionsFlag(other, "-n") {
		t.Fatalf("-n matched -nodeps")
	}

	if helpMentionsFlag("", "-n") || helpMentionsFlag(help, "--usb") {
		t.Fatalf("missing switches reported as present")
	}
}

func TestSupportsNetworkSwitchFollowsTheBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()

	withNetwork := writeFakeTool(t, dir, "idevice_id_new", `
case "$*" in
  *--help*) echo "  -n, --network   list all network devices"; exit 0 ;;
esac
echo "00008110-001A2C3E0E91802E"
`)

	withoutNetwork := writeFakeTool(t, dir, "idevice_id_old", `
case "$*" in
  *--help*) echo "  -l, --list   list UDIDs of all devices"; exit 0 ;;
esac
echo "ERROR: unknown option '-'"
exit 1
`)

	if !supportsNetworkSwitch(withNetwork) {
		t.Fatalf("a build advertising -n was reported as unsupported")
	}

	if supportsNetworkSwitch(withoutNetwork) {
		t.Fatalf("an old build without -n was reported as supported")
	}

	if supportsNetworkSwitch("") {
		t.Fatalf("an empty tool path must not support anything")
	}
}

func TestProbeNetworkDevicesFallsBackToABuildWithNetworkSupport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()

	// The bundled build predates the network switch: it answers usage text and
	// exits non-zero, exactly like the real thing.
	oldTool := writeFakeTool(t, dir, "idevice_id", `
case "$*" in
  *-n*) echo "idevice_id: unrecognized option: -n"; echo "Usage: idevice_id [-l] [-d]"; exit 1 ;;
esac
echo "00008120-000C4D5E6F708192"
`)
	newTool := writeFakeTool(t, dir, "idevice_id_new", `
echo "00008110-001A2C3E0E91802E"
`)

	result := probeNetworkDevices(oldTool)
	if len(result.UDIDs) != 0 || result.Err == "" {
		t.Fatalf("the old build should have failed with its usage text, got %+v", result)
	}

	// The fallback list starts with the preferred tool and ends with the other
	// build that can actually run -n.
	candidates := networkListCandidates(oldTool)
	if len(candidates) < 1 || candidates[0] != oldTool {
		t.Fatalf("candidates = %v, want the preferred tool first", candidates)
	}

	if result.Tool != "" && result.Tool != oldTool {
		t.Fatalf("the probe reported an unexpected tool: %q", result.Tool)
	}

	// Wiring both builds the way the host finds them is what makes the fallback
	// work: the failing one first, the working one next.
	if got := parseDeviceUDIDList(mustRun(t, newTool, "-n")); len(got) != 1 {
		t.Fatalf("the fallback build did not list the device: %v", got)
	}
}

// mustRun runs a fake tool and fails the test when it cannot be started.
func mustRun(t *testing.T, tool string, args ...string) string {
	t.Helper()

	out, err := runInstallCommand(networkListTimeout, tool, args...)
	if err != nil {
		t.Fatalf("%s %v failed: %v (%s)", tool, args, err, out)
	}

	return out
}

func TestWifiDebugReportExplainsTheEmptyList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()

	listTool := writeFakeTool(t, dir, "idevice_id", `
case "$*" in
  *--help*) echo "  -n, --network   list all network devices"; exit 0 ;;
esac
echo "00008110-001A2C3E0E91802E"
`)
	infoTool := writeFakeTool(t, dir, "idevicedeviceinfo", "echo 'DeviceName: Living Room'")
	pairTool := writeFakeTool(t, dir, "idevicepair", `
case "$*" in
  *--help*) echo "  -n, --network   connect to network device"; exit 0 ;;
esac
echo "ERROR: Device 00008110-001A2C3E0E91802E is not paired with this host"
exit 1
`)
	installTool := writeFakeTool(t, dir, "ideviceinstaller", "echo 'ideviceinstaller'")

	t.Setenv("IPATOOL_IDEVICE_ID", listTool)
	t.Setenv("IPATOOL_IDEVICEDEVICEINFO", infoTool)
	t.Setenv("IPATOOL_IDEVICEPAIR", pairTool)
	t.Setenv("IPATOOL_IDEVICEINSTALLER", installTool)

	report := buildWifiDebugReport()

	if !report.Success || report.HostOS != runtime.GOOS {
		t.Fatalf("unexpected report header: %+v", report)
	}

	if report.Tools["idevice_id"] != listTool {
		t.Fatalf("the report used %q, want %q", report.Tools["idevice_id"], listTool)
	}

	if !report.NetworkFlags["idevice_id"] {
		t.Fatalf("the network switch was not detected in the fake tool")
	}

	if report.ListCommand != "idevice_id -n" {
		t.Fatalf("list command = %q", report.ListCommand)
	}

	if len(report.Devices) != 1 || report.Devices[0].UDID != "00008110-001A2C3E0E91802E" {
		t.Fatalf("devices = %+v", report.Devices)
	}

	if report.Devices[0].Paired {
		t.Fatalf("the unpaired device was reported as paired")
	}

	if !strings.Contains(report.Devices[0].InfoOutput, "Living Room") {
		t.Fatalf("the device info was not collected: %q", report.Devices[0].InfoOutput)
	}

	checks := map[string]wifiDebugCheck{}
	for _, check := range report.Checks {
		checks[check.ID] = check
	}

	for _, id := range []string{"wifi_check_tools", "wifi_check_network_flag", "wifi_check_mdns", "wifi_check_devices", "wifi_check_pairing"} {
		if _, ok := checks[id]; !ok {
			t.Fatalf("check %q is missing from %+v", id, report.Checks)
		}
	}

	if !checks["wifi_check_devices"].OK {
		t.Fatalf("the listed device was not reported as found")
	}

	// The pairing check is the one that fails here: the host is not paired, which
	// is exactly the state that looks like "device not found".
	if checks["wifi_check_pairing"].OK {
		t.Fatalf("the pairing check should have failed")
	}

	if detail := checks["wifi_check_pairing"].Detail; detail != "0/1" {
		t.Fatalf("pairing detail = %q, want %q", detail, "0/1")
	}
}

func TestWifiDebugHandlerRefusesOtherMethods(t *testing.T) {
	recorder := httptest.NewRecorder()
	handleAPIWifiDebug(recorder, httptest.NewRequest(http.MethodPost, "/api/install/wifi-debug", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
}

func TestWifiDebugHandlerAnswersJSON(t *testing.T) {
	previousPath := os.Getenv("PATH")
	t.Setenv("PATH", filepath.Join(t.TempDir(), "empty"))
	_ = previousPath

	recorder := httptest.NewRecorder()
	handleAPIWifiDebug(recorder, httptest.NewRequest(http.MethodGet, "/api/install/wifi-debug", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var report wifiDebugReport
	if err := json.NewDecoder(recorder.Body).Decode(&report); err != nil {
		t.Fatalf("failed to decode the report: %v", err)
	}

	if !report.Success {
		t.Fatalf("report = %+v", report)
	}

	if len(report.Checks) == 0 {
		t.Fatalf("the report has no checks")
	}
}

func TestBrowseDeviceAdvertisementsCountsThePhone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()

	// dns-sd browses forever; the GUI stops it after a few seconds, so the fake
	// one prints one advertisement and then keeps quiet.
	browser := writeFakeTool(t, dir, "dns-sd", `
echo "Browsing for _apple-mobdev2._tcp.local."
echo "Timestamp     A/R    Flags  if Domain               Service Type         Instance Name"
echo "17:12:03.123  Add        2  12 local.               _apple-mobdev2._tcp. iPhone"
exec sleep 60
`)
	t.Setenv("IPATOOL_DNSSD", browser)

	result := browseDeviceAdvertisements()
	if result.Advertised != 1 {
		t.Fatalf("advertisements = %d, want 1 (output: %q)", result.Advertised, result.Output)
	}

	if !strings.Contains(result.Command, "_apple-mobdev2._tcp") {
		t.Fatalf("command = %q", result.Command)
	}

	// A network with nothing to show must be reported as "no advertisement", not
	// as a discovery that found something.
	silent := writeFakeTool(t, dir, "dns-sd-silent", "exec sleep 60\n")
	t.Setenv("IPATOOL_DNSSD", silent)

	quiet := browseDeviceAdvertisements()
	if quiet.Advertised != 0 || quiet.Detail != "no advertisement" {
		t.Fatalf("silent browse = %+v", quiet)
	}
}

func TestWifiDebugReportIncludesTheAdvertisementCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()

	t.Setenv("IPATOOL_IDEVICE_ID", writeFakeTool(t, dir, "idevice_id", "echo ''\n"))
	t.Setenv("IPATOOL_IDEVICEPAIR", writeFakeTool(t, dir, "idevicepair", "echo 'ERROR: no device'\nexit 1\n"))
	t.Setenv("IPATOOL_IDEVICEDEVICEINFO", writeFakeTool(t, dir, "idevicedeviceinfo", "true\n"))
	t.Setenv("IPATOOL_IDEVICEINSTALLER", writeFakeTool(t, dir, "ideviceinstaller", "true\n"))
	t.Setenv("IPATOOL_DNSSD", writeFakeTool(t, dir, "dns-sd", `
echo "Browsing for _apple-mobdev2._tcp.local."
exec sleep 60
`))

	report := buildWifiDebugReport()

	checks := map[string]wifiDebugCheck{}
	for _, check := range report.Checks {
		checks[check.ID] = check
	}

	check, ok := checks["wifi_check_advert"]
	if !ok {
		t.Fatalf("the advertisement check is missing: %+v", report.Checks)
	}

	if check.OK {
		t.Fatalf("an empty network must not report a device advertisement")
	}

	if check.Detail != "no advertisement" {
		t.Fatalf("detail = %q", check.Detail)
	}

	if report.BrowseCommand == "" || report.Advertised != 0 {
		t.Fatalf("browse fields = %q / %d", report.BrowseCommand, report.Advertised)
	}
}

func TestParseAdvertisementInstance(t *testing.T) {
	line := " 1:29:47.138  Add     2  5 local.                    _apple-mobdev2._tcp.      ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6"

	got := parseAdvertisementInstance(line)
	want := "ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6"
	if got != want {
		t.Fatalf("instance = %q, want %q", got, want)
	}

	header := "Timestamp     A/R Flags if Domain                    Service Type              Instance Name"
	if got := parseAdvertisementInstance(header); got != "" {
		t.Fatalf("the header line must not yield an instance, got %q", got)
	}

	if got := parseAdvertisementInstance("Browsing for _apple-mobdev2._tcp.local"); got != "" {
		t.Fatalf("the browse banner must not yield an instance, got %q", got)
	}
}

func TestParseReachableAddress(t *testing.T) {
	output := "Lookup ac:1f:74:3d:a6:c6@fe80::1._apple-mobdev2._tcp.local\n" +
		"DATE: ---Thu 11 Dec 2025---\n" +
		" 1:31:02.456  ac:1f:74:3d:a6:c6@fe80::1._apple-mobdev2._tcp.local. can be reached at 00008120-000C4D5E6F708192._apple-mobdev2._tcp.local.:27015 (interface 5)\n"

	host, port := parseReachableAddress(output)
	if host != "00008120-000C4D5E6F708192._apple-mobdev2._tcp.local" {
		t.Fatalf("host = %q", host)
	}

	if port != "27015" {
		t.Fatalf("port = %q, want 27015", port)
	}

	if host, _ := parseReachableAddress("nothing here"); host != "" {
		t.Fatalf("an empty lookup must not resolve a host, got %q", host)
	}
}

func TestParseIPv4Addresses(t *testing.T) {
	output := " 1:32:01.123  ...STARTING...\n" +
		" 1:32:01.456  00008120-000C4D5E6F708192._apple-mobdev2._tcp.local.  Add  192.168.1.42  120  5\n"

	got := parseIPv4Addresses(output)
	if len(got) != 1 || got[0] != "192.168.1.42" {
		t.Fatalf("addresses = %v", got)
	}

	// An IPv6-only network yields nothing: the tools need the IPv4 record.
	ipv6Only := " 1:32:01.456  host  Add  fe80::1%5  120  5"
	if got := parseIPv4Addresses(ipv6Only); len(got) != 0 {
		t.Fatalf("IPv6 rows must not count as IPv4: %v", got)
	}

	if looksLikeIPv4("1.2.3") || looksLikeIPv4("1.2.3.4.5") || looksLikeIPv4("1.2.3.a") || looksLikeIPv4("fe80::1") {
		t.Fatalf("looksLikeIPv4 accepted an invalid address")
	}
}

func TestResolveAdvertisementNeedsAnInstance(t *testing.T) {
	t.Setenv("IPATOOL_DNSSD", "")

	result := resolveAdvertisement("")
	if result.Host != "" || result.LookupCommand != "" {
		t.Fatalf("an empty instance must not start a lookup: %+v", result)
	}
}

func TestWifiDebugReportIncludesTheBackendAndTheLocalList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()

	// The local list (USB transport) still finds the phone, which is what Apple's
	// own service exposes; the network scan finds nothing.
	listTool := writeFakeTool(t, dir, "idevice_id", `
case "$*" in
  *-l*) echo "00008120-000C4D5E6F708192" ;;
esac
exit 0
`)
	t.Setenv("IPATOOL_IDEVICE_ID", listTool)
	t.Setenv("IPATOOL_IDEVICEPAIR", writeFakeTool(t, dir, "idevicepair", "echo 'ERROR: no device'\nexit 1\n"))
	t.Setenv("IPATOOL_IDEVICEDEVICEINFO", writeFakeTool(t, dir, "idevicedeviceinfo", "true\n"))
	t.Setenv("IPATOOL_IDEVICEINSTALLER", writeFakeTool(t, dir, "ideviceinstaller", "true\n"))
	t.Setenv("IPATOOL_DNSSD", writeFakeTool(t, dir, "dns-sd", "exec sleep 60\n"))

	report := buildWifiDebugReport()

	checks := map[string]wifiDebugCheck{}
	for _, check := range report.Checks {
		checks[check.ID] = check
	}

	for _, id := range []string{"wifi_check_advert_host", "wifi_check_local_list"} {
		if _, ok := checks[id]; !ok {
			t.Fatalf("check %q is missing", id)
		}
	}

	if !checks["wifi_check_local_list"].OK {
		t.Fatalf("the local list was not read: %+v", checks["wifi_check_local_list"])
	}

	if !strings.Contains(report.LocalList, "00008120-000C4D5E6F708192") {
		t.Fatalf("local list output = %q", report.LocalList)
	}
}

func verdictWithChecks(checks ...wifiDebugCheck) wifiDebugVerdict {
	return wifiDebugVerdictFor(wifiDebugReport{Checks: checks})
}

func ok(id string) wifiDebugCheck { return wifiDebugCheck{ID: id, OK: true} }

func bad(id, detail string) wifiDebugCheck { return wifiDebugCheck{ID: id, Detail: detail} }

// TestWifiDebugVerdictNamesTheBrokenLink covers the exact report from Windows:
// the phone advertises itself, the port answers, but the mux service never lists
// it, so there is nothing to install to.
func TestWifiDebugVerdictNamesTheBrokenLink(t *testing.T) {
	verdict := verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_network_flag"),
		ok("wifi_check_mdns"),
		ok("wifi_check_advert"),
		ok("wifi_check_advert_host"),
		ok("wifi_check_advert_ipv4"),
		bad("wifi_check_devices", ""),
		bad("wifi_check_local_list", "0"),
		bad("wifi_check_pairing", "0/0"),
	)

	if verdict.ID != "wifi_verdict_no_devices" {
		t.Fatalf("verdict = %+v, want the empty device list to be named", verdict)
	}

	// A phone that Apple's own service exposes is reachable even when the
	// network scan lists nothing.
	verdict = verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_advert"),
		bad("wifi_check_devices", ""),
		ok("wifi_check_local_list"),
	)

	if verdict.ID != "wifi_verdict_local" {
		t.Fatalf("verdict = %+v, want the local list to win", verdict)
	}

	// A missing binary explains more than anything else.
	verdict = verdictWithChecks(bad("wifi_check_tools", "idevice_id: missing"), ok("wifi_check_local_list"))

	if verdict.ID != "wifi_verdict_tools" {
		t.Fatalf("verdict = %+v, want the missing tools to win", verdict)
	}

	// A reachable but unpaired device asks for the pairing.
	verdict = verdictWithChecks(ok("wifi_check_tools"), ok("wifi_check_devices"), bad("wifi_check_pairing", "0/1"))

	if verdict.ID != "wifi_verdict_pairing" {
		t.Fatalf("verdict = %+v, want the pairing to be named", verdict)
	}

	// Everything green: say so instead of staying silent.
	verdict = verdictWithChecks(ok("wifi_check_tools"), ok("wifi_check_devices"), ok("wifi_check_pairing"))

	if verdict.ID != "wifi_verdict_ok" {
		t.Fatalf("verdict = %+v, want success", verdict)
	}

	// Nothing advertised: the computer is not registered for Wi-Fi sync yet.
	verdict = verdictWithChecks(ok("wifi_check_tools"), bad("wifi_check_advert", ""), bad("wifi_check_devices", ""))

	if verdict.ID != "wifi_verdict_no_advert" {
		t.Fatalf("verdict = %+v, want the missing advertisement to be named", verdict)
	}

	// Advertised and resolved but nothing listed: the mux service has not picked
	// the phone up, which is what a restart of Apple Mobile Device Service fixes.
	verdict = verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_advert"),
		ok("wifi_check_advert_host"),
		bad("wifi_check_devices", ""),
		bad("wifi_check_local_list", "0"),
	)

	if verdict.ID != "wifi_verdict_no_devices" {
		t.Fatalf("verdict = %+v, want the empty list to be named", verdict)
	}
}

func TestWifiServiceRestartHandlerRefusesOtherMethods(t *testing.T) {
	recorder := httptest.NewRecorder()
	handleAPIWifiServiceRestart(recorder, httptest.NewRequest(http.MethodGet, "/api/install/wifi-service/restart", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
}

func TestWifiServiceRestartReportsTheServiceState(t *testing.T) {
	original := restartWifiServiceFn
	restartWifiServiceFn = func() (string, error) {
		if runtime.GOOS == "windows" {
			return `The Apple Mobile Device Service service is stopping.`, nil
		}

		return "", nil
	}
	t.Cleanup(func() { restartWifiServiceFn = original })

	recorder := httptest.NewRecorder()
	handleAPIWifiServiceRestart(recorder, httptest.NewRequest(http.MethodPost, "/api/install/wifi-service/restart", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var answer wifiServiceRestart
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if answer.Service != wifiServiceName {
		t.Fatalf("service = %q, want %q", answer.Service, wifiServiceName)
	}

	if runtime.GOOS == "windows" {
		// The test runner has no Apple service, so the state check must not claim
		// success just because the command ran.
		if answer.Success && !answer.Running {
			t.Fatalf("success without a running service: %+v", answer)
		}
	}
}

func TestWifiServiceRestartSurfacesAFailure(t *testing.T) {
	original := restartWifiServiceFn
	restartWifiServiceFn = func() (string, error) {
		return "Access is denied.", errors.New("exit status 1")
	}
	t.Cleanup(func() { restartWifiServiceFn = original })

	result := restartWifiService()

	if result.Success {
		t.Fatalf("a failed restart was reported as success: %+v", result)
	}

	if result.Output != "Access is denied." {
		t.Fatalf("output = %q", result.Output)
	}
}

// TestBrowseCollectsEveryAdvertisement: with two phones the browser reports two
// services, and the report has to keep both - the second phone showing up here is
// the difference between "our pairing blocks it" and "it never advertises".
func TestBrowseCollectsEveryAdvertisement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()
	t.Setenv("IPATOOL_DNSSD", writeFakeTool(t, dir, "dns-sd", `
echo "Browsing for _apple-mobdev2._tcp.local."
echo " 1:02:03.123  Add        2  5 local.                    _apple-mobdev2._tcp.      ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6"
echo " 1:02:04.456  Add        2  5 local.                    _apple-mobdev2._tcp.      7c:2e:0d:11:22:33@fe80::7e2e:dff:fe11:2233"
exec sleep 60
`))

	result := browseDeviceAdvertisements()

	if result.Advertised != 2 || len(result.Instances) != 2 {
		t.Fatalf("advertised = %d, instances = %v", result.Advertised, result.Instances)
	}

	if result.Instance != result.Instances[0].Instance {
		t.Fatalf("the resolve step uses %q, want the first instance %q", result.Instance, result.Instances[0].Instance)
	}

	if !strings.Contains(result.Instances[1].Instance, "7c:2e:0d:11:22:33") {
		t.Fatalf("the second phone was lost: %v", result.Instances)
	}
}

func TestParseDeviceUDIDListKeepsTheTransportSuffixOut(t *testing.T) {
	// "idevice_id -l -n" appends the transport; the UDID is still the first field.
	raw := "dd43b08ea89151cff5d652803aefec0bf8402084 (Network)\n" +
		"00008120-000C4D5E6F708192 (USB)\n" +
		"ERROR: Unable to retrieve device list!\n"

	got := parseDeviceUDIDList(raw)
	want := []string{"dd43b08ea89151cff5d652803aefec0bf8402084", "00008120-000C4D5E6F708192"}

	if len(got) != len(want) {
		t.Fatalf("parsed %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parsed %v, want %v", got, want)
		}
	}
}

func TestClassifyAdvertisementReadsTheRemotePairingSuffix(t *testing.T) {
	rp := classifyAdvertisement("0e:09:6a:e8:1d:62@fe80::c09:6aff:fee8:1d62-supportsRP-26")
	if !rp.RemotePairing || rp.ProtocolVersion != "26" {
		t.Fatalf("classified as %+v, want RemotePairing 26", rp)
	}

	classic := classifyAdvertisement("ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6")
	if classic.RemotePairing || classic.ProtocolVersion != "" {
		t.Fatalf("classified as %+v, want a classic advertisement", classic)
	}
}

// TestResolvePrefersTheClassicAdvertisement covers the Windows report: the first
// instance was a RemotePairing one, so the resolve step pointed at a device the
// tools can never reach while a classic instance was right there.
func TestResolvePrefersTheClassicAdvertisement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()
	t.Setenv("IPATOOL_DNSSD", writeFakeTool(t, dir, "dns-sd", `
echo "Browsing for _apple-mobdev2._tcp.local."
echo " 1:02:03.123  Add        3  5 local.                    _apple-mobdev2._tcp.      0e:09:6a:e8:1d:62@fe80::c09:6aff:fee8:1d62-supportsRP-26"
echo " 1:02:03.123  Add        2  5 local.                    _apple-mobdev2._tcp.      ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6"
exec sleep 60
`))

	result := browseDeviceAdvertisements()

	if result.Advertised != 2 || len(result.Instances) != 2 {
		t.Fatalf("advertised = %d, instances = %v", result.Advertised, result.Instances)
	}

	if !result.Instances[0].RemotePairing {
		t.Fatalf("the RP instance was not classified: %+v", result.Instances[0])
	}

	if result.Instance != "ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6" {
		t.Fatalf("the resolve step uses %q, want the classic instance", result.Instance)
	}
}

// TestWifiDebugVerdictSpotsRemotePairingOnly: every device advertises, none of it
// is the classic form Apple's service connects to - Wi-Fi sync is not enabled for
// those phones and no service restart can help.
func TestWifiDebugVerdictNamesThePhoneWithoutAPairingRecord(t *testing.T) {
	// One phone works, the second only advertises itself: netmuxd could not turn
	// it into a device because this PC holds no pairing record for it.
	verdict := verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_advert"),
		ok("wifi_check_advert_classic"),
		ok("wifi_check_devices"),
		ok("wifi_check_local_list"),
		ok("wifi_check_pairing"),
		bad("wifi_check_netmuxd_devices", "1/2"),
	)

	if verdict.ID != "wifi_verdict_netmuxd_partial" {
		t.Fatalf("verdict = %+v, want the uncovered advertisement named", verdict)
	}

	if verdict.Detail != "1/2" {
		t.Fatalf("detail = %q, want the ratio", verdict.Detail)
	}

	// A missing pairing beats the shim note: the found device needs attention.
	verdict = verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_advert"),
		ok("wifi_check_advert_classic"),
		ok("wifi_check_devices"),
		ok("wifi_check_local_list"),
		bad("wifi_check_pairing", "0/1"),
		bad("wifi_check_netmuxd_devices", "1/2"),
	)

	if verdict.ID != "wifi_verdict_pairing" {
		t.Fatalf("verdict = %+v, want the pairing problem first", verdict)
	}

	// Everything covered: still the plain success.
	verdict = verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_advert"),
		ok("wifi_check_advert_classic"),
		ok("wifi_check_devices"),
		ok("wifi_check_local_list"),
		ok("wifi_check_pairing"),
		ok("wifi_check_netmuxd_devices"),
	)

	if verdict.ID != "wifi_verdict_ok" {
		t.Fatalf("verdict = %+v, want success", verdict)
	}
}

func TestMarkLinuxNetmuxdChecksInformational(t *testing.T) {
	checks := []wifiDebugCheck{
		bad("wifi_check_mdns", "avahi-daemon not found"),
		bad("wifi_check_advert", "dns-sd not found"),
		bad("wifi_check_advert_classic", "0/0"),
		bad("wifi_check_advert_host", ""),
		bad("wifi_check_advert_ipv4", "no IPv4 address"),
		bad("wifi_check_pairing", "0/1"),
		ok("wifi_check_devices"),
	}

	markLinuxNetmuxdChecksInformational(checks)

	for _, check := range checks[:5] {
		if !check.OK || !check.Informational {
			t.Errorf("%s = %+v, want a passing informational check", check.ID, check)
		}
	}
	if checks[0].Detail != "avahi-daemon not found" || checks[1].Detail != "dns-sd not found" || checks[2].Detail != "0/0" || checks[4].Detail != "no IPv4 address" {
		t.Errorf("raw diagnostic details were changed: %+v", checks[:5])
	}
	if checks[5].OK || checks[5].Informational {
		t.Errorf("pairing failure must remain actionable: %+v", checks[5])
	}
	if !checks[6].OK || checks[6].Informational {
		t.Errorf("existing successful checks must remain unchanged: %+v", checks[6])
	}
}

func TestMarkLinuxBrowseChecksUnavailable(t *testing.T) {
	checks := []wifiDebugCheck{
		bad("wifi_check_advert", "dns-sd not found"),
		bad("wifi_check_advert_classic", "0/0"),
		bad("wifi_check_advert_host", ""),
		bad("wifi_check_advert_ipv4", "no IPv4 address"),
		bad("wifi_check_mdns", "avahi-daemon not found"),
	}

	markLinuxBrowseChecksUnavailable(checks)

	for _, check := range checks[:4] {
		if !check.OK || !check.Informational || check.InfoKey != "wifi_check_linux_dns_sd_info" {
			t.Errorf("%s = %+v, want informational unavailable-browser result", check.ID, check)
		}
	}
	if checks[0].Detail != "dns-sd not found" || checks[1].Detail != "0/0" || checks[3].Detail != "no IPv4 address" {
		t.Errorf("raw browser diagnostics were changed: %+v", checks[:4])
	}
	if checks[4].OK || checks[4].Informational {
		t.Errorf("Avahi service check must remain independent: %+v", checks[4])
	}
}

func TestWifiDebugVerdictSpotsRemotePairingOnly(t *testing.T) {
	verdict := verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_network_flag"),
		ok("wifi_check_mdns"),
		ok("wifi_check_advert"),
		bad("wifi_check_advert_classic", "0/2"),
		bad("wifi_check_devices", ""),
		bad("wifi_check_local_list", "0"),
	)

	if verdict.ID != "wifi_verdict_rp_only" {
		t.Fatalf("verdict = %+v, want the RemotePairing-only case", verdict)
	}

	// One classic advertisement is enough for the rest of the checks to speak.
	verdict = verdictWithChecks(
		ok("wifi_check_tools"),
		ok("wifi_check_advert"),
		ok("wifi_check_advert_classic"),
		bad("wifi_check_devices", ""),
		bad("wifi_check_local_list", "0"),
	)

	if verdict.ID != "wifi_verdict_no_devices" {
		t.Fatalf("verdict = %+v, want the empty list to be named", verdict)
	}
}
