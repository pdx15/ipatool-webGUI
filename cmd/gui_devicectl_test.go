package cmd

import (
	"strings"
	"testing"
)

// xcode26DeviceList is trimmed from a real "devicectl list devices
// --json-output" run: one Apple TV, one iPhone and one Watch. Only the set-top
// box may come back, because the mux already lists the phone.
const xcode26DeviceList = `{
  "info" : { "jsonVersion" : 4, "outcome" : "success" },
  "result" : {
    "devices" : [
      {
        "identifier" : "1A2B3C4D-0000-1111-2222-333344445555",
        "connectionProperties" : {
          "pairingState" : "paired",
          "transportType" : "localNetwork",
          "tunnelState" : "connected"
        },
        "deviceProperties" : {
          "name" : "Гостиная",
          "osVersionNumber" : "18.1"
        },
        "hardwareProperties" : {
          "deviceType" : "appleTV",
          "platform" : "tvOS",
          "productType" : "AppleTV18,1",
          "reality" : "physical",
          "serialNumber" : "C02ABCDEFGH",
          "udid" : "00008150-001405441EF8401C"
        }
      },
      {
        "identifier" : "5E6F7A8B-1111-2222-3333-444455556666",
        "connectionProperties" : { "pairingState" : "paired", "transportType" : "wired" },
        "deviceProperties" : { "name" : "iPhone", "osVersionNumber" : "26.1" },
        "hardwareProperties" : {
          "deviceType" : "iPhone",
          "platform" : "iOS",
          "productType" : "iPhone17,1",
          "reality" : "physical",
          "udid" : "00008140-001208A10184801C"
        }
      },
      {
        "identifier" : "9C8B7A6D-3333-4444-5555-666677778888",
        "connectionProperties" : { "pairingState" : "paired" },
        "deviceProperties" : { "name" : "Watch" },
        "hardwareProperties" : {
          "deviceType" : "appleWatch",
          "platform" : "watchOS",
          "productType" : "Watch7,5",
          "udid" : "00008120-00010DEA0ED8C01E"
        }
      }
    ]
  }
}`

func TestParseDevicectlDevicesKeepsOnlyTheAppleTV(t *testing.T) {
	devices, err := parseDevicectlDevices([]byte(xcode26DeviceList))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if len(devices) != 1 {
		t.Fatalf("got %d devices, want 1: %+v", len(devices), devices)
	}

	device := devices[0]
	if device.UDID != "00008150-001405441EF8401C" {
		t.Fatalf("UDID = %q", device.UDID)
	}
	if device.Platform != "tvos" {
		t.Fatalf("platform = %q, want tvos", device.Platform)
	}
	if !device.CoreDevice {
		t.Fatal("a devicectl device must be marked as a CoreDevice target")
	}
	if !device.Paired {
		t.Fatal("pairingState paired must be reported as paired")
	}
	if !device.Network || device.USB {
		t.Fatalf("an Apple TV is a network device: network=%v usb=%v", device.Network, device.USB)
	}
	if device.ProductVersion != "18.1" {
		t.Fatalf("version = %q, want 18.1", device.ProductVersion)
	}
	if device.Name != "Гостиная" {
		t.Fatalf("name = %q, want the device name", device.Name)
	}
	if device.ModelName != "Apple TV" {
		t.Fatalf("modelName = %q, want Apple TV", device.ModelName)
	}
}

// Xcode 27 moved the properties under "properties" and stopped reporting
// "reality" for iOS devices. A missing reality means a physical device.
const xcode27DeviceList = `{
  "info" : { "jsonVersion" : 5, "outcome" : "success" },
  "result" : {
    "devices" : [
      {
        "identifier" : "1A2B3C4D-0000-1111-2222-333344445555",
        "properties" : {
          "connection" : { "pairingState" : "paired", "transportType" : "localNetwork" },
          "hardware" : {
            "deviceType" : "appleTV",
            "platform" : "tvOS",
            "productType" : "AppleTV18,1",
            "udid" : "00008150-001405441EF8401C"
          },
          "software" : { "name" : "Гостиная", "osVersionNumber" : "26.0" }
        }
      },
      {
        "identifier" : "ABCDEF00-0000-0000-0000-000000000000",
        "properties" : {
          "connection" : { "pairingState" : "paired", "transportType" : "sameMachine" },
          "hardware" : {
            "deviceType" : "appleTV",
            "platform" : "tvOS",
            "reality" : "simulated",
            "udid" : "SIMULATED-TV"
          }
        }
      }
    ]
  }
}`

