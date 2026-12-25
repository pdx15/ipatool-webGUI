package cmd

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// USB access on Linux
//
// Two things have to be true before any of the bundled tools can see a cable-
// connected iPhone on Linux:
//
//	1. a mux service is listening (usbmuxd, or the netmuxd shim), and
//	2. the desktop user is allowed to open the device, which udev grants through
//	   a rule with TAG+="uaccess" (or the classic plugdev group).
//
// A distribution that ships usbmuxd usually ships both the service and that
// rule with it, but a minimal install, a container or a distribution without the
// package may have neither. The interface reports the state, reuses
// distribution-provided rules and services when present, and offers one button
// to install only the missing fallback pieces with the user's consent. The step
// that writes under /etc needs administrator rights.

const (
	// usbAccessRulesDir is where locally installed rules are written.
	usbAccessRulesDir = "/etc/udev/rules.d"
	// usbAccessRulesName is the file the usbmuxd package uses, so an existing
	// installation is recognised and never duplicated.
	usbAccessRulesName = "39-usbmuxd.rules"
	// usbMuxSocketPath is the socket libimobiledevice talks to by default.
	usbMuxSocketPath = "/var/run/usbmuxd"
	// usbMuxTCPAddress is the same service over TCP, which every usbmuxd build
	// also exposes and which netmuxd uses as its upstream.
	usbMuxTCPAddress = "127.0.0.1:27015"
	// usbAccessServiceName is the unit installed for the bundled daemon.
	usbAccessServiceName = "ipatool-webgui-usbmuxd"
	// usbAccessInstallDir is where the bundled daemon is copied to, so the unit
	// keeps working when the archive is moved.
	usbAccessInstallDir = "/usr/local/lib/ipatool-webgui"
)

// Udev and systemd search these directories for package-managed rules and units.
// In particular, Fedora and other usr-merged distributions install packages
// under /usr/lib rather than /etc.
var (
	usbAccessRuleDirs = []string{
		usbAccessRulesDir,
		"/usr/lib/udev/rules.d",
		"/lib/udev/rules.d",
	}
	usbMuxdSystemdUnitDirs = []string{
		"/etc/systemd/system",
		"/run/systemd/system",
		"/usr/local/lib/systemd/system",
		"/usr/lib/systemd/system",
		"/lib/systemd/system",
	}
)

// usbAccessFallbackRules is written when the bundle does not carry the udev file
// of the usbmuxd package. It covers the Apple USB product IDs libimobiledevice
// knows about and gives the logged-in session access to them without root.
const usbAccessFallbackRules = `# Apple iOS/iPadOS/tvOS devices on USB.
# Installed by ipatool webGUI so the desktop session can use them without root.
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="12a0", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="12a1", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="12a3", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="12a8", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="12aa", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="12ab", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="1340", TAG+="uaccess"
SUBSYSTEM=="usb", ATTR{idVendor}=="05ac", ATTR{idProduct}=="1341", TAG+="uaccess"
`

// usbAccessStatus is what the permission panel shows for Linux.
type usbAccessStatus struct {
	// Supported says the platform needs this setup at all.
	Supported bool `json:"supported"`
	// ServiceRunning means a mux service answers on the socket or the TCP port.
	ServiceRunning bool `json:"serviceRunning"`
	// RulesInstalled means a udev rule for Apple devices is present.
	RulesInstalled bool `json:"rulesInstalled"`
	// SystemServiceAvailable means the distribution provides usbmuxd.service.
	// It is internal state; the UI only needs the resulting commands/status.
	SystemServiceAvailable bool `json:"-"`
	// BundledRuleShadowsSystem means an old app-installed rule in /etc overrides
	// the matching package-managed rule and should be removed during setup.
	BundledRuleShadowsSystem bool `json:"-"`
	// Daemon is the path of the mux daemon the button would start.
	Daemon string `json:"daemon,omitempty"`
	// Rules is the udev file that is installed or would be installed.
	Rules string `json:"rules,omitempty"`
	// Commands repeats what the button runs, for a terminal user.
	Commands []string `json:"commands,omitempty"`
	// Error carries the failure of the last attempt.
	Error string `json:"error,omitempty"`
}

// NeedsSetup reports whether anything has to be installed.
func (s usbAccessStatus) NeedsSetup() bool {
	return s.Supported && (!s.ServiceRunning || !s.RulesInstalled || s.BundledRuleShadowsSystem)
}

