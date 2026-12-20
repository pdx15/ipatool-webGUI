package cmd

import "testing"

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