func TestParseDevicectlDevicesReadsTheNewLayoutAndDropsSimulators(t *testing.T) {
	devices, err := parseDevicectlDevices([]byte(xcode27DeviceList))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if len(devices) != 1 {
		t.Fatalf("got %d devices, want only the physical one: %+v", len(devices), devices)
	}

	if devices[0].ProductVersion != "26.0" {
		t.Fatalf("version = %q, want 26.0", devices[0].ProductVersion)
	}
	if devices[0].ModelName != "Apple TV" {
		t.Fatalf("modelName = %q", devices[0].ModelName)
	}
}

func TestParseDevicectlDevicesSurvivesATrailingTable(t *testing.T) {
	raw := xcode26DeviceList + "\nName   Identifier   State\n"

	devices, err := parseDevicectlDevices([]byte(raw))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if len(devices) != 1 || devices[0].UDID != "00008150-001405441EF8401C" {
		t.Fatalf("got %+v", devices)
	}
}

func TestParseDevicectlDevicesReportsGarbage(t *testing.T) {
	if _, err := parseDevicectlDevices([]byte("xcrun: error: unable to find utility")); err == nil {
		t.Fatal("a tool error must not look like an empty device list")
	}
}

func TestBuildDevicectlInstallArgs(t *testing.T) {
	got := buildDevicectlInstallArgs("00008150-001405441EF8401C", "/tmp/Smotrim.ipa")
	want := []string{"device", "install", "app", "--device", "00008150-001405441EF8401C", "/tmp/Smotrim.ipa"}

	if len(got) != len(want) {
		t.Fatalf("args = %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("args = %v, want %v", got, want)
		}
	}
}

func TestBuildCoreDevicePairArgs(t *testing.T) {
	got := buildCoreDevicePairArgs(coreDeviceTestIdentifier)
	want := []string{"manage", "pair", "--device", coreDeviceTestIdentifier}

	if len(got) != len(want) {
		t.Fatalf("args = %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("args = %v, want %v", got, want)
		}
	}
}

// The pairing job starts in "pin_required": the code is typed on the Mac while
// the television shows it, so the form has to be ready without waiting for a
// prompt devicectl may not print.
func TestStartCoreDevicePairJobWaitsForTheCode(t *testing.T) {
	dir := t.TempDir()
	tool := writeFakeTool(t, dir, "devicectl", "read code\necho \"paired with $code\"\n")

	t.Setenv(devicectlOverrideEnv, tool)
	// The device list is not part of this test: the box never appears in it.
	stubCoreDevicePairConfirm(t, func(string, string) error { return nil })

	job, err := startCoreDevicePairJob(coreDeviceTestIdentifier, "Гостиная")
	if err != nil {
		t.Fatalf("pairing did not start: %v", err)
	}

	if job.Status != "pin_required" {
		t.Fatalf("status = %q, want pin_required", job.Status)
	}

	if err := pairJobs.writePin(job.ID, "123456"); err != nil {
		t.Fatalf("failed to send the code: %v", err)
	}

	done := waitForPairStatus(t, job.ID, "completed", "error", "cancelled")
	if done.Status != "completed" {
		t.Fatalf("status = %q, error = %q, log = %q", done.Status, done.Error, done.Log)
	}

	if !strings.Contains(done.Log, "paired with 123456") {
		t.Fatalf("the code never reached the tool: %q", done.Log)
	}
}

