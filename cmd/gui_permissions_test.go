package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// permissionTestTargets builds a throw-away tree: a tools folder, a work folder
// and a quarantine lookup that only ever flags the paths the test names.
func permissionTestTargets(t *testing.T, hostOS string, missing ...string) (permissionTargets, map[string]string) {
	t.Helper()

	root := t.TempDir()
	toolsDir := filepath.Join(root, "tools")
	workDir := filepath.Join(root, "app")

	for _, dir := range []string{toolsDir, workDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	// The Linux USB check probes the host, so it is replaced with a healthy
	// state: the report under test must not depend on the machine's usbmuxd.
	previousUSB := permissionUSBAccessState
	permissionUSBAccessState = func() usbAccessStatus {
		return usbAccessStatus{
			Supported:      true,
			ServiceRunning: true,
			RulesInstalled: true,
			Daemon:         filepath.Join(root, "tools", "usbmuxd"),
		}
	}
	t.Cleanup(func() { permissionUSBAccessState = previousUSB })

	targets := permissionTargets{HostOS: hostOS, WorkDir: workDir}
	paths := make(map[string]string, len(permissionToolNames))

	skip := make(map[string]bool, len(missing))
	for _, name := range missing {
		skip[name] = true
		targets.Missing = append(targets.Missing, name)
	}

	for _, name := range permissionToolNames {
		if skip[name] {
			continue
		}

		path := filepath.Join(toolsDir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}

		paths[name] = path
		targets.Tools = append(targets.Tools, path)
	}

	return targets, paths
}

func checkByID(report permissionReport, id string) (permissionCheck, bool) {
	for _, check := range report.Checks {
		if check.ID == id {
			return check, true
		}
	}

	return permissionCheck{}, false
}

// The artifact uploaded by CI arrives without the executable bit, and every tool
// call then fails with "permission denied" long after the window opened.
func TestPermissionChecksFlagToolsWithoutTheExecutableBit(t *testing.T) {
	targets, paths := permissionTestTargets(t, "linux")

	plain := paths["idevicepair"]
	if err := os.Chmod(plain, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	report := permissionReportFor(targets)

	if !report.NeedsFix || !report.CanFix {
		t.Fatalf("needsFix = %v, canFix = %v", report.NeedsFix, report.CanFix)
	}

	check, ok := checkByID(report, "perm_tools_exec")
	if !ok {
		t.Fatal("no perm_tools_exec check")
	}

	if check.OK || !check.Fixable {
		t.Fatalf("check = %+v", check)
	}

	if !strings.Contains(check.Detail, "idevicepair") || !strings.Contains(check.Detail, "0644") {
		t.Fatalf("detail does not name the file and its mode: %q", check.Detail)
	}

	if len(check.Paths) != 1 || check.Paths[0] != plain {
		t.Fatalf("paths = %v", check.Paths)
	}

	if len(report.Commands) == 0 || report.Commands[0] != "chmod +x tools/*" {
		t.Fatalf("commands = %v", report.Commands)
	}
}

func TestPermissionFixRestoresTheExecutableBit(t *testing.T) {
	targets, paths := permissionTestTargets(t, "linux")

	plain := paths["ideviceinstaller"]
	if err := os.Chmod(plain, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	report := applyPermissionFixes(targets)

	check, ok := checkByID(report, "perm_tools_exec")
	if !ok || !check.OK || !check.Fixed {
		t.Fatalf("check after fix = %+v (found %v)", check, ok)
	}

	if report.Fixed == 0 {
		t.Fatal("report does not count the repaired check")
	}

	fi, err := os.Stat(plain)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	if fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("mode is still %04o", fi.Mode().Perm())
	}
}

// Windows has no executable bit, so the check would only ever produce noise there.
func TestPermissionChecksSkipTheExecutableBitOnWindows(t *testing.T) {
	targets, paths := permissionTestTargets(t, "windows")

	if err := os.Chmod(paths["idevicepair"], 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	report := permissionReportFor(targets)

	if _, ok := checkByID(report, "perm_tools_exec"); ok {
		t.Fatal("the executable-bit check ran on Windows")
	}

	if report.NeedsFix {
		t.Fatalf("report still asks for a fix: %+v", report.Checks)
	}
}

func TestPermissionChecksReportMissingToolsWithoutAFix(t *testing.T) {
	targets, _ := permissionTestTargets(t, "linux", "netmuxd")

	report := permissionReportFor(targets)

	check, ok := checkByID(report, "perm_tools_present")
	if !ok || check.OK {
		t.Fatalf("check = %+v (found %v)", check, ok)
	}

	if check.Fixable {
		t.Fatal("a missing file cannot be repaired with chmod")
	}

	if check.Detail != "netmuxd" {
		t.Fatalf("detail = %q", check.Detail)
	}
}

func TestPermissionChecksReportAReadOnlyWorkFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file modes do not restrict writes for this user")
	}

	targets, _ := permissionTestTargets(t, "linux")

	if err := os.Chmod(targets.WorkDir, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	t.Cleanup(func() { _ = os.Chmod(targets.WorkDir, 0o755) })

	report := permissionReportFor(targets)

	check, ok := checkByID(report, "perm_workdir")
	if !ok || check.OK {
		t.Fatalf("check = %+v (found %v)", check, ok)
	}

	if !check.Fixable || check.Detail == "" {
		t.Fatalf("check = %+v", check)
	}

	if !strings.Contains(strings.Join(report.Commands, " "), "chmod u+w") {
		t.Fatalf("commands = %v", report.Commands)
	}

	report = applyPermissionFixes(targets)

	check, ok = checkByID(report, "perm_workdir")
	if !ok || !check.OK {
		t.Fatalf("check after fix = %+v (found %v), fixError = %q", check, ok, check.FixError)
	}
}

// The quarantine check has to stay quiet when xattr cannot answer: a permanent
// warning that cannot be verified is worse than no warning.
func TestPermissionQuarantineCheckStaysQuietWhenItCannotBeAnswered(t *testing.T) {
	targets, _ := permissionTestTargets(t, "darwin")

	previous := permissionQuarantine
	t.Cleanup(func() { permissionQuarantine = previous })
	permissionQuarantine = func(string) (bool, bool) { return false, false }

	report := permissionReportFor(targets)

	if _, ok := checkByID(report, "perm_quarantine"); ok {
		t.Fatal("the quarantine check reported without evidence")
	}
}

func TestPermissionQuarantineCheckNamesTheFlaggedPaths(t *testing.T) {
	targets, paths := permissionTestTargets(t, "darwin")

	previous := permissionQuarantine
	t.Cleanup(func() { permissionQuarantine = previous })
	permissionQuarantine = func(path string) (bool, bool) {
		return path == paths["idevice_id"], true
	}

	report := permissionReportFor(targets)

	check, ok := checkByID(report, "perm_quarantine")
	if !ok || check.OK {
		t.Fatalf("check = %+v (found %v)", check, ok)
	}

	if !check.Fixable {
		t.Fatal("the quarantine attribute is repairable")
	}

	if !strings.Contains(check.Detail, "idevice_id") {
		t.Fatalf("detail = %q", check.Detail)
	}

	if !strings.Contains(strings.Join(report.Commands, " "), "xattr -dr com.apple.quarantine") {
		t.Fatalf("commands = %v", report.Commands)
	}
}

func TestPermissionReportIsCleanForAHealthyTree(t *testing.T) {
	targets, _ := permissionTestTargets(t, "linux")

	previous := permissionQuarantine
	t.Cleanup(func() { permissionQuarantine = previous })
	permissionQuarantine = func(string) (bool, bool) { return false, true }

	report := permissionReportFor(targets)

	if report.NeedsFix || report.CanFix {
		t.Fatalf("report = %+v", report)
	}

	if len(report.Commands) != 0 {
		t.Fatalf("commands = %v", report.Commands)
	}

	for _, check := range report.Checks {
		if !check.OK {
			t.Fatalf("check %s is not ok: %+v", check.ID, check)
		}
	}
}

// A tool that cannot load its libraries produces the same "permission denied"
// confusion as a missing executable bit, only much later, in the middle of an
// install. The check has to name it up front.
func TestPermissionChecksReportToolsThatCannotLoadTheirLibraries(t *testing.T) {
	targets, paths := permissionTestTargets(t, "linux")

	broken := paths["ideviceinstaller"]
	script := "#!/bin/sh\necho \"$0: error while loading shared libraries: libimobiledevice-1.0.so.6: cannot open shared object file\" >&2\nexit 127\n"
	if err := os.WriteFile(broken, []byte(script), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}

	report := permissionReportFor(targets)

	check, ok := checkByID(report, "perm_tools_runtime")
	if !ok {
		t.Fatal("no perm_tools_runtime check")
	}

	if check.OK {
		t.Fatalf("check = %+v", check)
	}

	if !strings.Contains(check.Detail, "ideviceinstaller") || !strings.Contains(check.Detail, "shared librar") {
		t.Fatalf("detail does not name the tool and the reason: %q", check.Detail)
	}

	if check.Fixable {
		t.Fatal("a tool that cannot load its libraries is not repairable from the GUI")
	}
}

// A tool that simply rejects --help is healthy: only a loader error counts.
func TestPermissionChecksIgnoreToolsThatRejectHelp(t *testing.T) {
	targets, paths := permissionTestTargets(t, "linux")

	unhappy := paths["idevice_id"]
	if err := os.WriteFile(unhappy, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}

	report := permissionReportFor(targets)

	if check, ok := checkByID(report, "perm_tools_runtime"); ok && !check.OK {
		t.Fatalf("check = %+v", check)
	}
}

// The check is about the bundled Linux libraries, so it must not run elsewhere.
func TestPermissionRuntimeCheckIsLinuxOnly(t *testing.T) {
	targets, paths := permissionTestTargets(t, "darwin")

	if err := os.WriteFile(paths["ideviceinfo"], []byte("#!/bin/sh\necho 'error while loading shared libraries' >&2\nexit 127\n"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}

	report := permissionReportFor(targets)

	if _, ok := checkByID(report, "perm_tools_runtime"); ok {
		t.Fatal("the runtime check ran on macOS")
	}
}

// Without a mux service and without the udev rule the panel has to say so: the
// tools are there, but no cable-connected device can be seen.
func TestPermissionChecksReportMissingUSBAccess(t *testing.T) {
	targets, _ := permissionTestTargets(t, "linux")

	permissionUSBAccessState = func() usbAccessStatus {
		return usbAccessStatus{Supported: true, ServiceRunning: false, RulesInstalled: false}
	}

	report := permissionReportFor(targets)

	check, ok := checkByID(report, "perm_usb_access")
	if !ok {
		t.Fatal("no perm_usb_access check")
	}

	if check.OK {
		t.Fatalf("check = %+v", check)
	}

	if !check.Fixable {
		t.Fatal("the USB access check has to offer the button")
	}

	if check.Detail == "" || !strings.Contains(check.Detail, "usbmuxd") {
		t.Fatalf("detail does not say what is missing: %q", check.Detail)
	}

	commands := strings.Join(report.Commands, " ")
	if !strings.Contains(commands, "udevadm") {
		t.Fatalf("commands = %v", report.Commands)
	}
}
