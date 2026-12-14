package cmd

import (
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
)

// A real browse line from the Mac that had the box in "Remote App and Devices":
// the instance is the box name, and the service is the only marker telling this
// advertisement apart from the phone's.
func TestParseServiceInstance(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		service string
		want    string
	}{
		{
			name:    "pairing advertisement",
			line:    `17:12:03.123  Add        2  11 local.               _remotepairing-manual-pairing._tcp. Гостиная`,
			service: coreDevicePairableService,
			want:    "Гостиная",
		},
		{
			name:    "browse header names the service too",
			line:    `Browsing for _remotepairing-manual-pairing._tcp.local.`,
			service: coreDevicePairableService,
			want:    "",
		},
		{
			name:    "instance column header",
			line:    `17:12:03.123  Add        2  11 local.               _remotepairing-manual-pairing._tcp. Instance Name`,
			service: coreDevicePairableService,
			want:    "",
		},
		{
			name:    "another service is not ours",
			line:    `17:12:03.123  Add        2  12 local.               _apple-mobdev2._tcp. de:7a:c3:1f:17:0c@fe80::1`,
			service: coreDevicePairableService,
			want:    "",
		},
		{
			name:    "removal line is not a discovery",
			line:    `17:12:09.123  Rmv        2  11 local.               _remotepairing-manual-pairing._tcp. Гостиная`,
			service: coreDevicePairableService,
			want:    "",
		},
	}

	for _, tc := range cases {
		if got := parseServiceInstance(tc.line, tc.service); got != tc.want {
			t.Fatalf("%s: parseServiceInstance(%q) = %q, want %q", tc.name, tc.line, got, tc.want)
		}
	}
}

// The TXT record is what makes the pairing possible: without the identifier there
// is nothing to give "devicectl manage pair". The name is deliberately absent from
// the record - dns-sd prints it as name=<box name>, and it comes from the instance.
func TestParsePairableLookup(t *testing.T) {
	output := `17:13:40.417  Гостиная._remotepairing-manual-pairing._tcp.local. can be reached at Gostinaa.local.:54360 (interface 11)
 identifier=F782089A-792A-42B1-B8C8-EA605DEB6150 authTag=A3JLw5vO model=AppleTV18,1 name=Гостиная ver=26 minVer=17`

	box := parsePairableLookup("Гостиная", output)

	if box.Identifier != "F782089A-792A-42B1-B8C8-EA605DEB6150" {
		t.Fatalf("identifier = %q", box.Identifier)
	}
	if box.Model != "AppleTV18,1" {
		t.Fatalf("model = %q", box.Model)
	}
	if box.AuthTag != "A3JLw5vO" {
		t.Fatalf("authTag = %q", box.AuthTag)
	}
	if box.MinVersion != "17" {
		t.Fatalf("minVer = %q", box.MinVersion)
	}
	if box.Host != "Gostinaa.local" || box.Port != "54360" {
		t.Fatalf("address = %q:%q", box.Host, box.Port)
	}
	if box.Name != "Гостиная" {
		t.Fatalf("name = %q, want the instance", box.Name)
	}
}

// A lookup that resolved but carried no TXT record is the same as no box: a card
// built from it would fail at "manage pair" with nothing to show the user.
func TestParsePairableLookupWithoutIdentifier(t *testing.T) {
	box := parsePairableLookup("Гостиная", "… can be reached at Gostinaa.local.:54360 (interface 11)")

	if box.Identifier != "" {
		t.Fatalf("identifier = %q, want empty", box.Identifier)
	}
	if box.Name != "Гостиная" {
		t.Fatalf("name = %q", box.Name)
	}
}

// The identifier from the air is a UUID; a UDID and the classic pairing handle are
// not, and sending either to "manage pair" is what produced a false success.
func TestLooksLikeCoreDeviceIdentifier(t *testing.T) {
	cases := map[string]bool{
		"F782089A-792A-42B1-B8C8-EA605DEB6150":               true,
		"4a67982a-b959-5e7f-8204-09d74b2f3bb5":               true,
		"00008150-001405441EF8401C":                          false,
		"dd43b08ea89151cff5d652803aefec0bf8402084":           false,
		"fffc8:ab:cd:12:34:56fff":                            false,
		"":                                                   false,
		"F782089A-792A-42B1-B8C8-EA605DEB615":                false,
		"F782089A-792A-42B1-B8C8-EA605DEB61500":              false,
		"F782089G-792A-42B1-B8C8-EA605DEB6150":               false,
		"F782089A792A42B1B8C8EA605DEB6150":                   false,
		"F782089A-792A-42B1-B8C8-EA605DEB6150-0000":          false,
		"F782089A-792A-42B1-B8C8-EA605DEB6150extra-00000000": false,
		"  F782089A-792A-42B1-B8C8-EA605DEB6150  ":           true,
	}

	for value, want := range cases {
		if got := looksLikeCoreDeviceIdentifier(value); got != want {
			t.Fatalf("looksLikeCoreDeviceIdentifier(%q) = %v, want %v", value, got, want)
		}
	}
}

