package cmd

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
)

// Library folder
//
// The download folder doubles as the local library, and its historical default
// is the "apps" folder next to the executable. That default is a poor fit for a
// user whose packages live on another disk, so the folder can be chosen in the
// interface. The choice is remembered in the GUI state directory and applied
// before the next request, without a restart:
//
//	stateDirectory/settings.json  {"libraryDir": "<absolute path>"}
//
// An empty or unreadable setting means "keep the default", which is also what
// the Reset button writes back.

const (
	// guiSettingsFileName is the settings document inside the state directory.
	// It holds only user preferences, never secrets.
	guiSettingsFileName = "settings.json"
	// libraryWriteCheckPrefix names the throwaway file used to prove that the
	// chosen folder is writable before it is accepted.
	libraryWriteCheckPrefix = ".ipatool-write-check-"
)

// errFolderPickerCancelled reports that the user closed the folder dialog
// without choosing anything. It is not an error for the caller.
var errFolderPickerCancelled = errors.New("folder selection was cancelled")

// guiSettingsFile mirrors settings.json. Only non-secret preferences belong
// here; an empty LibraryDir keeps the default folder.
type guiSettingsFile struct {
	LibraryDir string `json:"libraryDir,omitempty"`
}

// libraryDirectoryInfo is what the interface needs to render the folder row:
// the folder in use, the default it falls back to, and whether they are equal.
type libraryDirectoryInfo struct {
	Directory        string `json:"directory"`
	DefaultDirectory string `json:"defaultDirectory"`
	IsDefault        bool   `json:"isDefault"`
}

// guiSettings keeps the chosen library folder in memory after it was read once.
var guiSettings = struct {
	sync.Mutex
	stateDirectory string
	libraryDir     string
	loaded         bool
}{}

// configureGUISettings points the settings store at the state directory. It is
// called once while the GUI starts; an empty directory keeps the store off,
// which is what tests without a state directory rely on.
func configureGUISettings(stateDirectory string) {
	directory := strings.TrimSpace(stateDirectory)
	if directory == "" {
		return
	}

	guiSettings.Lock()
	defer guiSettings.Unlock()

	if guiSettings.stateDirectory == directory {
		return
	}

	guiSettings.stateDirectory = directory
	guiSettings.libraryDir = ""
	guiSettings.loaded = false
	loadGUISettingsLocked()
}

// settingsPathLocked returns the settings document path. The caller holds the lock.
func settingsPathLocked() string {
	return filepath.Join(guiSettings.stateDirectory, guiSettingsFileName)
}

// loadGUISettingsLocked reads the settings document once. A missing or
// unreadable document is not an error: the GUI then simply keeps its defaults,
// because a broken preferences file must not stop the application from starting.
// The caller holds the lock.
func loadGUISettingsLocked() {
	if guiSettings.loaded || guiSettings.stateDirectory == "" {
		return
	}

	guiSettings.loaded = true

	data, err := os.ReadFile(settingsPathLocked())
	if err != nil {
		return
	}

	var file guiSettingsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return
	}

	guiSettings.libraryDir = strings.TrimSpace(file.LibraryDir)
}

// configuredLibraryDirectory returns the chosen folder, or "" when the default
// folder is in use.
func configuredLibraryDirectory() string {
	guiSettings.Lock()
	defer guiSettings.Unlock()

	loadGUISettingsLocked()

	return guiSettings.libraryDir
}

// defaultLibraryDirectory is the historical download folder: "apps" next to the
// executable. It stays the default unless the user picks something else.
func defaultLibraryDirectory() string {
	return defaultDownloadDir()
}

// currentLibraryDirectoryInfo describes the folder in use for the interface.
func currentLibraryDirectoryInfo() libraryDirectoryInfo {
	directory := configuredLibraryDirectory()
	fallback := defaultLibraryDirectory()

	if directory == "" {
		return libraryDirectoryInfo{Directory: fallback, DefaultDirectory: fallback, IsDefault: true}
	}

	return libraryDirectoryInfo{Directory: directory, DefaultDirectory: fallback, IsDefault: directory == fallback}
}

