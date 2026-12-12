package cmd

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"howett.net/plist"
)

// netmuxd finds a phone over the network by turning its advertisement into a
// UDID. It can only do that with a pairing record from this computer: the
// advertisement carries a MAC address and, on newer iOS, a host identifier plus
// authentication tags that are an HMAC over the pairing record's HostID. No
// record, no UDID, no device — which is why a phone that was never paired shows
// up in Bonjour and stays out of every list.
//
// The diagnostics read the same records to say which side is missing.
const (
	// pairingRecordsEnv points the lookup somewhere else, for tests.
	pairingRecordsEnv = "IPATOOL_LOCKDOWN_DIR"
	// systemConfigurationPlist is not a device record.
	systemConfigurationPlist = "SystemConfiguration.plist"
)

// pairingRecord is one phone this computer has paired with.
type pairingRecord struct {
	UDID string `plist:"UDID"`
	// HostID is the identity of this computer inside the record; the auth tags
	// in an advertisement are derived from it.
	HostID string `plist:"HostID"`
	// WiFiMAC is the network interface of the phone, when the record keeps it.
	WiFiMAC string `plist:"WiFiMACAddress"`
}

// pairingRecordsDirectory is where the OS keeps the pairing records. On Windows
// it follows ProgramData, exactly like Apple's service does.
func pairingRecordsDirectory() string {
	if dir := os.Getenv(pairingRecordsEnv); dir != "" {
		return dir
	}

	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("ProgramData")
		if base == "" {
			base = `C:\ProgramData`
		}

		return filepath.Join(base, "Apple", "Lockdown")
	case "darwin":
		return "/var/db/lockdown"
	default:
		return "/var/lib/lockdown"
	}
}

// pairingRecordsReadable says whether the directory could be read at all. On
// macOS it is root-only, and there the mux service is the only source, which
// covers the phones it already lists and nothing else — so a mismatch there is
// not proof that a phone is unpaired.
func pairingRecordsReadable() bool {
	_, err := os.ReadDir(pairingRecordsDirectory())

	return err == nil
}

// loadPairingRecords reads every record in the directory. An unreadable
// directory means "no records", not an error: the diagnostics only use this to
// explain a missing device.
func loadPairingRecords() []pairingRecord {
	entries, err := os.ReadDir(pairingRecordsDirectory())
	if err != nil {
		return nil
	}

	records := make([]pairingRecord, 0, len(entries))

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || name == systemConfigurationPlist || !strings.HasSuffix(name, ".plist") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(pairingRecordsDirectory(), name))
		if err != nil {
			continue
		}

		record := pairingRecord{}
		if _, err := plist.Unmarshal(data, &record); err != nil {
			continue
		}

		if record.UDID == "" {
			record.UDID = strings.TrimSuffix(name, ".plist")
		}

		if record.UDID == "" {
			continue
		}

		records = append(records, record)
	}

	return records
}

// matchPairingRecordByMAC finds the record of the phone that advertises itself
// under this MAC address.
func matchPairingRecordByMAC(records []pairingRecord, mac string) (pairingRecord, bool) {
	normalized := normalizeMAC(mac)
	if normalized == "" {
		return pairingRecord{}, false
	}

	for _, record := range records {
		if normalizeMAC(record.WiFiMAC) == normalized {
			return record, true
		}
	}

	return pairingRecord{}, false
}

// matchPairingRecordByTXT is the newer scheme: the phone publishes an identifier
// and authentication tags derived from the pairing record, so a computer can
// recognise its own phone without knowing its MAC.
func matchPairingRecordByTXT(records []pairingRecord, identifier []byte, authTags []string) (pairingRecord, bool) {
	if len(identifier) == 0 || len(authTags) == 0 {
		return pairingRecord{}, false
	}

	decoded := make([][]byte, 0, len(authTags))
	for _, tag := range authTags {
		if value, ok := decodeAuthTag(tag); ok {
			decoded = append(decoded, value)
		}
	}

	if len(decoded) == 0 {
		return pairingRecord{}, false
	}

	for _, record := range records {
		if record.HostID == "" {
			continue
		}

		expected := authTagFor(record.HostID, identifier)
		for _, tag := range decoded {
			if hmac.Equal(tag, expected) {
				return record, true
			}
		}
	}

	return pairingRecord{}, false
}

// decodeAuthTag turns the base64 text of an authTag TXT value into its bytes.
func decodeAuthTag(raw string) ([]byte, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}

	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil || len(decoded) != 8 {
		return nil, false
	}

	return decoded, true
}

// authTagFor derives what the phone publishes for this computer:
// HKDF-SHA512(HostID) → HMAC-SHA256(identifier)[0..8].
func authTagFor(hostID string, identifier []byte) []byte {
	return authTagFromKey(hkdfKey([]byte(hostID)), identifier)
}

// hkdfKey is HKDF-SHA512 with an empty salt and an empty info string, asked for
// 32 bytes: that is one HMAC block, so a single expand step is enough.
func hkdfKey(ikm []byte) []byte {
	salt := make([]byte, sha512.Size)

	extract := hmac.New(sha512.New, salt)
	extract.Write(ikm)
	pseudoRandomKey := extract.Sum(nil)

	expand := hmac.New(sha512.New, pseudoRandomKey)
	expand.Write([]byte{0x01})

	return expand.Sum(nil)[:32]
}

// authTagFromKey is the second half of the derivation.
func authTagFromKey(key, identifier []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(identifier)

	return mac.Sum(nil)[:8]
}

// advertisementMAC pulls the MAC address out of a service instance name. A
// classic advertisement is "<mac>@<ipv6>", a Remote Pairing one is
// "<mac>@<ipv6>-supportsRP-<n>"; both start the same way.
func advertisementMAC(instance string) string {
	mac, _, found := strings.Cut(instance, "@")
	if !found {
		return ""
	}

	return normalizeMAC(mac)
}