// usbAccessStatusNow inspects the host without changing anything.
func usbAccessStatusNow() usbAccessStatus {
	status := usbAccessStatus{Supported: runtime.GOOS == "linux"}
	if !status.Supported {
		return status
	}

	status.ServiceRunning = usbmuxServiceReachable()
	status.RulesInstalled = usbAccessRulesInstalled()
	status.SystemServiceAvailable = systemdUnitInstalled("usbmuxd.service", usbMuxdSystemdUnitDirs)
	if status.SystemServiceAvailable {
		status.BundledRuleShadowsSystem = usbAccessBundledRuleShadowsSystem()
	}
	if !status.SystemServiceAvailable {
		status.Daemon = findUsbmuxdTool()
	}
	status.Rules = usbAccessRulesTarget()
	status.Commands = usbAccessCommands(status)

	return status
}

// usbAccessRulesTarget is the file the udev rule ends up in.
func usbAccessRulesTarget() string {
	return filepath.Join(usbAccessRulesDir, usbAccessRulesName)
}

// usbAccessRulesInstalled reports whether any usbmuxd rule is already in place.
// Udev reads both administrator overrides and distribution-provided rules; the
// name is not fixed across distributions, so inspect every standard directory.
func usbAccessRulesInstalled() bool {
	return usbAccessRulesInstalledIn(usbAccessRuleDirs)
}

func usbAccessRulesInstalledIn(directories []string) bool {
	for _, directory := range directories {
		if _, err := os.Stat(filepath.Join(directory, usbAccessRulesName)); err == nil {
			return true
		}

		entries, err := os.ReadDir(directory)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".rules") {
				continue
			}

			data, readErr := os.ReadFile(filepath.Join(directory, entry.Name()))
			if readErr != nil {
				continue
			}

			if strings.Contains(string(data), `05ac`) {
				return true
			}
		}
	}

	return false
}

func systemdUnitInstalled(unit string, directories []string) bool {
	for _, directory := range directories {
		info, err := os.Stat(filepath.Join(directory, unit))
		if err == nil && !info.IsDir() {
			return true
		}
	}

	return false
}

func usbAccessBundledRuleShadowsSystem() bool {
	return usbAccessBundledRuleShadowsSystemIn(usbAccessRulesTarget(), []string{
		"/usr/lib/udev/rules.d",
		"/lib/udev/rules.d",
	})
}

// Only clean up an /etc override when it carries our private unit name and a
// same-named Apple rule is present in a package-managed directory.
func usbAccessBundledRuleShadowsSystemIn(localRule string, distroRuleDirs []string) bool {
	localData, err := os.ReadFile(localRule)
	if err != nil || !strings.Contains(string(localData), usbAccessServiceName+".service") {
		return false
	}

	for _, directory := range distroRuleDirs {
		data, err := os.ReadFile(filepath.Join(directory, usbAccessRulesName))
		if err == nil && strings.Contains(string(data), `05ac`) {
			return true
		}
	}

	return false
}

// usbmuxServiceReachable asks the mux service to answer, which is the only
// signal that means "the tools can talk to it".
func usbmuxServiceReachable() bool {
	if conn, err := net.DialTimeout("unix", usbMuxSocketPath, 400*time.Millisecond); err == nil {
		_ = conn.Close()

		return true
	}

	conn, err := net.DialTimeout("tcp", usbMuxTCPAddress, 400*time.Millisecond)
	if err != nil {
		return false
	}

	_ = conn.Close()

	return true
}

// findUsbmuxdTool prefers the daemon shipped in tools/ and falls back to the one
// the distribution installed, so the button works in both layouts.
func findUsbmuxdTool() string {
	if path := findToolInAppBundle("usbmuxd"); path != "" {
		return path
	}

	if path, err := exec.LookPath("usbmuxd"); err == nil && path != "" {
		return path
	}

	return ""
}

// bundledUsbRules returns the udev file shipped next to the tools, when present.
func bundledUsbRules() string {
	// The archive keeps the file in tools/udev/, which is where the usbmuxd
	// sources put it; the plain tools/ path is checked as well so a hand-made
	// bundle works too.
	relatives := []string{
		filepath.Join("tools", "udev", usbAccessRulesName),
		filepath.Join("tools", usbAccessRulesName),
	}

	var candidates []string
	candidates = append(candidates, relatives...)

	if exe, err := os.Executable(); err == nil && exe != "" {
		for _, relative := range relatives {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), relative))
		}
	}

	for _, path := range candidates {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			// pkexec does not preserve the GUI's working directory. The privileged
			// installer must receive an absolute path to the bundled udev file.
			if absolutePath, absErr := filepath.Abs(path); absErr == nil {
				return absolutePath
			}

			return path
		}
	}

	return ""
}