// saveLibraryDirectory stores the choice. An empty path resets to the default
// and removes the preference instead of remembering the current default, so a
// later version with a different default folder still moves with it.
func saveLibraryDirectory(requested string) (libraryDirectoryInfo, error) {
	guiSettings.Lock()
	defer guiSettings.Unlock()

	if guiSettings.stateDirectory == "" {
		return libraryDirectoryInfo{}, errors.New("the library folder cannot be saved: the state directory is not configured")
	}

	loadGUISettingsLocked()

	directory, err := normalizeLibraryDirectory(requested)
	if err != nil {
		return libraryDirectoryInfo{}, err
	}

	previous := guiSettings.libraryDir
	guiSettings.libraryDir = directory

	if writeErr := writeGUISettingsLocked(); writeErr != nil {
		guiSettings.libraryDir = previous

		return libraryDirectoryInfo{}, writeErr
	}

	return currentLibraryDirectoryInfoLocked(), nil
}

// currentLibraryDirectoryInfoLocked is currentLibraryDirectoryInfo while the
// lock is already held by the caller.
func currentLibraryDirectoryInfoLocked() libraryDirectoryInfo {
	fallback := defaultLibraryDirectory()
	if guiSettings.libraryDir == "" {
		return libraryDirectoryInfo{Directory: fallback, DefaultDirectory: fallback, IsDefault: true}
	}

	return libraryDirectoryInfo{
		Directory:        guiSettings.libraryDir,
		DefaultDirectory: fallback,
		IsDefault:        guiSettings.libraryDir == fallback,
	}
}

// normalizeLibraryDirectory turns user input into an absolute, writable folder.
// An empty value means "use the default" and yields "".
func normalizeLibraryDirectory(requested string) (string, error) {
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" {
		return "", nil
	}

	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot resolve the home folder: %w", err)
		}

		trimmed = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(trimmed[1:], "/"), `\`))
	}

	absolute, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid folder: %w", err)
	}

	cleaned := filepath.Clean(absolute)

	if err := os.MkdirAll(cleaned, 0o755); err != nil {
		return "", fmt.Errorf("cannot create the folder: %w", err)
	}

	info, err := os.Stat(cleaned)
	if err != nil {
		return "", fmt.Errorf("cannot access the folder: %w", err)
	}

	if !info.IsDir() {
		return "", errors.New("the chosen path is a file, not a folder")
	}

	// The library is written into, so a read-only folder has to be rejected
	// here: accepting it would only move the failure to the next download, where
	// it looks like an App Store problem.
	probe, err := os.CreateTemp(cleaned, libraryWriteCheckPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("the folder is not writable: %w", err)
	}

	probePath := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probePath)

	return cleaned, nil
}

// writeGUISettingsLocked writes the settings document atomically. The caller
// holds the lock.
func writeGUISettingsLocked() error {
	data, err := json.MarshalIndent(guiSettingsFile{LibraryDir: guiSettings.libraryDir}, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot encode the settings: %w", err)
	}

	data = append(data, '\n')

	temporary, err := os.CreateTemp(guiSettings.stateDirectory, ".settings-*.json")
	if err != nil {
		return fmt.Errorf("cannot save the settings: %w", err)
	}

	temporaryPath := temporary.Name()

	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)

		return fmt.Errorf("cannot save the settings: %w", err)
	}

	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)

		return fmt.Errorf("cannot save the settings: %w", err)
	}

	if err := os.Chmod(temporaryPath, 0o600); err != nil {
		_ = os.Remove(temporaryPath)

		return fmt.Errorf("cannot save the settings: %w", err)
	}

	if err := os.Rename(temporaryPath, settingsPathLocked()); err != nil {
		_ = os.Remove(temporaryPath)

		return fmt.Errorf("cannot save the settings: %w", err)
	}

	return nil
}

// handleAPILibraryDirectory reports the folder in use and stores a new choice.
// POST with an empty path goes back to the default folder.
func handleAPILibraryDirectory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		respondLibraryDirectory(w, http.StatusOK, currentLibraryDirectoryInfo())
	case http.MethodPost:
		var req struct {
			Path string `json:"path"`
		}

		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonError(w, http.StatusBadRequest, "invalid payload")

			return
		}

		info, err := saveLibraryDirectory(req.Path)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())

			return
		}

		respondLibraryDirectory(w, http.StatusOK, info)
	default:
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// respondLibraryDirectory answers with the folder state.
func respondLibraryDirectory(w http.ResponseWriter, status int, info libraryDirectoryInfo) {
	jsonResponse(w, status, map[string]interface{}{
		"success":          true,
		"directory":        info.Directory,
		"defaultDirectory": info.DefaultDirectory,
		"isDefault":        info.IsDefault,
	})
}

// handleAPILibraryDirectoryPick opens the native folder dialog and answers with
// the chosen path. The choice is not stored here: the interface saves it in a
// second request, so a dialog that was opened by accident changes nothing.
func handleAPILibraryDirectoryPick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")

		return
	}

	path, err := pickLibraryDirectory(currentLibraryDirectoryInfo().Directory)
	if err != nil {
		if errors.Is(err, errFolderPickerCancelled) {
			jsonResponse(w, http.StatusOK, map[string]interface{}{"success": true, "cancelled": true})

			return
		}

		jsonError(w, http.StatusInternalServerError, err.Error())

		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{"success": true, "path": path})
}

// pickLibraryDirectory shows the folder chooser of the host system, starting in
// the given folder, and returns the selection.
func pickLibraryDirectory(current string) (string, error) {
	var (
		path string
		err  error
	)

	switch runtime.GOOS {
	case "darwin":
		path, err = pickLibraryDirectoryDarwin(current)
	case "windows":
		path, err = pickLibraryDirectoryWindows(current)
	default:
		path, err = pickLibraryDirectoryLinux(current)
	}

	if err != nil {
		return "", err
	}

	path = strings.TrimSpace(path)
	if path == "" {
		return "", errFolderPickerCancelled
	}

	return filepath.Clean(path), nil
}

// pickLibraryDirectoryDarwin uses AppleScript, which every macOS install has.
// The folder is embedded as an escaped string literal rather than passed on the
// command line, because osascript treats extra arguments as script files.
// Error -128 is "user cancelled" and is turned into a normal answer.
func pickLibraryDirectoryDarwin(current string) (string, error) {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(current)

	script := `try
	set chosen to choose folder with prompt "Choose the library folder" default location (POSIX file "` + escaped + `")
