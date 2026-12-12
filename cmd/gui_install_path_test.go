package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePath creates a file with the given contents, failing the test otherwise.
func writePath(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// A package that already has an ASCII name goes to the tool untouched: nothing
// is copied and the clean-up has nothing to remove.
func TestLibraryInstallPathKeepsAnASCIIName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Pinterest_14.39_iOS16.0_spdx15.ipa")
	writePath(t, path, "ipa")

	got, cleanup, err := libraryInstallPath(path, true)
	if err != nil {
		t.Fatalf("libraryInstallPath: %v", err)
	}
	if got != path {
		t.Fatalf("path = %q, want the original %q", got, path)
	}

	cleanup()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cleanup removed the library file: %v", err)
	}
}

// A Russian app name is what stops ideviceinstaller on Windows, so the install
// runs from an ASCII-named copy while the library keeps its own file.
func TestLibraryInstallPathCopiesANonASCIIName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Приложение_3.0.6_iOS15.6_spdx15.ipa")
	writePath(t, path, "ipa-bytes")

	got, cleanup, err := libraryInstallPath(path, true)
	if err != nil {
		t.Fatalf("libraryInstallPath: %v", err)
	}
	if got == path {
		t.Fatal("expected a temporary copy, got the original path")
	}
	if base := filepath.Base(got); !asciiName(base) {
		t.Fatalf("temporary name %q still has non-ASCII characters", base)
	}
	if !strings.HasSuffix(got, ".ipa") {
		t.Fatalf("temporary name %q lost the .ipa suffix", got)
	}
	if dir := filepath.Dir(got); dir != installTempDir() {
		t.Fatalf("temporary file in %q, want %q", dir, installTempDir())
	}

	data, err := os.ReadFile(got)
	if err != nil {
		t.Fatalf("read copy: %v", err)
	}
	if string(data) != "ipa-bytes" {
		t.Fatalf("copy holds %q, want %q", data, "ipa-bytes")
	}

	cleanup()

	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatalf("cleanup kept the copy: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cleanup removed the library file: %v", err)
	}
}

// macOS and Linux tools read UTF-8 paths fine, so the package is installed from
// where it lies.
func TestLibraryInstallPathLeavesOtherSystemsAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Приложение_3.0.6_iOS15.6_spdx15.ipa")
	writePath(t, path, "ipa")

	got, cleanup, err := libraryInstallPath(path, false)
	if err != nil {
		t.Fatalf("libraryInstallPath: %v", err)
	}
	if got != path {
		t.Fatalf("path = %q, want the original %q", got, path)
	}

	cleanup()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cleanup removed the library file: %v", err)
	}
}

// A file that vanished from the library cannot be copied; the caller keeps the
// original path so the installer reports the real problem.
func TestLibraryInstallPathReportsAMissingPackage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Нет_1.0.ipa")

	got, cleanup, err := libraryInstallPath(path, true)
	if err == nil {
		t.Fatal("expected an error for a missing package")
	}
	if got != path {
		t.Fatalf("path = %q, want the original %q", got, path)
	}

	cleanup()
}
