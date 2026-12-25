package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundledPathsAreAbsoluteForPkexec(t *testing.T) {
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalDir) })

	bundleDir := t.TempDir()
	rulesDir := filepath.Join(bundleDir, "tools", "udev")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toolPath := filepath.Join(bundleDir, "tools", "usbmuxd")
	if err := os.WriteFile(toolPath, []byte("test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, usbAccessRulesName), []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(bundleDir); err != nil {
		t.Fatal(err)
	}

	if got := findToolInAppBundle("usbmuxd"); !filepath.IsAbs(got) {
		t.Fatalf("bundled tool path = %q, want absolute path", got)
	}
	if got := bundledUsbRules(); !filepath.IsAbs(got) {
		t.Fatalf("bundled udev rules path = %q, want absolute path", got)
	}
}

func TestUSBAccessRulesInstalledSearchesStandardDirectories(t *testing.T) {
	for _, directoryName := range []string{"etc", "usr-lib", "lib"} {
		t.Run(directoryName, func(t *testing.T) {
			directory := filepath.Join(t.TempDir(), directoryName)
			if err := os.MkdirAll(directory, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, usbAccessRulesName), []byte(`SUBSYSTEM=="usb", ATTR{idVendor}=="05ac"`), 0o644); err != nil {
				t.Fatal(err)
			}

			if !usbAccessRulesInstalledIn([]string{directory}) {
				t.Fatalf("USB rule in %s was not detected", directory)
			}
		})
	}
}

func TestUSBAccessBundledRuleShadowingDetectionRequiresOurRuleAndDistroRule(t *testing.T) {
	root := t.TempDir()
	localDir := filepath.Join(root, "etc")
	distroDir := filepath.Join(root, "usr-lib")
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(distroDir, 0o755); err != nil {
		t.Fatal(err)
	}
	localRule := filepath.Join(localDir, usbAccessRulesName)
	distroRule := filepath.Join(distroDir, usbAccessRulesName)
	if err := os.WriteFile(localRule, []byte(`SYSTEMD_WANTS="`+usbAccessServiceName+`.service"`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(distroRule, []byte(`ATTR{idVendor}=="05ac"`), 0o644); err != nil {
		t.Fatal(err)
	}

	if !usbAccessBundledRuleShadowsSystemIn(localRule, []string{distroDir}) {
		t.Fatal("app rule was not detected as shadowing the distro rule")
	}
	if usbAccessBundledRuleShadowsSystemIn(localRule, []string{t.TempDir()}) {
		t.Fatal("app rule was reported as shadowing when no distro rule exists")
	}
}

func TestSystemdUnitInstalledSearchesConfiguredDirectories(t *testing.T) {
	directory := t.TempDir()
	unit := filepath.Join(directory, "usbmuxd.service")
	if err := os.WriteFile(unit, []byte("[Service]"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !systemdUnitInstalled("usbmuxd.service", []string{directory}) {
		t.Fatal("system usbmuxd unit was not detected")
	}
	if systemdUnitInstalled("usbmuxd.service", []string{t.TempDir()}) {
		t.Fatal("missing system usbmuxd unit was detected")
	}
}

func TestUSBAccessScriptUsesSystemUsbmuxdWithoutReplacingExistingRule(t *testing.T) {
	status := usbAccessStatus{
		Supported:                true,
		RulesInstalled:            true,
		SystemServiceAvailable:    true,
		BundledRuleShadowsSystem: true,
		Daemon:                   "/bundle/tools/usbmuxd",
	}

	scriptPath, err := usbAccessScript(status)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(scriptPath) })

	script, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(script)
	if !status.NeedsSetup() {
		t.Fatal("a conflicting bundled override was not included in the setup decision")
	}
	if !strings.Contains(content, "rm -f "+shellQuote(usbAccessRulesTarget())) {
		t.Fatalf("script does not remove the known app-managed override:\n%s", content)
	}
	if !strings.Contains(content, "systemctl start usbmuxd.service") {
		t.Fatalf("script does not start the distribution service:\n%s", content)
	}
	if strings.Contains(content, "install -D -m 0644") ||
		strings.Contains(content, usbAccessServiceName) || strings.Contains(content, usbAccessInstallDir) {
		t.Fatalf("script installs bundled rules or daemon despite the system service and existing rule:\n%s", content)
	}

	commands := strings.Join(usbAccessCommands(status), "\n")
	if !strings.Contains(commands, "sudo rm -f "+shellQuote(usbAccessRulesTarget())) ||
		strings.Contains(commands, usbAccessRulesSourceLabel()) || !strings.Contains(commands, "systemctl start usbmuxd.service") {
		t.Fatalf("command hint does not preserve the distro rule/use its daemon:\n%s", commands)
	}
}

func TestUSBAccessScriptUsesGenericRulesWithSystemService(t *testing.T) {
	status := usbAccessStatus{Supported: true, SystemServiceAvailable: true}
	scriptPath, err := usbAccessScript(status)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(scriptPath) })

	script, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(script)
	if !strings.Contains(content, "IPATOOL_UDEV_RULES") || !strings.Contains(content, `TAG+="uaccess"`) {
		t.Fatalf("script does not write the generic uaccess rule:\n%s", content)
	}
	if strings.Contains(content, "SYSTEMD_WANTS") || strings.Contains(content, usbAccessServiceName) {
		t.Fatalf("generic rule unexpectedly activates the bundled daemon:\n%s", content)
	}
}

func TestUsbmuxdServiceArgsStartInsteadOfExit(t *testing.T) {
	args := usbmuxdServiceArgs()
	foundForeground := false
	for _, arg := range args {
		if arg == "-f" {
			foundForeground = true
		}
		if arg == "-x" || arg == "-X" {
			t.Fatalf("service args contain exit-only flag %q: %v", arg, args)
		}
	}
	if !foundForeground {
		t.Fatalf("service args %v do not keep usbmuxd in the foreground", args)
	}
}