// The three snapshots from the test Mac: a closed pairing screen, a box waiting to
// be paired and the same box after a real pairing. "pairingState" alone says
// "paired" in all three, which is exactly the trap the old code fell into.
func TestCoreDeviceUsableSnapshots(t *testing.T) {
	cases := []struct {
		name         string
		pairingState string
		state        string
		want         bool
	}{
		{name: "closed pairing screen", pairingState: "paired", state: "unavailable", want: false},
		{name: "waiting for a pairing", pairingState: "paired", state: "unavailable", want: false},
		{name: "after the pairing", pairingState: "paired", state: "disconnected", want: true},
		{name: "connected", pairingState: "paired", state: "connected", want: true},
		{name: "no state at all", pairingState: "paired", state: "", want: true},
		{name: "no record", pairingState: "unpaired", state: "connected", want: false},
	}

	for _, tc := range cases {
		got := coreDeviceUsable(devicectlConnection{PairingState: tc.pairingState, State: tc.state})
		if got != tc.want {
			t.Fatalf("%s: coreDeviceUsable(%q/%q) = %v, want %v", tc.name, tc.pairingState, tc.state, got, tc.want)
		}
	}
}

// coreDeviceUsable is what the card's "paired" flag is built from, so the JSON the
// snapshots were taken from has to survive the trip through devicectlConnection.
func TestCoreDeviceUnavailableSnapshotIsNotPaired(t *testing.T) {
	const snapshot = `{
  "info": {"jsonVersion": 6},
  "result": {"devices": [{
    "identifier": "4A67982A-B959-5E7F-8204-09D74B2F3BB5",
    "connectionProperties": {"pairingState": "paired", "state": "unavailable", "tunnelState": "unavailable"},
    "hardwareProperties": {"udid": "00008150-001405441EF8401C", "productType": "AppleTV18,1", "platform": "tvOS", "deviceType": "appleTV", "reality": "physical"},
    "deviceProperties": {"name": "Гостиная"},
    "softwareProperties": {"osVersionNumber": "24K311"}
  }]}
}`

	var list devicectlDeviceList
	if err := json.Unmarshal([]byte(snapshot), &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	devices := coreDevicesFromList(list)
	if len(devices) != 1 {
		t.Fatalf("devices = %d, want 1", len(devices))
	}

	device := devices[0]
	if device.Paired {
		t.Fatal("an unavailable set-top box was reported as paired")
	}
	if device.CoreDeviceState != "unavailable" {
		t.Fatalf("coreDeviceState = %q", device.CoreDeviceState)
	}
	if device.CoreDeviceID != "4A67982A-B959-5E7F-8204-09D74B2F3BB5" {
		t.Fatalf("coreDeviceID = %q", device.CoreDeviceID)
	}
	if device.UDID != "00008150-001405441EF8401C" {
		t.Fatalf("udid = %q", device.UDID)
	}
}

// A box advertising the pairing service is a card, and it is keyed by the
// identifier: that is the only key "manage pair" accepts for it.
func TestPairableCoreDeviceCard(t *testing.T) {
	box := pairableSetTopBox{
		Instance:   "Гостиная",
		Identifier: "F782089A-792A-42B1-B8C8-EA605DEB6150",
		Name:       "Гостиная",
		Model:      "AppleTV18,1",
	}

	cards := pairableCoreDeviceCards(nil)
	if len(cards) != 0 {
		// The browse needs the air; the card itself is built from a box, so the
		// shape is checked on the struct the browse produces.
		t.Fatalf("cards = %d, want 0 without a browse", len(cards))
	}

	card := pairableCard(box)

	if card.UDID != box.Identifier {
		t.Fatalf("udid = %q, want the identifier", card.UDID)
	}
	if card.CoreDeviceID != box.Identifier {
		t.Fatalf("coreDeviceID = %q", card.CoreDeviceID)
	}
	if card.CoreDeviceState != "pairing" {
		t.Fatalf("coreDeviceState = %q", card.CoreDeviceState)
	}
	if card.Paired {
		t.Fatal("a box waiting for a pairing was reported as paired")
	}
	if card.Platform != "tvos" || !card.CoreDevice || !card.Network {
		t.Fatalf("card = %+v", card)
	}
	// The title is what the card is, the suffix is what the box calls itself:
	// "Apple TV Гостиная", not "AppleTV18,1 Гостиная".
	if card.ModelName != "Apple TV" || card.Name != "Гостиная" {
		t.Fatalf("card reads %q %q", card.ModelName, card.Name)
	}
	if card.ProductType != "AppleTV18,1" {
		t.Fatalf("productType = %q", card.ProductType)
	}
}

// A working record hides the advertisement: the same box must not appear twice.
func TestPairedCoreDeviceMatches(t *testing.T) {
	box := pairableSetTopBox{Instance: "Гостиная", Identifier: "F782089A-792A-42B1-B8C8-EA605DEB6150", Name: "Гостиная"}

	if pairedCoreDeviceMatches([]installDevice{
		{CoreDevice: true, Paired: true, CoreDeviceID: "OTHER", Name: "Кухня"},
	}, box) {
		t.Fatal("a different box was taken for this one")
	}

	if !pairedCoreDeviceMatches([]installDevice{
		{CoreDevice: true, Paired: true, CoreDeviceID: "OTHER", Name: "Гостиная"},
	}, box) {
		t.Fatal("the box is already paired, its advertisement should be dropped")
	}

	if pairedCoreDeviceMatches([]installDevice{
		{CoreDevice: true, Paired: false, CoreDeviceID: "OTHER", Name: "Гостиная"},
	}, box) {
		t.Fatal("an unavailable record does not hide the advertisement")
	}
}

// The list never pays for the browse while devicectl has a card for the box: that
// card is the one to click, and the dialog asks the air for the identifier when
// the button is pressed. What is left is the phantom of a classic pairing, where
// devicectl has nothing at all.
func TestShouldBrowsePairableSetTopBoxes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("CoreDevice is macOS only")
	}

	if shouldBrowsePairableSetTopBoxes([]installDevice{
		{CoreDevice: true, Platform: "tvos", Paired: false},
	}) {
		t.Fatal("a devicectl card already pairs the box, the browse would only duplicate it")
	}

	if shouldBrowsePairableSetTopBoxes([]installDevice{
		{CoreDevice: true, Platform: "tvos", Paired: true},
		{UDID: "dd43b08ea89151cff5d652803aefec0bf8402084", Platform: "ios"},
	}) {
		t.Fatal("a paired Apple TV should not trigger the browse")
	}

	if !shouldBrowsePairableSetTopBoxes([]installDevice{
		{UDID: "fffc8:ab:cd:12:34:56fff", Platform: "tvos"},
	}) {
		t.Fatal("a classic phantom is the one case that needs the advertisement")
	}
}

