package cmd

import (
	"os"
	"path/filepath"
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
