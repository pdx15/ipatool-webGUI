package cmd

import "testing"

// A phone on a cable and in the same Wi-Fi used to be listed twice - once by the
// mux, once over the network - and the two cards looked like two phones.
func TestMergeInstallDevicesCollapsesTheSamePhone(t *testing.T) {
	devices := []installDevice{
		{UDID: "phone", Name: "iPhone (Yaroslav)", ModelName: "iPhone 7", Platform: "ios", Paired: true, BatteryPercent: 94, OnPower: true},
		{UDID: "phone", Name: "iPhone (Yaroslav)", ModelName: "iPhone 7", Platform: "ios", Network: true, Paired: true, BatteryPercent: 94},
	}

	merged := mergeInstallDevices(devices)

	if len(merged) != 1 {
		t.Fatalf("merged into %d entries, want 1", len(merged))
	}

	device := merged[0]
	if !device.USB || !device.Wireless {
		t.Fatalf("usb = %v, wireless = %v, want both", device.USB, device.Wireless)
	}

	if device.Network {
		t.Fatalf("the merged entry switched to the network transport")
	}

	if device.BatteryPercent != 94 || !device.OnPower || device.Name == "" {
		t.Fatalf("the merged entry lost its details: %+v", device)
	}
}

// A device that only answers over the network keeps a single wireless badge.
func TestMergeInstallDevicesKeepsANetworkOnlyDeviceWireless(t *testing.T) {
	merged := mergeInstallDevices([]installDevice{
		{UDID: "tv", Name: "Apple TV", Platform: "tvos", Network: true, Paired: true},
	})

	if len(merged) != 1 {
		t.Fatalf("merged into %d entries, want 1", len(merged))
	}

	if merged[0].USB || !merged[0].Wireless {
		t.Fatalf("usb = %v, wireless = %v, want wireless only", merged[0].USB, merged[0].Wireless)
	}

	if !merged[0].Network {
		t.Fatalf("the network transport was lost")
	}
}

// Two different phones must stay two cards.
func TestMergeInstallDevicesKeepsDifferentPhonesApart(t *testing.T) {
	merged := mergeInstallDevices([]installDevice{
		{UDID: "one", Name: "iPhone 7"},
		{UDID: "two", Name: "iPhone 12", Network: true},
	})

	if len(merged) != 2 {
		t.Fatalf("merged into %d entries, want 2", len(merged))
	}
}

// While an Apple TV sits in "Remote App and Devices" mode it advertises a
// MAC-style identifier that no install can use on tvOS 26.4+, and it does so even
// when CoreDevice has the box paired already. Offering that entry leads straight
// to "Pairing is not possible over this connection".
func TestDropClassicSetTopBoxPhantomsHidesTheDeadEnd(t *testing.T) {
	devices := []installDevice{
		{UDID: "fff64:c0:45:02:04:68fff", Network: true, Platform: "tvos", ModelName: "Apple TV"},
		{UDID: "00008150-001405441EF8401C", Network: true, Platform: "tvos", Name: "Гостиная", CoreDevice: true, Paired: true},
		{UDID: "00008132-001909802E99801C", Network: true, Platform: "ios", Paired: true},
	}

	kept := dropClassicSetTopBoxPhantoms(devices)

	if len(kept) != 2 {
		t.Fatalf("kept = %+v", kept)
	}

	for _, device := range kept {
		if classicSetTopBoxUDID(device.UDID) {
			t.Fatalf("the phantom survived: %+v", device)
		}
	}
}

// Without CoreDevice there is nothing better to offer, and on an older tvOS the
// classic pairing this identifier belongs to still works: keep it.
func TestDropClassicSetTopBoxPhantomsKeepsTheOnlyRoute(t *testing.T) {
	devices := []installDevice{
		{UDID: "fffc8:ab:cd:12:34:56fff", Network: true, Platform: "tvos", ModelName: "Apple TV"},
		{UDID: "00008132-001909802E99801C", Network: true, Platform: "ios", Paired: true},
	}

	kept := dropClassicSetTopBoxPhantoms(devices)

	if len(kept) != 2 {
		t.Fatalf("kept = %+v", kept)
	}
}

func TestClassicSetTopBoxUDIDRecognisesTheMacStyleIdentifier(t *testing.T) {
	if !classicSetTopBoxUDID("fff64:c0:45:02:04:68fff") || !classicSetTopBoxUDID("fffc8:ab:cd:12:34:56fff") {
		t.Fatal("a classic set-top box identifier was not recognised")
	}

	for _, udid := range []string{"00008150-001405441EF8401C", "00008132-001909802E99801C", "FA4C3415-44B4-46F1-A08F-A40D46F63BF0"} {
		if classicSetTopBoxUDID(udid) {
			t.Fatalf("%s was taken for a classic identifier", udid)
		}
	}
}