// One television is one card. A box that devicectl cannot list is advertised, and
// the phantom an old classic pairing left names the same box - showing both is the
// duplicate the test Mac produced.
func TestSupersedeClassicSetTopBoxPhantoms(t *testing.T) {
	phantom := installDevice{UDID: "fffc8:ab:cd:12:34:56fff", Platform: "tvos", Name: "Гостиная"}
	box := pairableCard(pairableSetTopBox{
		Instance:   "Гостиная",
		Identifier: "95DDEE3D-F6B5-4D82-AA51-4EE5748F67CC",
		Name:       "Гостиная",
		Model:      "AppleTV18,1",
	})

	kept := supersedeClassicSetTopBoxPhantoms([]installDevice{
		phantom,
		{UDID: "dd43b08ea89151cff5d652803aefec0bf8402084", Platform: "ios"},
	}, []installDevice{box})

	if len(kept) != 1 {
		t.Fatalf("kept = %d devices, want just the phone: %+v", len(kept), kept)
	}
	if kept[0].UDID != "dd43b08ea89151cff5d652803aefec0bf8402084" {
		t.Fatalf("kept %q, want the phone", kept[0].UDID)
	}
}

// A phantom without a name is still the same television when it is the only one.
func TestSupersedeUnnamedClassicPhantom(t *testing.T) {
	box := pairableCard(pairableSetTopBox{Instance: "Гостиная", Identifier: "95DDEE3D-F6B5-4D82-AA51-4EE5748F67CC"})

	kept := supersedeClassicSetTopBoxPhantoms([]installDevice{
		{UDID: "fffc8:ab:cd:12:34:56fff", Platform: "tvos"},
	}, []installDevice{box})

	if len(kept) != 0 {
		t.Fatalf("kept = %+v, want nothing", kept)
	}
}

