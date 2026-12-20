package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNetmuxdLinuxShimUsesLocalMuxAndTCPListener(t *testing.T) {
	args := netmuxdShimArgs("linux")
	foundDisableUnix := false
	foundHost := false
	foundLocalUpstream := false
	for i, arg := range args {
		if arg == "--disable-unix" {
			foundDisableUnix = true
		}
		if arg == "--upstream-usbmuxd" && i+1 < len(args) && args[i+1] == usbMuxSocketPath {
			foundLocalUpstream = true
		}
		if arg == "--host" && i+1 < len(args) && args[i+1] == "127.0.0.1" {
			foundHost = true
		}
	}
	if !foundDisableUnix {
		t.Fatalf("Linux netmuxd args %v must disable the privileged Unix socket", args)
	}
	if !foundHost {
		t.Fatalf("Linux netmuxd args %v must bind the TCP shim on 127.0.0.1", args)
	}
	if !foundLocalUpstream {
		t.Fatalf("Linux netmuxd args %v must forward to the local USBMUXD socket", args)
	}

	darwinArgs := netmuxdShimArgs("darwin")
	for _, arg := range darwinArgs {
		if arg == "--disable-unix" {
			t.Fatalf("macOS service has its own Unix socket configuration: %v", darwinArgs)
		}
	}
}

func TestFindNetmuxdToolHonoursTheEnvOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	dir := t.TempDir()
	tool := writeFakeTool(t, dir, "netmuxd", "exec sleep 60\n")
	t.Setenv("IPATOOL_NETMUXD", tool)

	if found := findNetmuxdTool(); found != tool {
		t.Fatalf("found %q, want %q", found, tool)
	}

	t.Setenv("IPATOOL_NETMUXD", filepath.Join(dir, "missing"))
	if found := findNetmuxdTool(); found == filepath.Join(dir, "missing") {
		t.Fatalf("a missing override must not be used")
	}
}

func TestToolEnvIsEmptyWithoutTheShim(t *testing.T) {
	// Nothing listens on the shim port in a clean test run.
	if netmuxdListening() {
		t.Skip("something is already listening on the netmuxd port")
	}

	if env := toolEnv(); len(env) != 0 {
		t.Fatalf("toolEnv = %v, want nothing while the shim is down", env)
	}

	status := netmuxdStatusNow()
	if status.Running {
		t.Fatalf("status reports a running shim: %+v", status)
	}

	if status.Port != netmuxdPort {
		t.Fatalf("port = %d, want %d", status.Port, netmuxdPort)
	}
}

func TestNetmuxdStartFailsWhenTheBinaryNeverListens(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}

	if netmuxdListening() {
		t.Skip("something is already listening on the netmuxd port")
	}

	dir := t.TempDir()
	t.Setenv("IPATOOL_NETMUXD", writeFakeTool(t, dir, "netmuxd", "echo 'Starting netmuxd'\nexec sleep 60\n"))
	t.Cleanup(func() { _ = stopNetmuxd() })

	status := startNetmuxd()

	if status.Running {
		t.Fatalf("a fake daemon cannot listen: %+v", status)
	}

	if status.Error == "" {
		t.Fatalf("the failure was not explained: %+v", status)
	}

	if !strings.Contains(status.Log, "Starting netmuxd") {
		t.Fatalf("the log was not captured: %q", status.Log)
	}
}

func TestNetmuxdStartWithoutTheBinary(t *testing.T) {
	if netmuxdListening() {
		t.Skip("something is already listening on the netmuxd port")
	}

	// No override, no bundle, no PATH entry: the status says why.
	t.Setenv("IPATOOL_NETMUXD", "")
	original := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	t.Cleanup(func() { t.Setenv("PATH", original) })

	status := startNetmuxd()
	if status.Available {
		t.Skip("netmuxd is installed in this environment")
	}

	if status.Error == "" || status.Running {
		t.Fatalf("status = %+v, want an explained failure", status)
	}
}

func TestNetmuxdHandlersRefuseOtherMethods(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"start": handleAPINetmuxdStart,
		"stop":  handleAPINetmuxdStop,
	} {
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodGet, "/api/install/netmuxd/"+name, nil))

		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: status = %d, want 405", name, recorder.Code)
		}
	}
}

func TestStopNetmuxdReportsAnOutsideDaemon(t *testing.T) {
	if netmuxdListening() {
		t.Skip("something is already listening on the netmuxd port")
	}

	status := stopNetmuxd()
	if status.Running {
		t.Fatalf("status = %+v, want nothing running", status)
	}

	time.Sleep(10 * time.Millisecond)
}

func TestNetmuxdDevicesReadsTheAddedLines(t *testing.T) {
	log := strings.Join([]string{
		"Starting netmuxd",
		"Listening on 127.0.0.1:27016",
		"Adding network device dd43b08ea89151cff5d652803aefec0bf8402084",
		"Adding network device 00008120-00010DEA0ED8C01E",
		"Adding network device dd43b08ea89151cff5d652803aefec0bf8402084",
		"Removing network device 00008120-00010DEA0ED8C01E",
		"",
	}, "\n")

	got := netmuxdDevices(log)
	want := []string{"dd43b08ea89151cff5d652803aefec0bf8402084", "00008120-00010DEA0ED8C01E"}

	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("devices = %v, want %v", got, want)
	}

	if devices := netmuxdDevices(""); len(devices) != 0 {
		t.Fatalf("devices = %v, want nothing from an empty log", devices)
	}
}
