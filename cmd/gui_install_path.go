package cmd

import (
	"io"
	"os"
	"path/filepath"
)

// ideviceinstaller on Windows cannot open a package whose name has non-ASCII
// characters: the tool is a MinGW program, so the path reaches it in the system
// code page, while libzip (which the tool uses to read the .ipa before sending
// it) always treats the path as UTF-8. The conversion to a Windows path fails
// and the install stops with
//
//	ERROR: zip_open: C:\...\Приложение_1.0.ipa: 18
//
// 18 is libzip's ZIP_ER_INVAL, not "file missing" (9) or "no permission" (11).
//
// The upload flow never meets this: it stores whatever the user picks as
// install-<random>.ipa. A package that comes from the library keeps the app's
// name, and App Store names are often Russian. So a library install borrows the
// same trick and hands the tool an ASCII-named copy in the temp directory.
//
// The copy is a hard link when the volumes allow it, which costs nothing even
// for a multi-gigabyte package; a full copy is the fallback.
const installTempDirName = "ipatool-gui-installs"

// installTempDir is where both the upload flow and the library installs put
// their temporary packages.
func installTempDir() string {
	return filepath.Join(os.TempDir(), installTempDirName)
}

// asciiName reports whether the path can be passed to the Windows tool as is.
func asciiName(path string) bool {
	for _, r := range path {
		if r > 127 {
			return false
		}
	}

	return true
}

// libraryInstallPath returns the path to give ideviceinstaller and a cleanup
// function for whatever it had to create. paths that the Windows tool can open
// as they are come back unchanged with a no-op cleanup.
//
// windows is a parameter rather than a runtime check so the behaviour can be
// tested on any host.
func libraryInstallPath(path string, windows bool) (string, func(), error) {
	noop := func() {}

	if !windows || asciiName(path) {
		return path, noop, nil
	}

	dir := installTempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return path, noop, err
	}

	// CreateTemp picks a free name; the file itself is only needed for the name,
	// because Link refuses to overwrite an existing file.
	temp, err := os.CreateTemp(dir, "library-*.ipa")
	if err != nil {
		return path, noop, err
	}
	name := temp.Name()
	_ = temp.Close()
	_ = os.Remove(name)

	if err := os.Link(path, name); err != nil {
		// Another volume, a file system without hard links, or a package on a
		// network share: fall back to copying the bytes.
		if err := copyInstallPackage(path, name); err != nil {
			_ = os.Remove(name)

			return path, noop, err
		}
	}

	return name, func() { _ = os.Remove(name) }, nil
}

// copyInstallPackage copies src to a freshly created dst.
func copyInstallPackage(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()

		return err
	}

	return out.Close()
}