// usbAccessCommands lists the shell equivalent of the button.
func usbAccessCommands(status usbAccessStatus) []string {
	commands := make([]string, 0, 3)
	if status.BundledRuleShadowsSystem {
		commands = append(commands, fmt.Sprintf("sudo rm -f %s", shellQuote(usbAccessRulesTarget())))
	} else if !status.RulesInstalled {
		if status.SystemServiceAvailable {
			commands = append(commands, usbAccessFallbackRulesCommand())
		} else {
			commands = append(commands, fmt.Sprintf(
				"sudo install -D -m 0644 %s %s",
				usbAccessRulesSourceLabel(), usbAccessRulesTarget(),
			))
		}
	}
	commands = append(commands, "sudo udevadm control --reload-rules && sudo udevadm trigger")

	if status.SystemServiceAvailable {
		commands = append(commands, "sudo systemctl start usbmuxd.service")
	} else if status.Daemon != "" {
		commands = append(commands, fmt.Sprintf("sudo %s -f", status.Daemon))
	} else {
		commands = append(commands, "sudo systemctl enable --now usbmuxd")
	}

	return commands
}

func usbAccessFallbackRulesCommand() string {
	return fmt.Sprintf(
		"sudo tee %s >/dev/null <<'IPATOOL_UDEV_RULES'\n%s\nIPATOOL_UDEV_RULES",
		shellQuote(usbAccessRulesTarget()),
		strings.TrimSpace(usbAccessFallbackRules),
	)
}

// usbAccessRulesSourceLabel names the rules file for the command hint.
func usbAccessRulesSourceLabel() string {
	if path := bundledUsbRules(); path != "" {
		return path
	}

	return "tools/" + usbAccessRulesName
}

// installUSBAccess installs the udev rule and starts a mux service. It needs the
// administrator password, so it goes through pkexec; the request itself keeps
// running until the helper is done, and the status is re-read afterwards.
func installUSBAccess() (usbAccessStatus, error) {
	status := usbAccessStatusNow()
	if !status.Supported {
		return status, errors.New("USB access setup is only needed on Linux")
	}

	script, err := usbAccessScript(status)
	if err != nil {
		status.Error = err.Error()

		return status, err
	}

	defer func() { _ = os.Remove(script) }()

	output, err := runPrivilegedScript(script)
	after := usbAccessStatusNow()

	if err != nil {
		message := strings.TrimSpace(output)
		if message == "" {
			message = err.Error()
		}

		after.Error = message

		return after, fmt.Errorf("%s", message)
	}

	if after.NeedsSetup() {
		after.Error = strings.TrimSpace(output)

		return after, errors.New("the setup ran, but the mux service still does not answer")
	}

	return after, nil
}