// normalizeMAC makes the many spellings of a MAC address comparable.
func normalizeMAC(mac string) string {
	var builder strings.Builder

	for _, char := range strings.ToLower(strings.TrimSpace(mac)) {
		if (char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') {
			builder.WriteRune(char)
		}
	}

	normalized := builder.String()
	if len(normalized) != 12 {
		return ""
	}

	return normalized
}

// parseAdvertisementTXT reads the identifier and auth tags out of the text that
// "dns-sd -L" printed for a service instance. They are shown as plain key=value
// pairs after the resolved address.
func parseAdvertisementTXT(lookupOutput string) (identifier []byte, authTags []string) {
	for _, line := range strings.Split(lookupOutput, "\n") {
		for _, field := range strings.Fields(line) {
			key, value, found := strings.Cut(field, "=")
			if !found {
				continue
			}

			switch {
			case key == "identifier":
				identifier = []byte(strings.TrimSpace(value))
			case key == "authTag" || strings.HasPrefix(key, "authTag#"):
				if value = strings.TrimSpace(value); value != "" {
					authTags = append(authTags, value)
				}
			}
		}
	}

	return identifier, authTags
}

// pairingRecordsFor collects what this computer knows about the phones it is
// talking to: the Lockdown directory (Windows and Linux) and the mux service,
// which is the only way to read them on macOS where the directory is protected.
func pairingRecordsFor(udids []string) []pairingRecord {
	records := loadPairingRecords()
	seen := make(map[string]bool, len(records))
	for _, record := range records {
		seen[record.UDID] = true
	}

	for _, udid := range udids {
		if udid == "" || seen[udid] {
			continue
		}

		record, ok := pairingRecordFromMux(udid)
		if !ok {
			continue
		}

		seen[udid] = true
		records = append(records, record)
	}

	return records
}

// pairingRecordFromMux asks the mux service for one phone's pairing record.
func pairingRecordFromMux(udid string) (pairingRecord, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	raw, err := usbmuxdPairRecord(ctx, udid)
	if err != nil {
		return pairingRecord{}, false
	}

	return pairingRecord{
		UDID:    udid,
		HostID:  plistText(raw["HostID"]),
		WiFiMAC: macFromRecord(raw["WiFiMACAddress"]),
	}, true
}

// macFromRecord reads the Wi-Fi MAC out of a pairing record, which keeps it
// either as text or as six raw bytes.
func macFromRecord(value any) string {
	if text, ok := value.(string); ok {
		return text
	}

	if data, ok := value.([]byte); ok && len(data) == 6 {
		return net.HardwareAddr(data).String()
	}

	return ""
}

// matchAdvertisements fills in the UDID of every advertisement this computer
// holds a pairing record for.
func matchAdvertisements(advertisements []wifiDebugAdvertisement, records []pairingRecord) []wifiDebugAdvertisement {
	matched := make([]wifiDebugAdvertisement, len(advertisements))
	copy(matched, advertisements)

	for i := range matched {
		if matched[i].UDID != "" {
			continue
		}

		record, ok := matchPairingRecordByMAC(records, advertisementMAC(matched[i].Instance))
		if !ok {
			continue
		}

		matched[i].UDID = record.UDID
	}

	return matched
}

// matchAdvertisementsByTXT tries the newer scheme on whatever is still unknown:
// the phone publishes an identifier and auth tags that only its own pairing
// record can reproduce. Each miss costs a dns-sd lookup, so this only runs for
// the advertisements that the MAC address did not settle.
func matchAdvertisementsByTXT(advertisements []wifiDebugAdvertisement, records []pairingRecord) []wifiDebugAdvertisement {
	if len(records) == 0 {
		return advertisements
	}

	matched := make([]wifiDebugAdvertisement, len(advertisements))
	copy(matched, advertisements)

	for i := range matched {
		if matched[i].UDID != "" {
			continue
		}

		lookup, ok := lookupAdvertisementTXT(matched[i].Instance)
		if !ok {
			continue
		}

		identifier, authTags := parseAdvertisementTXT(lookup)

		record, ok := matchPairingRecordByTXT(records, identifier, authTags)
		if !ok {
			continue
		}

		matched[i].UDID = record.UDID
	}

	return matched
}

// hasAdvertisementTXT reports whether the lookup printed identifier/authTag: the
// newer scheme, which no amount of ticking boxes in iTunes can satisfy.
func hasAdvertisementTXT(lookupOutput string) bool {
	identifier, authTags := parseAdvertisementTXT(lookupOutput)

	return len(identifier) > 0 && len(authTags) > 0
}

// lookupAdvertisementTXT reads one service instance over Bonjour: the answer
// carries the identifier and auth tags of the newer scheme.
func lookupAdvertisementTXT(instance string) (string, bool) {
	tool := findMDNSBrowser()
	if tool == "" || instance == "" {
		return "", false
	}

	out, _ := runInstallCommand(3*time.Second, tool, "-L", instance, "_apple-mobdev2._tcp", "local")
	if out = strings.TrimSpace(out); out == "" {
		return "", false
	}

	return out, true
}

// countReachableAdvertisements tells how many advertising phones netmuxd
// actually took into its list. Counting devices against advertisements would be
// wrong: an unrelated phone in the list would make a missing one look fine.
func countReachableAdvertisements(advertisements []wifiDebugAdvertisement, devices []string) int {
	known := make(map[string]bool, len(devices))
	for _, udid := range devices {
		known[udid] = true
	}

	reachable := 0

	for _, advertisement := range advertisements {
		if advertisement.UDID != "" && known[advertisement.UDID] {
			reachable++
		}
	}

	return reachable
}