on error number -128
	return ""
end try
return POSIX path of chosen`

	output, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if message := strings.TrimSpace(string(exitErr.Stderr)); message != "" {
				return "", fmt.Errorf("the folder dialog failed: %s", message)
			}
		}

		return "", fmt.Errorf("the folder dialog failed: %w", err)
	}

	return string(output), nil
}

// pickLibraryDirectoryWindows shows the classic folder dialog through
// PowerShell. The script is base64-encoded (UTF-16LE), which is the only form
// that survives paths with spaces, quotes and non-ASCII characters.
func pickLibraryDirectoryWindows(current string) (string, error) {
	script := `
Add-Type -AssemblyName System.Windows.Forms | Out-Null
$dialog = New-Object System.Windows.Forms.FolderBrowserDialog
$dialog.Description = 'Choose the library folder'
$dialog.ShowNewFolderButton = $true
$current = '` + strings.ReplaceAll(current, "'", "''") + `'
if ($current -and (Test-Path -LiteralPath $current)) { $dialog.SelectedPath = $current }
if ($dialog.ShowDialog() -ne [System.Windows.Forms.DialogResult]::OK) { return }
[Console]::Out.Write($dialog.SelectedPath)
`

	encoded := base64.StdEncoding.EncodeToString([]byte(utf16LE(script)))

	output, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-STA", "-EncodedCommand", encoded).Output()
	if err != nil {
		return "", fmt.Errorf("the folder dialog failed: %w", err)
	}

	return string(output), nil
}

// utf16LE encodes a string the way PowerShell's -EncodedCommand expects.
func utf16LE(text string) []byte {
	units := utf16.Encode([]rune(text))
	encoded := make([]byte, 0, len(units)*2)

	for _, unit := range units {
		encoded = append(encoded, byte(unit), byte(unit>>8))
	}

	return encoded
}

// pickLibraryDirectoryLinux uses whichever dialog tool the desktop provides.
// The path can still be typed by hand in the interface when neither is there.
func pickLibraryDirectoryLinux(current string) (string, error) {
	if binary, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--directory", "--title=Choose the library folder"}

		if current != "" {
			args = append(args, "--filename="+strings.TrimRight(current, string(os.PathSeparator))+string(os.PathSeparator))
		}

		return runFolderDialog(binary, args...)
	}

	if binary, err := exec.LookPath("kdialog"); err == nil {
		return runFolderDialog(binary, "--getexistingdirectory", current)
	}

	return "", errors.New("no folder dialog is available: install zenity or kdialog, or type the folder path")
}

// runFolderDialog runs a dialog binary and treats "exited without output" as a
// cancelled dialog instead of an error.
func runFolderDialog(binary string, args ...string) (string, error) {
	output, err := exec.Command(binary, args...).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if strings.TrimSpace(string(output)) == "" {
				return "", errFolderPickerCancelled
			}

			return "", fmt.Errorf("the folder dialog failed: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}

		return "", fmt.Errorf("the folder dialog failed: %w", err)
	}

	return string(output), nil
}