// usbAccessScript writes the helper that the administrator box runs. Keeping it
// in a file instead of a command line avoids quoting problems in pkexec.
func usbAccessScript(status usbAccessStatus) (string, error) {
	var builder strings.Builder

	builder.WriteString("#!/bin/sh\nset -u\n")

	if status.BundledRuleShadowsSystem {
		fmt.Fprintf(&builder, "rm -f %s\n", shellQuote(usbAccessRulesTarget()))
	} else if !status.RulesInstalled {
		if status.SystemServiceAvailable {
			// Do not install the bundled rule: it activates the bundled unit. A
			// system usbmuxd service needs only the generic uaccess permissions.
			fmt.Fprintf(
				&builder,
				"cat > %s <<'IPATOOL_UDEV_RULES'\n%s\nIPATOOL_UDEV_RULES\n",
				shellQuote(usbAccessRulesTarget()),
				strings.TrimSpace(usbAccessFallbackRules),
			)
		} else if rules := bundledUsbRules(); rules != "" {
			fmt.Fprintf(&builder, "install -D -m 0644 %s %s\n", shellQuote(rules), shellQuote(usbAccessRulesTarget()))
		} else {
			fallback, err := writeTemporaryFile("ipatool-usb-rules-*.rules", usbAccessFallbackRules)
			if err != nil {
				return "", err
			}

			fmt.Fprintf(&builder, "install -D -m 0644 %s %s\n", shellQuote(fallback), shellQuote(usbAccessRulesTarget()))
		}
	}

	builder.WriteString("udevadm control --reload-rules || true\n")
	builder.WriteString("udevadm trigger || true\n")

	if status.SystemServiceAvailable {
		if !status.ServiceRunning {
			builder.WriteString("systemctl start usbmuxd.service\n")
		}
	} else if status.Daemon != "" && !status.ServiceRunning {
		fmt.Fprintf(&builder, "install -D -m 0755 %s %s/usbmuxd\n", shellQuote(status.Daemon), usbAccessInstallDir)

		// The bundled daemon links against the libraries that travel next to it,
		// so they are copied as well; without them the unit would fail to start
		// on a distribution that has none of the packages installed.
		libraryDir := filepath.Join(filepath.Dir(status.Daemon), "lib")
		if fi, err := os.Stat(libraryDir); err == nil && fi.IsDir() {
			fmt.Fprintf(&builder, "cp -a %s %s/lib\n", shellQuote(libraryDir), usbAccessInstallDir)
		}

		if hasSystemd() {
			fmt.Fprintf(&builder, "cat > /etc/systemd/system/%s.service <<'UNIT'\n", usbAccessServiceName)
			builder.WriteString("[Unit]\nDescription=usbmuxd for ipatool webGUI\nAfter=network.target\n\n[Service]\n")
			fmt.Fprintf(&builder, "ExecStart=%s/usbmuxd %s\nRestart=on-failure\n\n[Install]\nWantedBy=multi-user.target\n", usbAccessInstallDir, strings.Join(usbmuxdServiceArgs(), " "))
			builder.WriteString("UNIT\n")
			builder.WriteString("systemctl daemon-reload\n")
			fmt.Fprintf(&builder, "systemctl enable --now %s.service\n", usbAccessServiceName)
		} else {
			fmt.Fprintf(&builder, "nohup %s/usbmuxd %s >/var/log/ipatool-usbmuxd.log 2>&1 &\n", usbAccessInstallDir, strings.Join(usbmuxdServiceArgs(), " "))
		}
	} else if !status.ServiceRunning && hasSystemd() {
		builder.WriteString("systemctl enable --now usbmuxd.service\n")
	}

	builder.WriteString("sleep 1\n")
	builder.WriteString("exit 0\n")

	return writeTemporaryFile("ipatool-usb-access-*.sh", builder.String())
}

// usbmuxdServiceArgs keeps the daemon running in the foreground for systemd
// or nohup. In particular, -x means "ask an existing instance to exit"; it is
// not a service-start option.
func usbmuxdServiceArgs() []string {
	return []string{"-f"}
}

// hasSystemd reports whether the host is managed by systemd, which decides
// whether the daemon is installed as a unit or started by hand.
func hasSystemd() bool {
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return true
	}

	_, err := exec.LookPath("systemctl")

	return err == nil
}

// runPrivilegedScript runs the helper as root: directly when the GUI already is
// root, through pkexec otherwise. pkexec shows the desktop password dialog.
func runPrivilegedScript(script string) (string, error) {
	if os.Geteuid() == 0 {
		output, err := exec.Command("/bin/sh", script).CombinedOutput()

		return string(output), err
	}

	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return "", errors.New("pkexec is not installed: run the commands below in a terminal to enable USB access")
	}

	output, err := exec.Command(pkexec, "/bin/sh", script).CombinedOutput()

	return string(output), err
}

// writeTemporaryFile writes an executable helper and returns its path.
func writeTemporaryFile(pattern, content string) (string, error) {
	file, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}

	path := file.Name()

	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		_ = os.Remove(path)

		return "", err
	}

	if err := file.Close(); err != nil {
		_ = os.Remove(path)

		return "", err
	}

	if err := os.Chmod(path, 0o700); err != nil {
		_ = os.Remove(path)

		return "", err
	}

	return path, nil
}

// handleAPIUSBAccess reports the USB access state and, on POST, installs it.
func handleAPIUSBAccess(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		jsonResponse(w, http.StatusOK, usbAccessPayload(usbAccessStatusNow(), nil))
	case http.MethodPost:
		status, err := installUSBAccess()
		if err != nil {
			jsonResponse(w, http.StatusConflict, usbAccessPayload(status, err))
			return
		}

		jsonResponse(w, http.StatusOK, usbAccessPayload(status, nil))
	default:
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// usbAccessPayload shapes the answer for the page.
func usbAccessPayload(status usbAccessStatus, err error) map[string]interface{} {
	payload := map[string]interface{}{
		"success":        err == nil,
		"supported":      status.Supported,
		"serviceRunning": status.ServiceRunning,
		"rulesInstalled": status.RulesInstalled,
		"needsSetup":     status.NeedsSetup(),
		"daemon":         status.Daemon,
		"rules":          status.Rules,
		"commands":       status.Commands,
	}

	if err != nil {
		payload["message"] = err.Error()
	}

	if status.Error != "" {
		payload["detail"] = status.Error
	}

	return payload
}
