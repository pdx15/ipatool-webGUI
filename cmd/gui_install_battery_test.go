package cmd

import (
	"runtime"
	"testing"
)

func TestParseBatteryInfo(t *testing.T) {
	cases := []struct {
		name    string
		info    map[string]string
		percent int
		onPower bool
	}{
		{
			name:    "on a charger",
			info:    map[string]string{"BatteryCurrentCapacity": "82", "ExternalConnected": "true"},
			percent: 82,
			onPower: true,
		},
		{
			// A full phone stops charging but stays connected to the cable.
			name:    "full and plugged in",
			info:    map[string]string{"BatteryCurrentCapacity": "100", "BatteryIsCharging": "false", "ExternalConnected": "true"},
			percent: 100,
			onPower: true,
		},
		{
			name:    "charging is enough to call it power",
			info:    map[string]string{"BatteryCurrentCapacity": "50", "BatteryIsCharging": "true"},
			percent: 50,
			onPower: true,
		},
		{
			name:    "on battery",
			info:    map[string]string{"BatteryCurrentCapacity": "19", "BatteryIsCharging": "false", "ExternalConnected": "false"},
			percent: 19,
		},
		{
			name:    "unknown charge is not zero percent",
			info:    map[string]string{"BatteryCurrentCapacity": "full"},
			onPower: false,
		},
		{
			name: "nonsense values are ignored",
			info: map[string]string{"BatteryCurrentCapacity": "140", "ExternalConnected": "maybe"},
		},
		{
			name: "silent device",
			info: map[string]string{},
		},
	}

	for _, test := range cases {
		percent, onPower := parseBatteryInfo(test.info)
		if percent != test.percent || onPower != test.onPower {
			t.Fatalf("%s: parseBatteryInfo = (%d, %v), want (%d, %v)", test.name, percent, onPower, test.percent, test.onPower)
		}
	}
}

func TestApplyBatteryInfoKeepsSilentDevicesEmpty(t *testing.T) {
	device := installDevice{UDID: "00008110-001A2C3E0E91802E"}

	applyBatteryInfo(&device, nil)
	applyBatteryInfo(&device, map[string]string{"DeviceName": "iPhone"})

	if device.BatteryPercent != 0 || device.OnPower {
		t.Fatalf("device = %+v, want no battery data", device)
	}
}

// TestNetworkDeviceBatteryComesFromThePhone checks the whole path: the battery
// domain is asked over the network transport and ends up on the device, which is
// what lets the card explain a phone that keeps dropping off Wi-Fi.
func TestNetworkDeviceBatteryComesFromThePhone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are POSIX shell scripts")
	}

	dir := t.TempDir()
	listTool := writeFakeTool(t, dir, "idevice_id", `
case "$*" in
  *--help*) echo "  -n, --network   list UDIDs of all devices available via network"; exit 0 ;;
esac
echo "00008110-001A2C3E0E91802E"
echo "00008030-000A1B2C3D4E5F60"
`)
	infoTool := writeFakeTool(t, dir, "ideviceinfo", `
udid=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-u" ]; then udid="$arg"; fi
  prev="$arg"
done

case "$*" in
  *com.apple.mobile.battery*)
    case "$udid" in
      00008110*) printf 'BatteryCurrentCapacity: 12\nBatteryIsCharging: false\nExternalConnected: false\n' ;;
      *) printf 'BatteryCurrentCapacity: 100\nBatteryIsCharging: false\nExternalConnected: true\n' ;;
    esac
    exit 0
    ;;
esac

printf 'DeviceName: Phone\nProductType: iPhone12,1\nProductName: iPhone 11\nProductVersion: 18.1\n'
`)
	pairTool := writeFakeTool(t, dir, "idevicepair", `
case "$*" in
  *--help*) echo "  -n, --network   connect to network device"; exit 0 ;;
esac
echo "SUCCESS: Validated pairing"
`)

	t.Setenv("IPATOOL_IDEVICE_ID", listTool)
	t.Setenv("IPATOOL_IDEVICEDEVICEINFO", infoTool)
	t.Setenv("IPATOOL_IDEVICEPAIR", pairTool)

	devices, _ := detectNetworkDevices(findDeviceListTool(), findDeviceInfoTool(), findPairTool())
	if len(devices) != 2 {
		t.Fatalf("devices = %+v, want two", devices)
	}

	low := devices[0]
	if low.BatteryPercent != 12 || low.OnPower {
		t.Fatalf("low battery device = %+v, want 12 %% on battery", low)
	}

	full := devices[1]
	if full.BatteryPercent != 100 || !full.OnPower {
		t.Fatalf("charged device = %+v, want 100 %% on a charger", full)
	}
}
