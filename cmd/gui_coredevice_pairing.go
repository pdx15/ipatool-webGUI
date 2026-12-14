package cmd

import (
	"errors"
	"runtime"
	"strings"
	"time"
)

// An Apple TV on tvOS 26.4 and newer has no classic pairing left: the box in
// "Remote App and Devices" mode no longer answers idevicepair -w, which runs to
// the last step and dies there (ERROR: … unhandled error code -12). What it does
// answer is CoreDevice: while the pairing screen is open it advertises
// _remotepairing-manual-pairing._tcp, and the TXT record carries the identifier
// devicectl has to be given.
//
// The identifier is not the UDID. "devicectl manage pair --device <UDID>"
// answers "Paired with device" without asking for a PIN and leaves a record the
// box does not honour (state stays "unavailable"), which then makes the GUI
// claim the box is paired when nothing works. The identifier from the air is the
// only key that produces a real pairing.
const coreDevicePairableService = "_remotepairing-manual-pairing._tcp"

// coreDevicePairConfirmTimeout bounds the wait for the device list to agree that
// a pairing happened: devicectl refreshes its view a moment after "manage pair"
// returns.
const coreDevicePairConfirmTimeout = 8 * time.Second

var (
	// errCoreDevicePairingMode is returned when the box the user picked is not
	// advertising the pairing service, so there is no identifier to pair with.
	errCoreDevicePairingMode = errors.New("the set-top box is not in pairing mode")
	// errCoreDeviceNotPaired is returned when devicectl claimed success but the
	// device list still shows the box as unavailable.
	errCoreDeviceNotPaired = errors.New("coredevice did not pair the set-top box")
)

// pairableSetTopBox is one advertisement of the CoreDevice pairing service: what
// the box calls itself, what it is, and the identifier devicectl needs.
type pairableSetTopBox struct {
	Instance   string
	Identifier string
	Name       string
	Model      string
	AuthTag    string
	MinVersion string
	Host       string
	Port       string
}

// browsePairableSetTopBoxes looks for set-top boxes waiting for a CoreDevice
// pairing. The browser runs until it is stopped, so each command gets a short
// window: the advertisement repeats every second.
func browsePairableSetTopBoxes() []pairableSetTopBox {
	boxes := []pairableSetTopBox{}
	if runtime.GOOS != "darwin" {
		return boxes
	}

	tool := findMDNSBrowser()
	if tool == "" {
		return boxes
	}

	raw, _ := runInstallCommand(pairableBrowseWindow, tool, "-B", coreDevicePairableService, "local")

	instances := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		instance := parseServiceInstance(line, coreDevicePairableService)
		if instance == "" || seen[instance] {
			continue
		}
		seen[instance] = true
		instances = append(instances, instance)
	}

	// A household with a handful of televisions still answers fast; more than
	// that is a network loop, not a living room.
	if len(instances) > maxPairableBoxes {
		instances = instances[:maxPairableBoxes]
	}

	for _, instance := range instances {
		lookup, _ := runInstallCommand(pairableLookupWindow, tool, "-L", instance, coreDevicePairableService, "local")
		box := parsePairableLookup(instance, lookup)
		if box.Identifier == "" {
			continue
		}
		boxes = append(boxes, box)
	}

	return boxes
}

const (
	pairableBrowseWindow = 3 * time.Second
	pairableLookupWindow = 3 * time.Second
	maxPairableBoxes     = 4
)

// parseServiceInstance pulls the instance name out of a dns-sd browse line, e.g.
// "… Add 2 11 local. _remotepairing-manual-pairing._tcp. Гостиная".
func parseServiceInstance(line, service string) string {
	marker := service + "."

	idx := strings.LastIndex(strings.ToLower(line), strings.ToLower(marker))
	if idx < 0 {
		return ""
	}

	// The browse header names the service too; it never has "Add" in it.
	if !strings.Contains(strings.ToLower(line), "add ") {
		return ""
	}

	instance := strings.TrimSpace(line[idx+len(marker):])
	lower := strings.ToLower(instance)
	if instance == "" || strings.HasPrefix(lower, "instance") || lower == "local" || lower == "local." {
		return ""
	}

	return instance
}

