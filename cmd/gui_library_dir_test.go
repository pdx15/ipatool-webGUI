package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useTemporaryGUISettings points the settings store at a fresh directory for one
// test and puts the previous store back afterwards.
func useTemporaryGUISettings(t *testing.T) string {
	t.Helper()

	guiSettings.Lock()
	previousDirectory := guiSettings.stateDirectory
	previousLibrary := guiSettings.libraryDir
	previousLoaded := guiSettings.loaded
	guiSettings.Unlock()

	t.Cleanup(func() {
		guiSettings.Lock()
		guiSettings.stateDirectory = previousDirectory
		guiSettings.libraryDir = previousLibrary
		guiSettings.loaded = previousLoaded
		guiSettings.Unlock()
	})

	directory := t.TempDir()
	configureGUISettings(directory)

	return directory
}

// reloadGUISettingsForTest forgets the in-memory copy, which is what a restart
// of the GUI does.
func reloadGUISettingsForTest(t *testing.T) {
	t.Helper()

	guiSettings.Lock()
	guiSettings.loaded = false
	guiSettings.libraryDir = ""
	guiSettings.Unlock()
}

func TestLibraryDirectoryDefaultsToTheAppsFolder(t *testing.T) {
	useTemporaryGUISettings(t)

	if got, want := libraryDirectory(), defaultLibraryDirectory(); got != want {
		t.Fatalf("libraryDirectory() = %q, want the default %q", got, want)
	}

	info := currentLibraryDirectoryInfo()
	if !info.IsDefault {
		t.Errorf("IsDefault = false for an untouched library, want true")
	}

	if info.Directory != info.DefaultDirectory {
		t.Errorf("Directory = %q, DefaultDirectory = %q, want them equal", info.Directory, info.DefaultDirectory)
	}
}

func TestSaveLibraryDirectoryRemembersTheChoice(t *testing.T) {
	stateDirectory := useTemporaryGUISettings(t)

	// A space in the name keeps the quoting honest.
	target := filepath.Join(t.TempDir(), "my library")

	info, err := saveLibraryDirectory(target)
	if err != nil {
		t.Fatalf("saveLibraryDirectory(%q) failed: %v", target, err)
	}

	if info.Directory != target {
		t.Errorf("Directory = %q, want %q", info.Directory, target)
	}

	if info.IsDefault {
		t.Errorf("IsDefault = true for a custom folder, want false")
	}

	if got := libraryDirectory(); got != target {
		t.Errorf("libraryDirectory() = %q, want %q", got, target)
	}

	// The choice has to survive a restart, which means it is in settings.json.
	data, err := os.ReadFile(filepath.Join(stateDirectory, guiSettingsFileName))
	if err != nil {
		t.Fatalf("cannot read %s: %v", guiSettingsFileName, err)
	}

	var file guiSettingsFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("cannot parse %s: %v", guiSettingsFileName, err)
	}

	if file.LibraryDir != target {
		t.Errorf("settings.json libraryDir = %q, want %q", file.LibraryDir, target)
	}

	reloadGUISettingsForTest(t)

	if got := libraryDirectory(); got != target {
		t.Errorf("libraryDirectory() after reload = %q, want %q", got, target)
	}
}

func TestSaveLibraryDirectoryResetsToTheDefault(t *testing.T) {
	stateDirectory := useTemporaryGUISettings(t)

	target := filepath.Join(t.TempDir(), "somewhere")
	if _, err := saveLibraryDirectory(target); err != nil {
		t.Fatalf("saveLibraryDirectory(%q) failed: %v", target, err)
	}

	info, err := saveLibraryDirectory("   ")
	if err != nil {
		t.Fatalf("resetting the library folder failed: %v", err)
	}

	if !info.IsDefault {
		t.Errorf("IsDefault = false after reset, want true")
	}

	if got, want := info.Directory, defaultLibraryDirectory(); got != want {
		t.Errorf("Directory after reset = %q, want %q", got, want)
	}

	data, err := os.ReadFile(filepath.Join(stateDirectory, guiSettingsFileName))
	if err != nil {
		t.Fatalf("cannot read %s: %v", guiSettingsFileName, err)
	}

	var file guiSettingsFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("cannot parse %s: %v", guiSettingsFileName, err)
	}

	if file.LibraryDir != "" {
		t.Errorf("settings.json libraryDir = %q after reset, want it empty", file.LibraryDir)
	}
}

func TestNormalizeLibraryDirectoryExpandsHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory: %v", err)
	}

	name := filepath.Join(home, "ipatool-library-test")
	t.Cleanup(func() { _ = os.RemoveAll(name) })

	got, err := normalizeLibraryDirectory("~/ipatool-library-test")
	if err != nil {
		t.Fatalf("normalizeLibraryDirectory failed: %v", err)
	}

	if got != name {
		t.Errorf("normalizeLibraryDirectory = %q, want %q", got, name)
	}
}

func TestNormalizeLibraryDirectoryRejectsAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Numbers.pkg")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatalf("cannot write the test file: %v", err)
	}

	if _, err := normalizeLibraryDirectory(file); err == nil {
		t.Fatalf("normalizeLibraryDirectory(%q) = nil error for a file", file)
	}
}

