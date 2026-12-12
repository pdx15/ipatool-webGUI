package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// On macOS the shim cannot simply be started next to the GUI: netmuxd reads the
// pairing records to turn an advertisement into a UDID, and /var/db/lockdown is
// readable by root only. A daemon started by the window would therefore come up
// without a single phone to offer, which is exactly the state the shim exists to
// avoid.
//
// So the shim lives in a LaunchDaemon that is installed once, with the one
// administrator prompt the user agreed to, and then starts with the system:
// every window, every reboot, no further questions. The GUI only ever talks to
// 127.0.0.1:netmuxdPort, so nothing else depends on who owns the process.
const (
	netmuxdServiceLabel     = "com.ipatool.webgui.netmuxd"
	netmuxdServicePlistPath = "/Library/LaunchDaemons/" + netmuxdServiceLabel + ".plist"
	netmuxdServiceDir       = "/Library/Application Support/ipatool-webGUI"
	netmuxdServiceBinary    = netmuxdServiceDir + "/netmuxd"
	// netmuxdServiceLog is where the daemon writes: launchd needs an absolute
	// path it can open as root, and the window reads it back for diagnostics.
	netmuxdServiceLog  = "/Library/Logs/ipatool-webGUI/netmuxd.log"
	netmuxdDarwinStack = "/var/run/usbmuxd"
)

// netmuxdServiceArgs is the daemon's command line. --host is not optional here:
// netmuxd only opens a TCP listener when a host is given, and macOS defaults it
// to "none" (Windows defaults to 127.0.0.1), so without the flag the process
// starts, prints "Starting netmuxd" and exits with nothing to serve.
func netmuxdServiceArgs() []string {
	return []string{
		netmuxdServiceBinary,
		"--disable-usb",
		"--disable-unix",
		"--host", "127.0.0.1",
		"--upstream-usbmuxd", netmuxdDarwinStack,
		"-p", strconv.Itoa(netmuxdPort),
	}
}

// netmuxdServicePlist renders the LaunchDaemon definition. KeepAlive keeps the
// shim alive after a crash, RunAtLoad starts it with the system.
func netmuxdServicePlist() string {
	var args strings.Builder

	for _, arg := range netmuxdServiceArgs() {
		args.WriteString("\t\t<string>" + xmlEscape(arg) + "</string>\n")
	}

	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + netmuxdServiceLabel + `</string>
	<key>ProgramArguments</key>
	<array>
` + args.String() + `	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ProcessType</key>
	<string>Background</string>
	<key>StandardOutPath</key>
	<string>` + xmlEscape(netmuxdServiceLog) + `</string>
	<key>StandardErrorPath</key>
	<string>` + xmlEscape(netmuxdServiceLog) + `</string>
</dict>
</plist>
`
}

// xmlEscape keeps a path with & or < from breaking the plist.
func xmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

// shellQuote wraps a path for the sh script that runs as root.
func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// netmuxdServiceInstallScript copies the bundled daemon into place, writes the
// LaunchDaemon and (re)starts it. It is idempotent: pressing the button again
// repairs a half-installed service instead of failing.
func netmuxdServiceInstallScript(source string) string {
	return strings.Join([]string{
		"set -e",
		"mkdir -p " + shellQuote(netmuxdServiceDir) + " " + shellQuote(filepath.Dir(netmuxdServiceLog)),
		"cp " + shellQuote(source) + " " + shellQuote(netmuxdServiceBinary),
		"chmod 755 " + shellQuote(netmuxdServiceBinary),
		"chown root:wheel " + shellQuote(netmuxdServiceBinary),
		"cat > " + shellQuote(netmuxdServicePlistPath) + " <<'IPATOOL_PLIST'\n" + netmuxdServicePlist() + "IPATOOL_PLIST",
		"chmod 644 " + shellQuote(netmuxdServicePlistPath),
		"chown root:wheel " + shellQuote(netmuxdServicePlistPath),
		"launchctl bootout system/" + netmuxdServiceLabel + " >/dev/null 2>&1 || true",
		"launchctl enable system/" + netmuxdServiceLabel + " >/dev/null 2>&1 || true",
		"launchctl bootstrap system " + shellQuote(netmuxdServicePlistPath),
		"",
	}, "\n")
}

// netmuxdServiceRemoveScript undoes the installation completely, so "turn off"
// leaves no daemon, no binary and no plist behind.
func netmuxdServiceRemoveScript() string {
	return strings.Join([]string{
		"set -e",
		"launchctl bootout system/" + netmuxdServiceLabel + " >/dev/null 2>&1 || true",
		"rm -f " + shellQuote(netmuxdServicePlistPath),
		"rm -rf " + shellQuote(netmuxdServiceDir),
		"",
	}, "\n")
}

// netmuxdServiceInstalled reports whether the LaunchDaemon is in place. The
// directory is world-readable, so no privileges are needed to look.
func netmuxdServiceInstalled() bool {
	if runtime.GOOS != "darwin" {
		return false
	}

	if _, err := os.Stat(netmuxdServicePlistPath); err != nil {
		return false
	}

	return true
}

// runWithAdministratorPrivileges hands the script to osascript, which shows the
// system password dialog once. A dismissed dialog is not an error worth a stack
// trace: it means the user changed their mind.
func runWithAdministratorPrivileges(script string) error {
	file, err := os.CreateTemp("", "ipatool-netmuxd-*.sh")
	if err != nil {
		return err
	}

	path := file.Name()

	if _, err := file.WriteString(script); err != nil {
		_ = file.Close()
		_ = os.Remove(path)

		return err
	}

	if err := file.Close(); err != nil {
		_ = os.Remove(path)

		return err
	}

	defer os.Remove(path)

	osascript := "do shell script (\"sh \" & quoted form of " + appleScriptString(path) + ") with administrator privileges"

	output, err := exec.Command("osascript", "-e", osascript).CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}

		// -128 is "user cancelled" from the password dialog.
		if strings.Contains(message, "-128") || strings.Contains(strings.ToLower(message), "cancel") {
			return errNetmuxdServiceCancelled
		}

		return errors.New(message)
	}

	return nil
}

// errNetmuxdServiceCancelled says the password dialog was dismissed.
var errNetmuxdServiceCancelled = errors.New("установка отменена: нужен пароль администратора")

// appleScriptString renders a Go string as an AppleScript literal.
func appleScriptString(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}

// waitForNetmuxdPort waits until the daemon answers, so the caller can report a
// real result instead of "installed, probably running".
func waitForNetmuxdPort(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if netmuxdListening() {
			return true
		}

		time.Sleep(150 * time.Millisecond)
	}

	return netmuxdListening()
}

// installNetmuxdService installs and starts the daemon as root.
func installNetmuxdService(source string) error {
	if err := runWithAdministratorPrivileges(netmuxdServiceInstallScript(source)); err != nil {
		return err
	}

	if !waitForNetmuxdPort(10 * time.Second) {
		return fmt.Errorf("служба установлена, но порт %d не отвечает", netmuxdPort)
	}

	return nil
}

// removeNetmuxdService uninstalls the daemon.
func removeNetmuxdService() error {
	return runWithAdministratorPrivileges(netmuxdServiceRemoveScript())
}

// netmuxdServiceLogTail reads the daemon's own log, which is what the panel can
// show when the shim runs outside this process.
func netmuxdServiceLogTail(lines int) string {
	data, err := os.ReadFile(netmuxdServiceLog)
	if err != nil {
		return ""
	}

	return tailLines(string(data), lines)
}
