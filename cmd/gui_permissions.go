package cmd

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// The GUI lives next to a folder of helpers it has to execute, and it writes
// downloads into the same tree. Two things break that quietly:
//
//   - an unpacked artifact arrives without the executable bit, because the
//     archive upload drops it, and every tool call turns into "permission
//     denied" much later, in the middle of a download;
//   - macOS marks everything it downloaded with the quarantine attribute and
//     then refuses to start the binaries at all.
//
// Neither is visible from the window, and neither is fixed by reinstalling. The
// check below runs right after the page opens, lists what is wrong and offers the
// button that repairs it: the fix is a chmod, an xattr call and a writable
// download folder, nothing more.

// permissionToolNames are the helpers the GUI executes directly. ideviceinstaller
// installs, idevicepair pairs, idevice_id lists, ideviceinfo reads properties and
// netmuxd is the optional shim for phones Apple's own service ignores.
var permissionToolNames = []string{"idevice_id", "ideviceinfo", "ideviceinstaller", "idevicepair", "netmuxd"}

// permissionCheck is one line of the first-run report. LabelKey is translated by
// the page; Detail carries the raw evidence (file modes, paths, the error text)
// that does not need a translation.
type permissionCheck struct {
	ID       string   `json:"id"`
	LabelKey string   `json:"labelKey"`
	OK       bool     `json:"ok"`
	Detail   string   `json:"detail,omitempty"`
	Paths    []string `json:"paths,omitempty"`
	Fixable  bool     `json:"fixable"`
	Fixed    bool     `json:"fixed,omitempty"`
	FixError string   `json:"fixError,omitempty"`
}

// permissionReport is what the page renders: the checks, whether the fix button
// has anything to do, and the commands the button runs, so the same repair can be
// made by hand in a terminal.
type permissionReport struct {
	Platform string            `json:"platform"`
	WorkDir  string            `json:"workDir"`
	Checks   []permissionCheck `json:"checks"`
	NeedsFix bool              `json:"needsFix"`
	CanFix   bool              `json:"canFix"`
	Fixed    int               `json:"fixed"`
	Commands []string          `json:"commands,omitempty"`
}

// permissionTargets is everything the checks look at. Tests build their own
// instead of depending on where the test binary happens to live.
type permissionTargets struct {
	HostOS  string
	WorkDir string
	Tools   []string // full paths of the bundled tools that exist
	Missing []string // names the bundle does not ship at all
}

// permissionQuarantine answers whether macOS has marked the path as downloaded,
// and whether the question could be answered at all. xattr is absent on Windows
// and on a stripped-down Linux, where the check simply does not apply.
var permissionQuarantine = func(path string) (quarantined bool, known bool) {
	out, err := exec.Command("xattr", "-p", "com.apple.quarantine", path).CombinedOutput()
	if err == nil {
		return true, true
	}

	// "No such xattr" is the healthy answer; anything else (no xattr binary, an
	// unreadable file) means the question stays open.
	if strings.Contains(strings.ToLower(string(out)), "no such xattr") {
		return false, true
	}

	return false, false
}

// fileModeIssues returns the tools that are not executable, with the mode they
// currently carry so the report can show why.
type permissionFileIssue struct {
	Path string
	Name string
	Mode os.FileMode
}

func (i permissionFileIssue) String() string {
	return fmt.Sprintf("%s %04o", i.Name, i.Mode.Perm())
}

func permissionTargetsNow() permissionTargets {
	targets := permissionTargets{
		HostOS:  runtime.GOOS,
		WorkDir: appWorkingDir(),
	}

	for _, name := range permissionToolNames {
		path := findToolInAppBundle(name)
		if path == "" {
			targets.Missing = append(targets.Missing, name)

			continue
		}

		targets.Tools = append(targets.Tools, path)
	}

	sort.Strings(targets.Missing)
	sort.Strings(targets.Tools)

	return targets
}

// permissionChecks inspects the targets without changing anything.
func permissionChecks(targets permissionTargets) []permissionCheck {
	checks := []permissionCheck{permissionToolsPresentCheck(targets)}

	// Windows has no executable bit: a .exe either runs or it does not.
	if targets.HostOS != "windows" {
		checks = append(checks, permissionToolsExecutableCheck(targets))
	}

	if targets.HostOS == "darwin" {
		if check, ok := permissionQuarantineCheck(targets); ok {
			checks = append(checks, check)
		}
	}

	// Linux needs one thing the other systems do not: a udev rule and a running
	// mux service, otherwise the tools are there but see no cable-connected
	// device at all.
	if targets.HostOS == "linux" {
		checks = append(checks, permissionToolsRuntimeCheck(targets))
		checks = append(checks, permissionUSBAccessCheck())
	}

	return append(checks, permissionWorkDirCheck(targets))
}

func permissionToolsPresentCheck(targets permissionTargets) permissionCheck {
	check := permissionCheck{
		ID:       "perm_tools_present",
		LabelKey: "permissions_check_tools_present",
		OK:       len(targets.Missing) == 0,
	}

	if !check.OK {
		check.Detail = strings.Join(targets.Missing, ", ")
	}

	return check
}