// The diagnostics panel has to tell "no Apple TV around" apart from "devicectl
// is missing": the first needs the television put into pairing mode, the second
// needs Xcode or a newer macOS.
func TestCoreDeviceDebugInfoReportsTheToolAndTheSetTopBox(t *testing.T) {
	dir := t.TempDir()
	tool := writeFakeTool(t, dir, "devicectl", `
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "--json-output" ]; then out="$arg"; fi
  prev="$arg"
done
cat > "$out" <<'JSON'
`+xcode26DeviceList+`
JSON
`)
	t.Setenv(devicectlOverrideEnv, tool)

	info := coreDeviceDebugInfo()
	if !info.Available {
		t.Fatal("devicectl was not reported as available")
	}

	if info.Tool == "" || !strings.Contains(info.Command, "list devices") {
		t.Fatalf("tool = %q, command = %q", info.Tool, info.Command)
	}

	if len(info.Devices) != 1 {
		t.Fatalf("devices = %v, want the Apple TV", info.Devices)
	}

	if !strings.Contains(info.Devices[0], "00008150-001405441EF8401C") {
		t.Fatalf("device line = %q", info.Devices[0])
	}

	if info.Error != "" {
		t.Fatalf("unexpected error: %q", info.Error)
	}
}

func TestCoreDeviceDebugInfoReportsAToolThatFails(t *testing.T) {
	dir := t.TempDir()
	tool := writeFakeTool(t, dir, "devicectl", "echo 'devicectl: not authorised' >&2\nexit 1\n")
	t.Setenv(devicectlOverrideEnv, tool)

	info := coreDeviceDebugInfo()
	if len(info.Devices) != 0 {
		t.Fatalf("devices = %v, want none", info.Devices)
	}

	if !strings.Contains(info.Error, "not authorised") {
		t.Fatalf("error = %q, want what the tool printed", info.Error)
	}
}

// Without devicectl the panel must not claim the Apple TV is unreachable: the
// classic pairing path still exists, and on older macOS it is the only one.
func TestCoreDeviceChecksPointAtClassicPairingWhenDevicectlIsMissing(t *testing.T) {
	checks := coreDeviceChecks(coreDeviceDebug{Available: false, Error: "devicectl was not found on this Mac"})

	if len(checks) != 2 {
		t.Fatalf("got %d checks, want 2", len(checks))
	}

	if checks[0].LabelKey != "wifi_check_coredevice_tool_classic" {
		t.Fatalf("label = %q, want the classic pairing wording", checks[0].LabelKey)
	}

	if checks[0].OK {
		t.Fatal("a missing devicectl must not be reported as ok")
	}

	if checks[0].Detail != "devicectl was not found on this Mac" {
		t.Fatalf("detail = %q", checks[0].Detail)
	}

	if checks[1].LabelKey != "wifi_check_coredevice_devices_empty" || checks[1].Detail != "0" {
		t.Fatalf("device row = %+v", checks[1])
	}
}

func TestCoreDeviceChecksSayNothingExtraWhenATVIsListed(t *testing.T) {
	checks := coreDeviceChecks(coreDeviceDebug{
		Available: true,
		Tool:      "/usr/bin/devicectl",
		Devices:   []string{"Гостиная · 00008150-001405441EF8401C · tvOS 26.0"},
	})

	if checks[0].LabelKey != "" || !checks[0].OK {
		t.Fatalf("tool row = %+v", checks[0])
	}

	if checks[1].LabelKey != "" || !checks[1].OK {
		t.Fatalf("device row = %+v", checks[1])
	}

	if !strings.Contains(checks[1].Detail, "00008150-001405441EF8401C") {
		t.Fatalf("detail = %q", checks[1].Detail)
	}
}

// Windows has no CoreDevice at all, so the panel must not carry a permanent row
// about a tool that cannot exist there.
func TestCoreDeviceSectionIsMacOnly(t *testing.T) {
	for _, host := range []string{"windows", "linux"} {
		checks, section := coreDeviceSection(host)
		if len(checks) != 0 || section != nil {
			t.Fatalf("%s: checks = %v, section = %+v", host, checks, section)
		}
	}

	dir := t.TempDir()
	tool := writeFakeTool(t, dir, "devicectl", "echo 'no devices' >&2\nexit 1\n")
	t.Setenv(devicectlOverrideEnv, tool)

	checks, section := coreDeviceSection("darwin")
	if len(checks) != 2 || section == nil {
		t.Fatalf("darwin: checks = %v, section = %+v", checks, section)
	}
}