// parsePairableLookup reads the TXT record of the pairing service. dns-sd prints
// it as "identifier=… authTag=… model=AppleTV18,1 name=Гостиная ver=26 minVer=17",
// and the name may contain spaces, so the display name comes from the instance
// and the rest is read key by key.
func parsePairableLookup(instance, output string) pairableSetTopBox {
	box := pairableSetTopBox{Instance: instance, Name: instance}

	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, "identifier=") {
			continue
		}

		for _, field := range strings.Fields(line) {
			key, value, found := strings.Cut(field, "=")
			if !found {
				continue
			}

			switch key {
			case "identifier":
				box.Identifier = strings.TrimSpace(value)
			case "model":
				box.Model = strings.TrimSpace(value)
			case "authTag":
				box.AuthTag = strings.TrimSpace(value)
			case "minVer":
				box.MinVersion = strings.TrimSpace(value)
			}
		}

		break
	}

	box.Host, box.Port = parseReachableAddress(output)

	return box
}

// looksLikeCoreDeviceIdentifier reports whether the string has the shape of the
// identifier CoreDevice hands out (a UUID), as opposed to a 40 hex character UDID
// or the classic "fff…" pairing handle.
func looksLikeCoreDeviceIdentifier(value string) bool {
	parts := strings.Split(strings.TrimSpace(value), "-")
	if len(parts) != 5 {
		return false
	}

	for i, want := range []int{8, 4, 4, 4, 12} {
		if len(parts[i]) != want {
			return false
		}
		for _, r := range parts[i] {
			isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
			if !isHex {
				return false
			}
		}
	}

	return true
}

// pairableCoreDeviceCards turns the boxes advertising the pairing service into
// cards, so a set-top box that CoreDevice has no working record for can be paired
// from the list. A box that is already paired with this Mac is left to the list:
// it would otherwise appear twice.
func pairableCoreDeviceCards(known []installDevice) []installDevice {
	cards := []installDevice{}

	for _, box := range browsePairableSetTopBoxes() {
		if pairedCoreDeviceMatches(known, box) {
			continue
		}

		cards = append(cards, pairableCard(box))
	}

	return cards
}

// pairableCard is the card for one advertising set-top box.
func pairableCard(box pairableSetTopBox) installDevice {
	return installDevice{
		// The card is keyed by the identifier: it is the only name the box
		// answers to before it is paired, and it is what the dialog sends back
		// to "devicectl manage pair".
		UDID: box.Identifier,
		Name: firstNonEmpty(box.Name, box.Instance),
		// The model stays a model: the title is what the card is, the suffix is
		// what the box calls itself, the same way a devicectl card reads.
		ModelName:       "Apple TV",
		ProductType:     box.Model,
		Platform:        "tvos",
		Network:         true,
		Paired:          false,
		CoreDevice:      true,
		CoreDeviceID:    box.Identifier,
		CoreDeviceState: coreDevicePairingState,
	}
}

// supersedeClassicSetTopBoxPhantoms drops the cards the advertisement replaces.
// The phantom an old classic pairing left behind names the same television from
// the other stack, and it is a dead end on tvOS 26.4+: two cards for one box, one
// of which cannot pair it, is exactly how the list looked before.
func supersedeClassicSetTopBoxPhantoms(devices, cards []installDevice) []installDevice {
	if len(cards) == 0 {
		return devices
	}

	candidates := []int{}

	for i, device := range devices {
		if !device.CoreDevice && classicSetTopBoxUDID(device.UDID) {
			candidates = append(candidates, i)
		}
	}

	if len(candidates) == 0 {
		return devices
	}

	dropped := map[int]bool{}

	for _, card := range cards {
		matched := -1

		for _, i := range candidates {
			if dropped[i] {
				continue
			}

			if card.Name != "" && strings.EqualFold(strings.TrimSpace(devices[i].Name), strings.TrimSpace(card.Name)) {
				matched = i

				break
			}
		}

		// A phantom has no name until the box describes itself, so a single
		// phantom next to a single advertisement is the same television.
		if matched < 0 && len(cards) == 1 {
			for _, i := range candidates {
				if !dropped[i] {
					matched = i

					break
				}
			}
		}

		if matched >= 0 {
			dropped[matched] = true
		}
	}

	if len(dropped) == 0 {
		return devices
	}

	kept := make([]installDevice, 0, len(devices))

	for i, device := range devices {
		if !dropped[i] {
			kept = append(kept, device)
		}
	}

	return kept
}