func permissionToolsExecutableCheck(targets permissionTargets) permissionCheck {
	check := permissionCheck{
		ID:       "perm_tools_exec",
		LabelKey: "permissions_check_tools_exec",
		OK:       true,
		Fixable:  true,
	}

	var issues []permissionFileIssue

	for _, path := range targets.Tools {
		fi, err := os.Stat(path)
		if err != nil {
			check.OK = false
			check.Detail = err.Error()

			return check
		}

		if fi.Mode().Perm()&0o111 == 0 {
			issues = append(issues, permissionFileIssue{Path: path, Name: filepath.Base(path), Mode: fi.Mode()})
		}
	}

	if len(issues) == 0 {
		return check
	}

	check.OK = false

	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.String())
		check.Paths = append(check.Paths, issue.Path)
	}

	check.Detail = strings.Join(parts, ", ")

	return check
}

// permissionQuarantineCheck only reports when the attribute is really there: a
// check that cannot be answered is left out instead of showing a permanent warning.
// permissionToolsRuntimeCheck proves that the bundled tools really start. On
// Linux they link against the libraries that are shipped in tools/lib, and a
// partially unpacked archive, a bundle copied without its lib folder or a
// distribution with an incompatible glibc shows up here instead of in the middle
// of an install.
func permissionToolsRuntimeCheck(targets permissionTargets) permissionCheck {
	check := permissionCheck{
		ID:       "perm_tools_runtime",
		LabelKey: "permissions_check_tools_runtime",
		OK:       true,
	}

	var broken []string

	for _, path := range targets.Tools {
		out, err := exec.Command(path, "--help").CombinedOutput()
		if err == nil {
			continue
		}

		text := strings.ToLower(string(out))
		if !strings.Contains(text, "shared librar") &&
			!strings.Contains(text, "cannot open shared object") &&
			!strings.Contains(text, "error while loading") &&
			!strings.Contains(text, "version `glibc") &&
			!strings.Contains(text, "glibc_2.") {
			// A tool that rejects --help is not a packaging problem.
			continue
		}

		detail := strings.TrimSpace(string(out))
		if index := strings.IndexByte(detail, '\n'); index >= 0 {
			detail = detail[:index]
		}

		broken = append(broken, filepath.Base(path)+": "+detail)
		check.Paths = append(check.Paths, path)
	}

	if len(broken) == 0 {
		return check
	}

	check.OK = false
	check.Detail = strings.Join(broken, "\n")

	return check
}

func permissionQuarantineCheck(targets permissionTargets) (permissionCheck, bool) {
	check := permissionCheck{
		ID:       "perm_quarantine",
		LabelKey: "permissions_check_quarantine",
		OK:       true,
		Fixable:  true,
	}

	paths := append([]string{}, targets.Tools...)
	if exe, err := os.Executable(); err == nil && exe != "" {
		paths = append(paths, exe)
	}

	if targets.WorkDir != "" {
		paths = append(paths, targets.WorkDir)
	}

	var flagged, unknown []string

	for _, path := range paths {
		quarantined, known := permissionQuarantine(path)
		if !known {
			unknown = append(unknown, path)

			continue
		}

		if quarantined {
			flagged = append(flagged, path)
		}
	}

	// Nothing could be inspected (no xattr, an unreadable tree): say nothing
	// rather than claim the files are clean.
	if len(flagged) == 0 && len(unknown) == len(paths) {
		return permissionCheck{}, false
	}

	if len(flagged) == 0 {
		return check, true
	}

	check.OK = false
	check.Paths = flagged
	check.Detail = strings.Join(flagged, "\n")

	return check, true
}

func permissionWorkDirCheck(targets permissionTargets) permissionCheck {
	check := permissionCheck{
		ID:       "perm_workdir",
		LabelKey: "permissions_check_workdir",
		OK:       true,
		Fixable:  true,
	}

	if targets.WorkDir == "" {
		return check
	}

	if err := permissionProbeWrite(targets.WorkDir); err != nil {
		check.OK = false
		check.Detail = err.Error()
	}

	return check
}

// permissionProbeWrite is the only honest way to ask "can the GUI write here":
// stat tells you the mode, not whether an ACL, a read-only volume or a sandbox
// stops the write.
func permissionProbeWrite(dir string) error {
	f, err := os.CreateTemp(dir, ".ipatool-permission-*")
	if err != nil {
		return err
	}

	name := f.Name()
	_ = f.Close()

	if err := os.Remove(name); err != nil {
		return err
	}

	return nil
}

// permissionFixCommands lists the shell equivalents of the button, so a user who
// prefers a terminal can run the same repair by hand.
func permissionFixCommands(targets permissionTargets, checks []permissionCheck) []string {
	var commands []string

	for _, check := range checks {
		if check.OK || !check.Fixable {
			continue
		}

		switch check.ID {
		case "perm_tools_exec":
			commands = append(commands, "chmod +x tools/*")
		case "perm_quarantine":
			commands = append(commands, "xattr -dr com.apple.quarantine .")
		case "perm_workdir":
			commands = append(commands, fmt.Sprintf("chmod u+w %q", targets.WorkDir))
		case "perm_usb_access":
			commands = append(commands, usbAccessCommands(permissionUSBAccessState())...)
		}
	}

	return commands
}

