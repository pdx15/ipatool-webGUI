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
