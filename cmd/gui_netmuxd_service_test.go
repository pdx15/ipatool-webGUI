package cmd

import (
	"encoding/xml"
	"strings"
	"testing"
)

// netmuxd opens a TCP listener only when --host is given, and macOS leaves the
// default empty, so without these arguments the daemon starts and exits.
func TestNetmuxdServiceArgsAlwaysGiveAHost(t *testing.T) {
	args := strings.Join(netmuxdServiceArgs(), " ")
	for _, want := range []string{
		netmuxdServiceBinary,
		"--host 127.0.0.1",
		"--upstream-usbmuxd /var/run/usbmuxd",
		"--disable-unix",
		"--disable-usb",
		"-p 27016",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("args %q do not contain %q", args, want)
		}
	}
}

// A LaunchDaemon with a broken plist silently does nothing, so the generated
// definition has to parse and carry the keys that make it start and stay up.
func TestNetmuxdServicePlistIsValidAndKeepsTheShimAlive(t *testing.T) {
	text := netmuxdServicePlist()

	var plist struct {
		XMLName xml.Name `xml:"plist"`
		Dict    struct {
			Keys   []string `xml:"key"`
			Values []string `xml:"string"`
			Trues  []string `xml:"true"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal([]byte(text), &plist); err != nil {
		t.Fatalf("plist is not valid XML: %v", err)
	}

	for _, want := range []string{
		"<string>" + netmuxdServiceLabel + "</string>",
		"<string>" + netmuxdServiceBinary + "</string>",
		"<string>" + netmuxdServiceLog + "</string>",
		"<string>--host</string>",
		"<string>127.0.0.1</string>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("plist does not contain %q:\n%s", want, text)
		}
	}

	for _, key := range []string{"RunAtLoad", "KeepAlive"} {
		if !strings.Contains(text, "<key>"+key+"</key>\n\t<true/>") {
			t.Fatalf("plist does not set %s to true:\n%s", key, text)
		}
	}
}

// & and < in a path must not break the plist.
func TestNetmuxdServicePlistEscapesPaths(t *testing.T) {
	if got := xmlEscape("/Library/A & B/<x>"); got != "/Library/A &amp; B/&lt;x&gt;" {
		t.Fatalf("xmlEscape = %q", got)
	}
}

// The install script runs as root from AppleScript, so every path has to survive
// spaces and quotes on the way in.
func TestNetmuxdServiceInstallScriptQuotesEveryPath(t *testing.T) {
	source := "/Users/me/Downloads/ipatool 2.8.1/tools/netmuxd"
	script := netmuxdServiceInstallScript(source)

	if !strings.HasPrefix(script, "set -e\n") {
		t.Fatalf("script does not stop on errors:\n%s", script)
	}

	for _, want := range []string{
		"'/Users/me/Downloads/ipatool 2.8.1/tools/netmuxd'",
		"'/Library/Application Support/ipatool-webGUI/netmuxd'",
		"'/Library/LaunchDaemons/com.ipatool.webgui.netmuxd.plist'",
		"launchctl bootout system/" + netmuxdServiceLabel,
		"launchctl bootstrap system '/Library/LaunchDaemons/com.ipatool.webgui.netmuxd.plist'",
		"chown root:wheel",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script does not contain %q:\n%s", want, script)
		}
	}

	// The plist is written with a quoted here-document, so its own $ and quotes
	// are never expanded by the shell.
	if !strings.Contains(script, "<<'IPATOOL_PLIST'") {
		t.Fatalf("plist here-document is not quoted:\n%s", script)
	}
	if !strings.Contains(script, netmuxdServicePlist()) {
		t.Fatal("install script does not embed the plist")
	}
}

// Turning the search off must leave nothing behind, otherwise the next start
// finds a stale plist and a binary it did not put there.
func TestNetmuxdServiceRemoveScriptCleansEverything(t *testing.T) {
	script := netmuxdServiceRemoveScript()

	for _, want := range []string{
		"launchctl bootout system/" + netmuxdServiceLabel,
		"rm -f '/Library/LaunchDaemons/com.ipatool.webgui.netmuxd.plist'",
		"rm -rf '/Library/Application Support/ipatool-webGUI'",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("remove script does not contain %q:\n%s", want, script)
		}
	}
}

// A single quote in a path would otherwise end the quoted string early.
func TestShellQuoteSurvivesApostrophes(t *testing.T) {
	if got, want := shellQuote("/Users/o'brien/netmuxd"), `'/Users/o'\''brien/netmuxd'`; got != want {
		t.Fatalf("shellQuote = %q, want %q", got, want)
	}
}

// The path goes into an AppleScript string literal, where \ and " need escaping.
func TestAppleScriptStringEscapesSpecialCharacters(t *testing.T) {
	if got, want := appleScriptString(`/tmp/a"b\c`), `"/tmp/a\"b\\c"`; got != want {
		t.Fatalf("appleScriptString = %q, want %q", got, want)
	}
}