func permissionReportFor(targets permissionTargets) permissionReport {
	checks := permissionChecks(targets)

	report := permissionReport{
		Platform: targets.HostOS,
		WorkDir:  targets.WorkDir,
		Checks:   checks,
	}

	for _, check := range checks {
		if check.OK {
			continue
		}

		report.NeedsFix = true

		if check.Fixable {
			report.CanFix = true
		}
	}

	report.Commands = permissionFixCommands(targets, checks)

	return report
}

func permissionReportNow() permissionReport {
	return permissionReportFor(permissionTargetsNow())
}

// applyPermissionFixes repairs what can be repaired and re-checks everything
// afterwards, so the page shows the result instead of trusting the command.
func applyPermissionFixes(targets permissionTargets) permissionReport {
	before := permissionReportFor(targets)
	failures := make(map[string][]string)

	if targets.HostOS != "windows" {
		for _, path := range targets.Tools {
			fi, err := os.Stat(path)
			if err != nil || fi.Mode().Perm()&0o111 != 0 {
				continue
			}

			if err := os.Chmod(path, 0o755); err != nil {
				failures["perm_tools_exec"] = append(failures["perm_tools_exec"], err.Error())
			}
		}
	}

	if targets.HostOS == "darwin" {
		// The attribute is inherited by everything inside the folder, so one
		// recursive call clears the whole tree.
		for _, dir := range permissionQuarantineDirs(targets) {
			if out, err := exec.Command("xattr", "-dr", "com.apple.quarantine", dir).CombinedOutput(); err != nil {
				failures["perm_quarantine"] = append(failures["perm_quarantine"], strings.TrimSpace(string(out)))
			}
		}
	}

	if targets.HostOS == "linux" && !permissionUSBAccessCheck().OK {
		if _, err := installUSBAccess(); err != nil {
			failures["perm_usb_access"] = append(failures["perm_usb_access"], err.Error())
		}
	}

	if targets.WorkDir != "" {
		if err := permissionProbeWrite(targets.WorkDir); err != nil {
			if fixErr := permissionMakeWritable(targets.WorkDir); fixErr != nil {
				failures["perm_workdir"] = append(failures["perm_workdir"], fixErr.Error())
			}
		}
	}

	after := permissionReportFor(targets)
	after.Fixed = 0

	wasOK := make(map[string]bool, len(before.Checks))
	for _, check := range before.Checks {
		wasOK[check.ID] = check.OK
	}

	for i := range after.Checks {
		id := after.Checks[i].ID

		if wasOK[id] || after.Checks[i].OK {
			after.Checks[i].Fixed = !wasOK[id] && after.Checks[i].OK
		}

		if !after.Checks[i].OK {
			if messages := failures[id]; len(messages) > 0 {
				after.Checks[i].FixError = strings.Join(messages, "; ")
			}
		}

		if after.Checks[i].Fixed {
			after.Fixed++
		}
	}

	return after
}

func permissionQuarantineDirs(targets permissionTargets) []string {
	seen := make(map[string]bool)
	var dirs []string

	add := func(dir string) {
		if dir == "" || seen[dir] {
			return
		}

		seen[dir] = true
		dirs = append(dirs, dir)
	}

	for _, path := range targets.Tools {
		add(filepath.Dir(path))
	}

	if exe, err := os.Executable(); err == nil && exe != "" {
		add(filepath.Dir(exe))
	}

	add(targets.WorkDir)

	return dirs
}

// permissionMakeWritable adds the owner bits back. Changing the mode of a folder
// the user does not own fails, and that failure is reported as is.
func permissionMakeWritable(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}

	mode := fi.Mode().Perm()
	if mode&0o700 == 0o700 {
		return nil
	}

	return os.Chmod(dir, mode|0o700)
}

func handleAPIPermissions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")

		return
	}

	jsonResponse(w, http.StatusOK, permissionReportNow())
}

func handleAPIPermissionsFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")

		return
	}

	jsonResponse(w, http.StatusOK, applyPermissionFixes(permissionTargetsNow()))
}

// permissionUSBAccessState is the seam for the Linux USB check. The real one
// probes the host, so a test that inspects the rest of the report replaces it
// instead of depending on whether the machine running the tests has usbmuxd.
var permissionUSBAccessState = func() usbAccessStatus { return usbAccessStatusNow() }

// permissionUSBAccessCheck reports whether cable-connected devices can be seen:
// a mux service has to answer and udev has to let the session open the device.
func permissionUSBAccessCheck() permissionCheck {
	status := permissionUSBAccessState()

	check := permissionCheck{
		ID:       "perm_usb_access",
		LabelKey: "permissions_check_usb_access",
		OK:       !status.NeedsSetup(),
		Fixable:  true,
	}

	service := "no"
	if status.ServiceRunning {
		service = "yes"
	}

	rules := "no"
	if status.RulesInstalled {
		rules = "yes"
	}

	check.Detail = fmt.Sprintf("usbmuxd: %s; udev: %s", service, rules)

	return check
}