// coreDeviceJsonVersion6List is the shape devicectl 699 (jsonVersion 6) writes: the
// deprecated hardwareProperties lost the UDID, the platform moved to osPlatform,
// and the identifier only survives in a CoreDevice hostname.
const coreDeviceJsonVersion6List = `{
  "info" : {
    "arguments" : ["devicectl", "list", "devices", "--json-output", "/tmp/x.json"],
    "commandType" : "devicectl.list.devices",
    "jsonVersion" : 6,
    "outcome" : "success",
    "version" : "699.4"
  },
  "result" : {
    "devices" : [
      {
        "_deprecationNotice" : {
          "deprecatedFields" : ["hardwareProperties", "deviceProperties", "connectionProperties"],
          "message" : "The fields are deprecated and will be removed in a future release.",
          "replacement" : "properties"
        },
        "capabilities" : [
          { "featureIdentifier" : "com.apple.coredevice.feature.tags", "name" : "Modify Tags" }
        ],
        "connectionProperties" : {
          "authenticationType" : "manualPairing",
          "pairingState" : "paired",
          "tunnelState" : "unavailable",
          "potentialHostnames" : [
            "D-Duo.coredevice.local",
            "F0FC05B2-2854-5B57-8C10-06888BDCDCCB.coredevice.local",
            "00008160-001E58101AC00036.coredevice.local"
          ]
        },
        "deviceProperties" : {
          "name" : "Dima’s Duo",
          "osVersionNumber" : "27.3"
        },
        "hardwareProperties" : {
          "deviceType" : "iPhone",
          "ecid" : 1234567890123,
          "osPlatform" : "iOS",
          "productFamily" : "iPhone",
          "productType" : "iPhone19,4",
          "serialNumber" : "",
          "supportedCPUTypes" : [
            { "name" : "arm64e", "type" : 16777228 }
          ]
        }
      },
      {
        "connectionProperties" : {
          "pairingState" : "paired",
          "potentialHostnames" : ["00008150-001405441EF8401C.coredevice.local"]
        },
        "deviceProperties" : { "name" : "Гостиная", "osVersionNumber" : "27.1" },
        "hardwareProperties" : {
          "deviceType" : "appleTV",
          "osPlatform" : "tvOS",
          "productFamily" : "AppleTV",
          "productType" : "AppleTV18,1"
        }
      }
    ]
  }
}`

// Newer devicectl builds stopped writing hardwareProperties.udid. Without the
// hostname fallback every entry looked unusable, and the panel told the user the
// Apple TV was missing while its JSON sat right next to the claim.
func TestParseDevicectlDevicesRecoversTheUDIDFromCoreDeviceHostnames(t *testing.T) {
	devices, err := parseDevicectlDevices([]byte(coreDeviceJsonVersion6List))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(devices) != 1 {
		t.Fatalf("expected the Apple TV only, got %+v", devices)
	}

	if devices[0].UDID != "00008150-001405441EF8401C" {
		t.Fatalf("udid = %q", devices[0].UDID)
	}

	if devices[0].Name != "Гостиная" || devices[0].ProductVersion != "27.1" {
		t.Fatalf("device = %+v", devices[0])
	}

	if !devices[0].Paired || !devices[0].CoreDevice {
		t.Fatalf("device = %+v", devices[0])
	}
}

// osPlatform replaced the deprecated platform key, so the set-top box has to be
// recognised by either of them, or by the product family.
func TestCoreDeviceRecognisesASetTopBoxByItsRenamedPlatform(t *testing.T) {
	entry := devicectlEntry{}
	entry.Hardware.DeviceType = "appleTV"
	entry.Hardware.OSPlatform = "tvOS"

	if !entry.isAppleTV() {
		t.Fatal("osPlatform tvOS was not recognised")
	}

	family := devicectlEntry{}
	family.Hardware.ProductFamily = "AppleTV"

	if !family.isAppleTV() {
		t.Fatal("productFamily AppleTV was not recognised")
	}

	phone := devicectlEntry{}
	phone.Hardware.DeviceType = "iPhone"
	phone.Hardware.OSPlatform = "iOS"
	phone.Hardware.ProductFamily = "iPhone"

	if phone.isAppleTV() {
		t.Fatal("a phone was taken for a set-top box")
	}
}

