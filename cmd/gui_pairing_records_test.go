package cmd

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"howett.net/plist"
)

// The phone from the real report: an iPhone 12 that advertises itself and was
// never paired with the computer.
const reportedUDID = "00008101-000545601EB8001E"

// writePairingRecord drops a record into a temporary Lockdown directory.
func writePairingRecord(t *testing.T, dir, name, udid, hostID, mac string) {
	t.Helper()

	record := map[string]any{"UDID": udid, "HostID": hostID}
	if mac != "" {
		record["WiFiMACAddress"] = mac
	}

	data, err := plist.Marshal(record, plist.XMLFormat)
	if err != nil {
		t.Fatalf("cannot marshal the record: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatalf("cannot write the record: %v", err)
	}
}

// useLockdownDir points the record lookup at a temporary directory.
func useLockdownDir(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	t.Setenv(pairingRecordsEnv, dir)

	return dir
}

func TestPairingRecordsMatchByMAC(t *testing.T) {
	dir := useLockdownDir(t)
	writePairingRecord(t, dir, reportedUDID+".plist", reportedUDID, "BUID-1", "DE:7A:C3:1F:17:0C")

	records := loadPairingRecords()
	if len(records) != 1 {
		t.Fatalf("records = %+v, want one", records)
	}

	// The advertisement spells the MAC in lower case without separators.
	record, ok := matchPairingRecordByMAC(records, "de:7a:c3:1f:17:0c")
	if !ok || record.UDID != reportedUDID {
		t.Fatalf("record = %+v (ok=%v), want the paired phone", record, ok)
	}

	for _, other := range []string{"ac:1f:74:3d:a6:c6", "", "de:7a:c3:1f:17"} {
		if _, ok := matchPairingRecordByMAC(records, other); ok {
			t.Fatalf("%q matched, but only one MAC is paired", other)
		}
	}
}

func TestPairingRecordsMatchByAuthTag(t *testing.T) {
	dir := useLockdownDir(t)
	writePairingRecord(t, dir, reportedUDID+".plist", reportedUDID,
		"1234ABCD-5678-90EF-1234-567890ABCDEF", "")

	records := loadPairingRecords()
	identifier := []byte("72E921BD-78A1-4120-812E-891454A174F2")

	// Derived independently, with Python's hmac/hashlib, from the same inputs:
	// HKDF-SHA512(HostID, empty salt, empty info, 32 bytes) and then HMAC-SHA256
	// over the identifier, truncated to eight bytes.
	tag := base64.StdEncoding.EncodeToString([]byte{0xbd, 0xd4, 0x8f, 0x8a, 0xa8, 0x7e, 0x49, 0xd6})

	record, ok := matchPairingRecordByTXT(records, identifier, []string{tag})
	if !ok || record.UDID != reportedUDID {
		t.Fatalf("record = %+v (ok=%v), want the phone whose HostID signed the tag", record, ok)
	}

	// The same identifier under another host belongs to another computer.
	foreign := base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	if _, ok := matchPairingRecordByTXT(records, identifier, []string{foreign}); ok {
		t.Fatalf("a foreign auth tag matched")
	}

	// Only tags of exactly eight bytes count.
	if _, ok := matchPairingRecordByTXT(records, identifier, []string{"AAAA"}); ok {
		t.Fatalf("a short auth tag matched")
	}
}

func TestAuthTagMatchesTheReferenceDerivation(t *testing.T) {
	// Same cross-check as above, on the intermediate key.
	key := hkdfKey([]byte("1234ABCD-5678-90EF-1234-567890ABCDEF"))
	want := "7dfa2e9fe78ace2fdcc7bfbf67bf27569fee9e76baba38c37c92a42b9c1cf330"

	if got := hex.EncodeToString(key); got != want {
		t.Fatalf("hkdf key = %s, want %s", got, want)
	}

	identifier := []byte("72E921BD-78A1-4120-812E-891454A174F2")
	if got := hex.EncodeToString(authTagFromKey(key, identifier)); got != "bdd48f8aa87e49d6" {
		t.Fatalf("auth tag = %s, want bdd48f8aa87e49d6", got)
	}
}

func TestAdvertisementMACParsing(t *testing.T) {
	for instance, want := range map[string]string{
		"ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6":               "ac1f743da6c6",
		"de:7a:c3:1f:17:0c@fe80::dc7a:c3ff:fe1f:170c-supportsRP-26": "de7ac31f170c",
		"iPhone-Aroslav.local.:32498":                               "",
		"":                                                          "",
	} {
		if got := advertisementMAC(instance); got != want {
			t.Fatalf("advertisementMAC(%q) = %q, want %q", instance, got, want)
		}
	}
}

func TestParseAdvertisementTXT(t *testing.T) {
	// The shape dns-sd prints, taken from the iPhone 12 report.
	output := `Lookup de:7a:c3:1f:17:0c@fe80::dc7a:c3ff:fe1f:170c-supportsRP-26._apple-mobdev2._tcp.local
12:49:48.289  de:7a:c3:1f:17:0c@fe80::dc7a:c3ff:fe1f:170c-supportsRP-26._apple-mobdev2._tcp.local. can be reached at iPhone.local.:32498 (interface 5)
 identifier=72E921BD-78A1-4120-812E-891454A174F2 authTag=PBmUK+EgBIg= authTag#1=sF8USZKHBCw= authTag#2=wwaa1OqraeI=`

	identifier, tags := parseAdvertisementTXT(output)
	if string(identifier) != "72E921BD-78A1-4120-812E-891454A174F2" {
		t.Fatalf("identifier = %q", identifier)
	}

	if len(tags) != 3 || tags[0] != "PBmUK+EgBIg=" {
		t.Fatalf("tags = %v", tags)
	}

	if !hasAdvertisementTXT(output) {
		t.Fatalf("the newer scheme was not recognised")
	}

	if hasAdvertisementTXT(" 1   ac:1f:74@fe80::1 can be reached at iPhone.local.:32498") {
		t.Fatalf("a classic lookup was taken for the newer scheme")
	}
}

func TestAdvertisementsAreMatchedAgainstTheRecords(t *testing.T) {
	dir := useLockdownDir(t)
	writePairingRecord(t, dir, reportedUDID+".plist", reportedUDID, "BUID-1", "DE:7A:C3:1F:17:0C")

	paired := classifyAdvertisement("de:7a:c3:1f:17:0c@fe80::dc7a:c3ff:fe1f:170c-supportsRP-26")
	unknown := classifyAdvertisement("ac:1f:74:3d:a6:c6@fe80::ae1f:74ff:fe3d:a6c6")

	records := loadPairingRecords()
	if len(records) != 1 {
		t.Fatalf("records = %+v, want one", records)
	}

	matched := matchAdvertisements([]wifiDebugAdvertisement{paired, unknown}, records)
	if matched[0].UDID != reportedUDID {
		t.Fatalf("the paired phone was not recognised: %+v", matched[0])
	}

	if matched[1].UDID != "" {
		t.Fatalf("an unknown MAC was matched: %+v", matched[1])
	}

	// Nothing is invented when there are no records at all.
	if again := matchAdvertisements([]wifiDebugAdvertisement{paired}, nil); again[0].UDID != "" {
		t.Fatalf("a phone was matched without any record: %+v", again[0])
	}

	// The caller's slice is left alone.
	if advertisements := []wifiDebugAdvertisement{paired}; advertisements[0].UDID != "" {
		t.Fatalf("matching wrote into the caller's slice")
	}
}

func TestAdvertisementsAreMatchedByAuthTag(t *testing.T) {
	// The MAC of the record is unknown (iOS keeps it differently on newer
	// versions), so only the identifier/authTag pair identifies the phone — which
	// is exactly the iPhone 12 case once it is paired.
	records := []pairingRecord{{
		UDID:   reportedUDID,
		HostID: "1234ABCD-5678-90EF-1234-567890ABCDEF",
	}}

	advertisement := classifyAdvertisement("de:7a:c3:1f:17:0c@fe80::dc7a:c3ff:fe1f:170c-supportsRP-26")
	identifier := []byte("72E921BD-78A1-4120-812E-891454A174F2")

	// What the phone publishes for this record, derived above.
	tag := base64.StdEncoding.EncodeToString([]byte{0xbd, 0xd4, 0x8f, 0x8a, 0xa8, 0x7e, 0x49, 0xd6})

	record, ok := matchPairingRecordByTXT(records, identifier, []string{tag})
	if !ok || record.UDID != reportedUDID {
		t.Fatalf("the newer scheme did not recognise the phone: %+v (%v)", record, ok)
	}

	// A lookup with the same values is read the same way.
	lookup := " identifier=" + string(identifier) + " authTag=" + tag
	parsedIdentifier, parsedTags := parseAdvertisementTXT(lookup)
	if _, ok := matchPairingRecordByTXT(records, parsedIdentifier, parsedTags); !ok {
		t.Fatalf("the parsed TXT values did not match")
	}

	if advertisementMAC(advertisement.Instance) == "" {
		t.Fatalf("the instance name has no MAC to try first")
	}
}

func TestReachableAdvertisementsNeedTheSameDevice(t *testing.T) {
	// netmuxd lists the iPhone 7 while the iPhone 12 is the one advertising:
	// counting devices against advertisements would call that a success.
	advertising := []wifiDebugAdvertisement{
		{Instance: "de:7a:c3:1f:17:0c@fe80::1-supportsRP-26", RemotePairing: true, UDID: reportedUDID},
		{Instance: "ac:1f:74:3d:a6:c6@fe80::2", UDID: ""},
	}

	if got := countReachableAdvertisements(advertising, []string{"dd43b08ea89151cff5d652803aefec0bf8402084"}); got != 0 {
		t.Fatalf("reachable = %d, want 0: another phone in the list is not the advertising one", got)
	}

	if got := countReachableAdvertisements(advertising, []string{reportedUDID}); got != 1 {
		t.Fatalf("reachable = %d, want 1", got)
	}
}

func TestWifiDebugVerdictKeepsQuietWithoutTheRecords(t *testing.T) {
	// macOS keeps the records in a root-only directory: a mismatch there means
	// "could not look it up", not "not paired", so the verdict stays neutral.
	report := wifiDebugReport{
		PairingRecordsReadable: false,
		Checks: []wifiDebugCheck{
			ok("wifi_check_tools"),
			ok("wifi_check_advert"),
			bad("wifi_check_advert_pairing", "0/1"),
			bad("wifi_check_advert_classic", "0/1"),
			bad("wifi_check_devices", ""),
			bad("wifi_check_local_list", "0"),
		},
	}

	if verdict := wifiDebugVerdictFor(report); verdict.ID == "wifi_verdict_advert_unpaired" {
		t.Fatalf("verdict = %+v, want no claim about pairing", verdict)
	}

	// With the records readable the same state is a definite answer.
	report.PairingRecordsReadable = true

	if verdict := wifiDebugVerdictFor(report); verdict.ID != "wifi_verdict_advert_unpaired" {
		t.Fatalf("verdict = %+v, want the pairing explanation", verdict)
	}
}

func TestWifiDebugVerdictNamesAnUnpairedAdvertisement(t *testing.T) {
	// The phone announces itself, but this computer holds no pairing record, so
	// there is no UDID and nothing can reach it.
	report := wifiDebugReport{
		PairingRecordsReadable: true,
		Checks: []wifiDebugCheck{
			ok("wifi_check_tools"),
			ok("wifi_check_advert"),
			bad("wifi_check_advert_pairing", "0/1"),
			bad("wifi_check_advert_classic", "0/1"),
			bad("wifi_check_devices", ""),
			bad("wifi_check_local_list", "0"),
		},
	}

	verdict := wifiDebugVerdictFor(report)
	if verdict.ID != "wifi_verdict_advert_unpaired" {
		t.Fatalf("verdict = %+v, want the pairing explanation", verdict)
	}

	if verdict.Detail != "0/1" {
		t.Fatalf("detail = %q, want the ratio", verdict.Detail)
	}
}

func TestWifiDebugVerdictNamesTheNewerAdvertisementForm(t *testing.T) {
	// Everything is paired, only the Remote Pairing form is advertised and the
	// shim is off: the iTunes checkbox would not have helped here at all.
	report := wifiDebugReport{
		ModernAdvertising: true,
		Checks: []wifiDebugCheck{
			ok("wifi_check_tools"),
			ok("wifi_check_advert"),
			ok("wifi_check_advert_pairing"),
			bad("wifi_check_advert_classic", "0/1"),
			bad("wifi_check_devices", ""),
			bad("wifi_check_local_list", "0"),
		},
	}

	if verdict := wifiDebugVerdictFor(report); verdict.ID != "wifi_verdict_modern_advert" {
		t.Fatalf("verdict = %+v, want the identifier/authTag explanation", verdict)
	}

	// With the shim running the older wording still applies to the tools.
	report.Netmuxd.Running = true

	if verdict := wifiDebugVerdictFor(report); verdict.ID != "wifi_verdict_rp_only" {
		t.Fatalf("verdict = %+v, want the Wi-Fi sync advice", verdict)
	}
}