func TestBrokenSettingsFileKeepsTheDefaultFolder(t *testing.T) {
	stateDirectory := useTemporaryGUISettings(t)

	if err := os.WriteFile(filepath.Join(stateDirectory, guiSettingsFileName), []byte("{ this is not json"), 0o600); err != nil {
		t.Fatalf("cannot write %s: %v", guiSettingsFileName, err)
	}

	reloadGUISettingsForTest(t)

	if got, want := libraryDirectory(), defaultLibraryDirectory(); got != want {
		t.Errorf("libraryDirectory() = %q, want the default %q", got, want)
	}
}

// Every download lands in the folder settings.json holds, so a saved package is
// visible in the Library tab without a copy. A different folder for one download
// is not an option the interface offers.
func TestDownloadsUseTheLibraryFolder(t *testing.T) {
	useTemporaryGUISettings(t)

	if got, want := downloadOutputDirectory(), defaultLibraryDirectory(); got != want {
		t.Errorf("downloadOutputDirectory() without settings = %q, want the default %q", got, want)
	}

	target := filepath.Join(t.TempDir(), "downloads")
	if _, err := saveLibraryDirectory(target); err != nil {
		t.Fatalf("saveLibraryDirectory(%q) failed: %v", target, err)
	}

	if got := downloadOutputDirectory(); got != target {
		t.Errorf("downloadOutputDirectory() = %q, want %q", got, target)
	}

	// A second choice has to be picked up as well: the folder is read per
	// request, not cached in the download code.
	second := filepath.Join(t.TempDir(), "second")
	if _, err := saveLibraryDirectory(second); err != nil {
		t.Fatalf("saveLibraryDirectory(%q) failed: %v", second, err)
	}

	if got := downloadOutputDirectory(); got != second {
		t.Errorf("downloadOutputDirectory() after a second choice = %q, want %q", got, second)
	}

	// Resetting the setting moves downloads back to the default folder.
	if _, err := saveLibraryDirectory(""); err != nil {
		t.Fatalf("saveLibraryDirectory(\"\") failed: %v", err)
	}

	if got, want := downloadOutputDirectory(), defaultLibraryDirectory(); got != want {
		t.Errorf("downloadOutputDirectory() after the reset = %q, want the default %q", got, want)
	}
}

func TestHandleAPILibraryDirectory(t *testing.T) {
	useTemporaryGUISettings(t)

	recorder := httptest.NewRecorder()
	handleAPILibraryDirectory(recorder, httptest.NewRequest(http.MethodGet, "/api/library/directory", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d", recorder.Code, http.StatusOK)
	}

	var initial struct {
		Success          bool   `json:"success"`
		Directory        string `json:"directory"`
		DefaultDirectory string `json:"defaultDirectory"`
		IsDefault        bool   `json:"isDefault"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &initial); err != nil {
		t.Fatalf("cannot parse the GET answer: %v", err)
	}

	if !initial.Success || !initial.IsDefault || initial.Directory == "" {
		t.Fatalf("GET answer = %+v, want the default folder", initial)
	}

	target := filepath.Join(t.TempDir(), "library")
	body := strings.NewReader(`{"path":"` + strings.ReplaceAll(target, `\`, `\\`) + `"}`)
	recorder = httptest.NewRecorder()
	handleAPILibraryDirectory(recorder, httptest.NewRequest(http.MethodPost, "/api/library/directory", body))

	if recorder.Code != http.StatusOK {
		t.Fatalf("POST status = %d, want %d (body %s)", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	var saved struct {
		Success   bool   `json:"success"`
		Directory string `json:"directory"`
		IsDefault bool   `json:"isDefault"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &saved); err != nil {
		t.Fatalf("cannot parse the POST answer: %v", err)
	}

	if !saved.Success || saved.IsDefault || saved.Directory != target {
		t.Errorf("POST answer = %+v, want the chosen folder %q", saved, target)
	}
}

func TestHandleAPILibraryDirectoryRejectsAnInvalidFolder(t *testing.T) {
	useTemporaryGUISettings(t)

	file := filepath.Join(t.TempDir(), "Numbers.pkg")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatalf("cannot write the test file: %v", err)
	}

	body := strings.NewReader(`{"path":"` + strings.ReplaceAll(file, `\`, `\\`) + `"}`)
	recorder := httptest.NewRecorder()
	handleAPILibraryDirectory(recorder, httptest.NewRequest(http.MethodPost, "/api/library/directory", body))

	if recorder.Code != http.StatusBadRequest {
		t.Errorf("status = %d for a file, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestUTF16LEEncodesPowerShellScripts(t *testing.T) {
	encoded := utf16LE("Hi")

	want := []byte{'H', 0, 'i', 0}
	if len(encoded) != len(want) {
		t.Fatalf("utf16LE(\"Hi\") = %v, want %v", encoded, want)
	}

	for index := range want {
		if encoded[index] != want[index] {
			t.Fatalf("utf16LE(\"Hi\") = %v, want %v", encoded, want)
		}
	}
}