// The dump exists so a user can see what devicectl said. The boilerplate it
// dropped is identical for every device and used to eat the whole panel.
func TestCoreDeviceDebugDumpDropsTheBoilerplate(t *testing.T) {
	dump := coreDeviceDebugDump(coreDeviceJsonVersion6List, coreDeviceDebugOutputLimit)

	if strings.Contains(dump, "_deprecationNotice") || strings.Contains(dump, "supportedCPUTypes") {
		t.Fatalf("boilerplate survived the dump: %s", dump[:min(len(dump), 200)])
	}

	if !strings.Contains(dump, "Гостиная") || !strings.Contains(dump, "00008150-001405441EF8401C.coredevice.local") {
		t.Fatalf("the set-top box is missing from the dump: %s", dump)
	}

	if len(dump) >= len(coreDeviceJsonVersion6List) {
		t.Fatalf("dump %d bytes, raw %d bytes", len(dump), len(coreDeviceJsonVersion6List))
	}
}

// A truncated dump has to say it was truncated: a missing Apple TV must not look
// like a device devicectl simply did not print.
func TestCoreDeviceDebugDumpMarksItsOwnTruncation(t *testing.T) {
	dump := coreDeviceDebugDump(coreDeviceJsonVersion6List, 64)

	if !strings.HasSuffix(dump, "…") {
		t.Fatalf("dump = %q", dump)
	}
}

// "0 set-top boxes" next to the phone devicectl did find says where to look next.
func TestCoreDeviceSeenDevicesListsPhonesToo(t *testing.T) {
	seen := coreDeviceSeenDevices(coreDeviceJsonVersion6List)

	if len(seen) != 2 {
		t.Fatalf("seen = %v", seen)
	}

	if !strings.Contains(seen[0], "Dima’s Duo") || !strings.Contains(seen[0], "iPhone19,4") {
		t.Fatalf("seen[0] = %q", seen[0])
	}

	if !strings.Contains(seen[1], "Гостиная") {
		t.Fatalf("seen[1] = %q", seen[1])
	}
}

// The empty-device row names what devicectl did see instead of a bare zero.
func TestCoreDeviceChecksListWhatDevicectlFoundInstead(t *testing.T) {
	info := coreDeviceDebug{
		Available: true,
		Tool:      "/usr/bin/devicectl",
		Seen:      []string{"Dima’s Duo · iPhone19,4 · 27.3"},
	}

	checks := coreDeviceChecks(info)

	if len(checks) != 2 {
		t.Fatalf("checks = %+v", checks)
	}

	if checks[1].OK {
		t.Fatalf("the device check passed without a set-top box: %+v", checks[1])
	}

	if !strings.Contains(checks[1].Detail, "Dima’s Duo") {
		t.Fatalf("detail = %q", checks[1].Detail)
	}
}