// coreDevicePairingState marks a card that exists because the box is waiting in
// front of CoreDevice, not because devicectl knows it.
const coreDevicePairingState = "pairing"

// pairedCoreDeviceMatches reports whether the list already holds a working
// record of this box. The identifier CoreDevice stores is not the one the box
// advertises, so the name is what the two views have in common.
func pairedCoreDeviceMatches(known []installDevice, box pairableSetTopBox) bool {
	for _, device := range known {
		if !device.CoreDevice || !device.Paired {
			continue
		}

		if strings.EqualFold(strings.TrimSpace(device.CoreDeviceID), box.Identifier) {
			return true
		}
		if box.Name != "" && strings.EqualFold(strings.TrimSpace(device.Name), strings.TrimSpace(box.Name)) {
			return true
		}
	}

	return false
}

// pairingTarget resolves the identifier devicectl has to be given. A value that
// already looks like an identifier is used as it is; a UDID (the list knows the
// box by that) is replaced by the identifier the box is advertising right now,
// and a box that is not advertising one cannot be paired at all.
func pairingTarget(udidOrIdentifier, deviceName string) (pairableSetTopBox, error) {
	if looksLikeCoreDeviceIdentifier(udidOrIdentifier) {
		return pairableSetTopBox{Identifier: udidOrIdentifier, Name: strings.TrimSpace(deviceName)}, nil
	}

	boxes := browsePairableSetTopBoxes()
	if len(boxes) == 0 {
		return pairableSetTopBox{}, errCoreDevicePairingMode
	}

	name := strings.TrimSpace(deviceName)
	for _, box := range boxes {
		if name != "" && strings.EqualFold(strings.TrimSpace(box.Name), name) {
			return box, nil
		}
	}

	// The name the list holds ("Apple TV") is not the name the box advertises
	// ("Гостиная"), so a single box waiting for a pairing is taken as the one
	// the user means.
	if len(boxes) == 1 {
		return boxes[0], nil
	}

	return pairableSetTopBox{}, errCoreDevicePairingMode
}

// shouldBrowsePairableSetTopBoxes keeps the browse off the hot path. A box
// devicectl lists already has a card, and that card is the one to click: the
// pairing dialog asks the air for the identifier when the button is pressed, so
// the list does not pay for the browse on every refresh - and the same box does
// not appear twice, once by UDID and once by identifier.
//
// What is left is the box devicectl has no record of at all: it is in the list
// only because an old classic pairing left a phantom behind, and on tvOS 26.4
// that route no longer completes. There the advertisement is the only way to
// offer the box.
func shouldBrowsePairableSetTopBoxes(devices []installDevice) bool {
	if runtime.GOOS != "darwin" {
		return false
	}

	for _, device := range devices {
		if device.CoreDevice && strings.EqualFold(strings.TrimSpace(device.Platform), "tvos") {
			return false
		}
	}

	for _, device := range devices {
		if !device.CoreDevice && classicSetTopBoxUDID(device.UDID) {
			return true
		}
	}

	return false
}

// confirmCoreDevicePairing waits for the device list to show the box as reachable.
// "manage pair" exits 0 even when all it did was confirm a leftover record, and
// that record keeps pairingState=paired while state stays "unavailable" - so the
// state, not the exit code, is what tells a real pairing from a false one.
func confirmCoreDevicePairing(identifier, deviceName string) error {
	deadline := time.Now().Add(coreDevicePairConfirmTimeout)

	for {
		devices, _ := fetchCoreDeviceDevices()

		for _, device := range devices {
			if !device.CoreDevice {
				continue
			}

			matchesIdentifier := identifier != "" && strings.EqualFold(device.CoreDeviceID, identifier)
			matchesName := deviceName != "" && strings.EqualFold(strings.TrimSpace(device.Name), strings.TrimSpace(deviceName))

			if !matchesIdentifier && !matchesName {
				continue
			}
			if device.Paired {
				return nil
			}
		}

		if time.Now().After(deadline) {
			return errCoreDeviceNotPaired
		}

		time.Sleep(500 * time.Millisecond)
	}
}