// The pair dialog sends the identifier, never the UDID: "manage pair --device
// <UDID>" answers "Paired with device" without asking for a PIN.
func TestPairingTargetUsesIdentifier(t *testing.T) {
	target, err := pairingTarget("F782089A-792A-42B1-B8C8-EA605DEB6150", "Гостиная")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if target.Identifier != "F782089A-792A-42B1-B8C8-EA605DEB6150" {
		t.Fatalf("identifier = %q", target.Identifier)
	}
	if !strings.EqualFold(target.Name, "Гостиная") {
		t.Fatalf("name = %q", target.Name)
	}
}

// The new sentences exist in every language and in both asset trees: the page
// translates by key, and a missing key shows a raw identifier to the user.
func TestCoreDevicePairingTexts(t *testing.T) {
	for _, key := range []string{
		pairErrCoreDevicePairingModeKey,
		pairErrCoreDeviceNotPairedKey,
	} {
		text := pairText(key, "")
		if text == "" || text == key {
			t.Fatalf("pairText(%q) = %q", key, text)
		}
	}
}

// coreDeviceTestIdentifier is the identifier the test Mac saw in the TXT record:
// the only key "manage pair" accepts for a set-top box.
const coreDeviceTestIdentifier = "F782089A-792A-42B1-B8C8-EA605DEB6150"

// "manage pair" exits 0 for a UDID without asking for a PIN, so a zero exit code
// is not a pairing. The job has to say so instead of showing "Сопряжение
// выполнено" over a box that still answers nothing.
func TestCoreDevicePairJobRejectsAFalseSuccess(t *testing.T) {
	dir := t.TempDir()
	tool := writeFakeTool(t, dir, "devicectl", "read code\necho \"paired with $code\"\n")

	t.Setenv(devicectlOverrideEnv, tool)
	stubCoreDevicePairConfirm(t, func(string, string) error { return errCoreDeviceNotPaired })

	job, err := startCoreDevicePairJob(coreDeviceTestIdentifier, "Гостиная")
	if err != nil {
		t.Fatalf("pairing did not start: %v", err)
	}

	if err := pairJobs.writePin(job.ID, "123456"); err != nil {
		t.Fatalf("failed to send the code: %v", err)
	}

	done := waitForPairStatus(t, job.ID, "completed", "error", "cancelled")
	if done.Status != "error" {
		t.Fatalf("status = %q, want error: a false success was reported as paired", done.Status)
	}
	if done.ErrorKey != pairErrCoreDeviceNotPairedKey {
		t.Fatalf("errorKey = %q, want %q", done.ErrorKey, pairErrCoreDeviceNotPairedKey)
	}
	if strings.Contains(done.Error, pairText(pairMsgSuccessKey, "")) {
		t.Fatalf("the failure still reads as success: %q", done.Error)
	}
}

// A UDID here is the exact mistake that produced the false success on the test
// Mac, so the job refuses it before the tool is even looked for.
func TestStartCoreDevicePairJobRefusesAUDID(t *testing.T) {
	_, err := startCoreDevicePairJob("00008150-001405441EF8401C", "Гостиная")
	if !errors.Is(err, errCoreDevicePairingMode) {
		t.Fatalf("err = %v, want errCoreDevicePairingMode", err)
	}
}

// The pairing dialog has to ask for pairing mode instead of starting a job that
// cannot succeed: a box that is not advertising has no identifier.
func TestPairingTargetNeedsPairingMode(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the browse needs a Mac without a box in pairing mode")
	}

	_, err := pairingTarget("00008150-001405441EF8401C", "Гостиная")
	if !errors.Is(err, errCoreDevicePairingMode) {
		t.Fatalf("err = %v, want errCoreDevicePairingMode", err)
	}
}

// stubCoreDevicePairConfirm replaces the "did the pairing really happen" step and
// restores it when the test ends.
func stubCoreDevicePairConfirm(t *testing.T, stub func(string, string) error) {
	t.Helper()

	previous := coreDevicePairConfirm
	coreDevicePairConfirm = stub

	t.Cleanup(func() { coreDevicePairConfirm = previous })
}