// coreDeviceJsonVersion6Properties is one Apple TV exactly as devicectl 699 wrote
// it: the legacy blocks plus the "properties" copy, where the version is an
// object instead of a string. Decoding that object into a string used to fail the
// whole list, so the panel reported zero set-top boxes for an answer that
// contained this one.
const coreDeviceJsonVersion6Properties = `{
  "info" : { "jsonVersion" : 6, "outcome" : "success", "version" : "699.4" },
  "result" : {
    "devices" : [
      {
        "connectionProperties" : {
          "authenticationType" : "manualPairing",
          "lastConnectionDate" : "2026-12-13T14:36:00.000Z",
          "pairingState" : "paired",
          "potentialHostnames" : [
            "Gostinaa.coredevice.local",
            "4A67982A-B959-5E7F-8204-09D74B2F3BB5.coredevice.local",
            "00008150-001405441EF8401C.coredevice.local"
          ],
          "transportType" : "localNetwork",
          "tunnelState" : "disconnected"
        },
        "deviceProperties" : {
          "bootState" : "booted",
          "developerModeStatus" : "enabled",
          "name" : "Гостиная",
          "osBuildUpdate" : "24K311",
          "osVersionNumber" : "27.3"
        },
        "hardwareProperties" : {
          "cpuType" : { "name" : "arm64e", "subType" : -2147483646, "type" : 16777228 },
          "deviceType" : "appleTV",
          "ecid" : 5635289669713948,
          "marketingName" : "Apple TV 4K (4th generation)",
          "osPlatform" : "tvOS",
          "platform" : "tvOS",
          "productFamily" : "appleTV",
          "productType" : "AppleTV18,1",
          "reality" : "physical",
          "serialNumber" : "D90TVDJQMN",
          "udid" : "00008150-001405441EF8401C"
        },
        "identifier" : "4A67982A-B959-5E7F-8204-09D74B2F3BB5",
        "properties" : {
          "connection" : {
            "lastConnectionDate" : 818865360,
            "pairingState" : "paired",
            "state" : "disconnected",
            "transportType" : "localNetwork"
          },
          "hardware" : {
            "cpuCount" : { "logicalCores" : 5, "packages" : 1, "physicalCores" : 5 },
            "cpuType" : { "subtype" : 18446744071562068000, "type" : 16777228 },
            "deviceType" : "appleTV",
            "ecid" : 5635289669713948,
            "fidelity" : "physical",
            "marketingName" : "Apple TV 4K (4th generation)",
            "osPlatform" : "tvOS",
            "productFamily" : "appleTV",
            "productType" : "AppleTV18,1",
            "reality" : "physical",
            "serialNumber" : "D90TVDJQMN",
            "udid" : "00008150-001405441EF8401C"
          },
          "software" : {
            "osBuildUpdate" : { "name" : "24K311", "trainProgram" : "tvOS" },
            "osBuildVersions" : { "buildVersion" : { "name" : "24K311" } },
            "osVersionNumber" : {
              "components" : [27, 3, 0, 0, 0],
              "originalComponentsCount" : 2,
              "stringValue" : "27.3"
            }
          },
          "state" : { "bootState" : "booted", "name" : "Гостиная" }
        },
        "propertyDisplayNames" : null,
        "visibilityClass" : "default"
      }
    ]
  }
}`

func TestParseDevicectlDevicesReadsTheVersionObjectOfJsonVersion6(t *testing.T) {
	devices, err := parseDevicectlDevices([]byte(coreDeviceJsonVersion6Properties))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(devices) != 1 {
		t.Fatalf("devices = %+v", devices)
	}

	device := devices[0]

	if device.UDID != "00008150-001405441EF8401C" {
		t.Fatalf("udid = %q", device.UDID)
	}

	if device.ProductVersion != "27.3" {
		t.Fatalf("version = %q", device.ProductVersion)
	}

	if device.Name != "Гостиная" || device.ModelName != "Apple TV 4K (4th generation)" {
		t.Fatalf("device = %+v", device)
	}
}

// A version written in a shape nobody expected must not cost the device: an
// Apple TV with no version is still an Apple TV.
func TestDevicectlVersionSurvivesAnUnknownShape(t *testing.T) {
	raw := `{"result":{"devices":[{"connectionProperties":{"pairingState":"paired"},
		"deviceProperties":{"name":"Гостиная","osVersionNumber":{"unexpected":true}},
		"hardwareProperties":{"deviceType":"appleTV","udid":"00008150-001405441EF8401C"}}]}}`

	devices, err := parseDevicectlDevices([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(devices) != 1 || devices[0].UDID != "00008150-001405441EF8401C" {
		t.Fatalf("devices = %+v", devices)
	}

	if devices[0].ProductVersion != "" {
		t.Fatalf("version = %q", devices[0].ProductVersion)
	}
}
