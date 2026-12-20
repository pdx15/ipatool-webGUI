package cmd

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"howett.net/plist"
)

// Local library
//
// The download folder is the library: every package ipatool saved there can be
// listed, sorted and installed again without going through the App Store. The
// list is served by /api/library, the one-click install by /api/library/install
// and the file removal by /api/library/delete.
//
// Reading the display name and the version out of a package means opening its
// archive, which is cheap for the Info.plist of an .ipa (only the zip directory
// and one small entry are read) but should not happen on every poll, so the
// parsed metadata is cached per file until its size or modification time change.

const (
	// libraryCacheLimit bounds the metadata cache: a library of a few thousand
	// packages still leaves the entries to be re-read instead of growing forever.
	libraryCacheLimit = 500
	// storeMetadataPlistName is the file ipatool writes into every downloaded
	// .ipa; it carries the Apple ID the package was bought with.
	storeMetadataPlistName = "iTunesMetadata.plist"
	// libraryBatchInstallLimit bounds one "install everything" request.
	libraryBatchInstallLimit = 500
)

// libraryItem is one package the user can install in a single click.
type libraryItem struct {
	FileName         string `json:"fileName"`
	DisplayName      string `json:"displayName"`
	Version          string `json:"version,omitempty"`
	MinimumOSVersion string `json:"minimumOSVersion,omitempty"`
	Platform         string `json:"platform,omitempty"`
	Account          string `json:"account,omitempty"`
	AccountSource    string `json:"accountSource,omitempty"`
	Extension        string `json:"extension"`
	SizeBytes        int64  `json:"sizeBytes"`
	ModifiedAt       int64  `json:"modifiedAt"`
	// MetadataSource is "archive" when the name and the version came from the
	// package itself and "filename" when only the file name could be parsed.
	MetadataSource string `json:"metadataSource"`
	BundleID       string `json:"bundleId,omitempty"`
}

type libraryCacheEntry struct {
	size     int64
	modified int64
	item     libraryItem
}

type libraryMetadataCache struct {
	mu      sync.Mutex
	entries map[string]libraryCacheEntry
}

var libraryCache = &libraryMetadataCache{entries: make(map[string]libraryCacheEntry)}

// libraryDirectory is the folder the GUI downloads into; it doubles as the
// library the user installs from. It is the folder chosen in the interface and
// falls back to the "apps" folder next to the executable.
func libraryDirectory() string {
	if directory := configuredLibraryDirectory(); directory != "" {
		return directory
	}

	return defaultLibraryDirectory()
}

// listLibraryItems scans the download folder for packages. Files that are still
// being downloaded (ipatool writes "<name>.tmp" and renames on completion) and
// hidden files are skipped.
func listLibraryItems(directory string) ([]libraryItem, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		if os.IsNotExist(err) {
			return []libraryItem{}, nil
		}

		return nil, err
	}

	items := make([]libraryItem, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}

		extension := strings.ToLower(filepath.Ext(name))
		if extension != ".ipa" && extension != ".pkg" {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		items = append(items, libraryItemFor(directory, name, info))
	}

	return items, nil
}

// libraryItemFor returns the library entry of a single package, reusing the
// cached metadata while the file is unchanged.
func libraryItemFor(directory, name string, info os.FileInfo) libraryItem {
	path := filepath.Join(directory, name)
	size := info.Size()
	modified := info.ModTime().Unix()

	item := libraryItem{
		FileName:       name,
		Extension:      strings.ToLower(filepath.Ext(name)),
		SizeBytes:      size,
		ModifiedAt:     modified,
		MetadataSource: "filename",
	}

	libraryCache.mu.Lock()
	cached, ok := libraryCache.entries[path]

	libraryCache.mu.Unlock()

	if ok && cached.size == size && cached.modified == modified {
		return cached.item
	}

	item.DisplayName, item.Version, item.MinimumOSVersion, item.Platform, item.Account = parseLibraryFileName(name)
	item.MetadataSource = "filename"
	item.AccountSource = "filename"

	if metadata, err := readLibraryPackageMetadata(path, item.Extension); err == nil {
		if metadata.DisplayName != "" {
			item.DisplayName = metadata.DisplayName
		}

		if metadata.Version != "" {
			item.Version = metadata.Version
		}

		if metadata.MinimumOSVersion != "" {
			item.MinimumOSVersion = metadata.MinimumOSVersion
		}

		if metadata.PlatformName != "" {
			item.Platform = metadata.PlatformName
		}

		if metadata.BundleID != "" {
			item.BundleID = metadata.BundleID
		}

		// iTunesMetadata.plist names the Apple ID the package was bought with,
		// so it survives a renamed file. A package without it falls back to the
		// account suffix of the file name, which is only a guess.
		if metadata.Account != "" {
			item.Account = metadata.Account
			item.AccountSource = "package"
		}

		item.MetadataSource = "archive"
	}

	if item.Account == "" {
		item.AccountSource = ""
	}

	if item.DisplayName == "" {
		item.DisplayName = strings.TrimSuffix(name, filepath.Ext(name))
	}

	libraryCache.mu.Lock()
	if len(libraryCache.entries) >= libraryCacheLimit {
		libraryCache.entries = make(map[string]libraryCacheEntry, libraryCacheLimit)
	}

	libraryCache.entries[path] = libraryCacheEntry{size: size, modified: modified, item: item}

	libraryCache.mu.Unlock()

	return item
}

// libraryPackageMetadata is what the library can learn from a package file.
type libraryPackageMetadata struct {
	ipaFilenameMetadata
	// Account is the Apple ID that bought the package, taken from the
	// iTunesMetadata.plist ipatool writes into every .ipa.
	Account  string
	BundleID string
}

// readLibraryPackageMetadata reads the descriptive metadata of a package. An
// .ipa is opened once for both its Info.plist and its iTunesMetadata.plist, so
// listing a folder of large packages stays cheap.
func readLibraryPackageMetadata(path, extension string) (libraryPackageMetadata, error) {
	if extension == ".pkg" {
		metadata, err := readMacOSPackageFilenameMetadata(path)
		if err != nil {
			return libraryPackageMetadata{}, err
		}

		return libraryPackageMetadata{ipaFilenameMetadata: metadata}, nil
	}

	reader, err := zip.OpenReader(path)
	if err != nil {
		return libraryPackageMetadata{}, fmt.Errorf("failed to open package: %w", err)
	}
	defer reader.Close()

	var metadata libraryPackageMetadata
	infoFound := false

	for _, file := range reader.File {
		isInfoPlist := isMainAppInfoPlistPath(file.Name)
		isStoreMetadata := file.Name == storeMetadataPlistName
		if !isInfoPlist && !isStoreMetadata {
			continue
		}

		data, err := readZipEntry(file)
		if err != nil {
			if isInfoPlist {
				return libraryPackageMetadata{}, err
			}

			continue
		}

		values := map[string]interface{}{}
		if _, err := plist.Unmarshal(data, &values); err != nil {
			if isInfoPlist {
				return libraryPackageMetadata{}, fmt.Errorf("failed to parse IPA Info.plist: %w", err)
			}

			continue
		}

		if isInfoPlist {
			displayName := plistString(values["CFBundleDisplayName"])
			if displayName == "" {
				displayName = plistString(values["CFBundleName"])
			}

			metadata.DisplayName = displayName
			metadata.Version = plistString(values["CFBundleShortVersionString"])
			metadata.MinimumOSVersion = plistString(values["MinimumOSVersion"])
			metadata.PlatformName = plistPlatformName(values["CFBundleSupportedPlatforms"])
			metadata.BundleID = plistString(values["CFBundleIdentifier"])
			infoFound = true

			continue
		}

		// ipatool stores the buying Apple ID as "apple-id" and "userName".
		metadata.Account = plistString(values["apple-id"])
		if metadata.Account == "" {
			metadata.Account = plistString(values["userName"])
		}

		if bundleID := plistString(values["softwareVersionBundleId"]); bundleID != "" && metadata.BundleID == "" {
			metadata.BundleID = bundleID
		}
	}

	if !infoFound && metadata.Account == "" {
		return libraryPackageMetadata{}, errors.New("package does not contain a usable Info.plist")
	}

	return metadata, nil
}

// readZipEntry reads one file of the archive, ignoring absurdly large entries.
func readZipEntry(file *zip.File) ([]byte, error) {
	const maxEntrySize = 4 << 20

	source, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open archive entry: %w", err)
	}
	defer source.Close()

	data, err := io.ReadAll(io.LimitReader(source, maxEntrySize))
	if err != nil {
		return nil, fmt.Errorf("failed to read archive entry: %w", err)
	}

	return data, nil
}

// parseLibraryFileName reads what it can from a name produced by
// formatPackageFilename: "<name>_<version>_<platform><minOS>_<account>.ipa".
func parseLibraryFileName(name string) (displayName, version, minimumOS, platform, account string) {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	parts := strings.Split(base, "_")
	if len(parts) == 0 {
		return "", "", "", "", ""
	}

	displayName = strings.TrimSpace(parts[0])
	if len(parts) > 1 {
		version = strings.TrimSpace(parts[1])
	}

	if len(parts) > 2 {
		value := strings.TrimSpace(parts[2])
		for _, prefix := range []string{"iOS", "macOS", "tvOS", "visionOS", "watchOS", "iPadOS"} {
			if strings.HasPrefix(value, prefix) {
				platform = prefix
				minimumOS = strings.TrimPrefix(value, prefix)

				break
			}
		}

		if platform == "" {
			minimumOS = value
		}
	}

	if len(parts) > 3 {
		account = strings.TrimSpace(parts[len(parts)-1])
	}

	return displayName, version, minimumOS, platform, account
}

// sortLibraryItems orders the list in place. Unknown criteria fall back to the
// modification date, which is what a fresh download changes.
func sortLibraryItems(items []libraryItem, sortBy, order string) {
	descending := !strings.EqualFold(strings.TrimSpace(order), "asc")

	less := func(a, b libraryItem) bool {
		switch strings.ToLower(strings.TrimSpace(sortBy)) {
		case "name":
			return strings.ToLower(a.DisplayName) < strings.ToLower(b.DisplayName)
		case "size":
			if a.SizeBytes != b.SizeBytes {
				return a.SizeBytes < b.SizeBytes
			}

			return a.FileName < b.FileName
		case "version":
			return a.Version < b.Version
		case "date":
			return a.ModifiedAt < b.ModifiedAt
		default:
			return a.ModifiedAt < b.ModifiedAt
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		if descending {
			return less(items[j], items[i])
		}

		return less(items[i], items[j])
	})
}

// handleAPILibrary lists the packages of the download folder.
func handleAPILibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	respondLibrary(w, r, libraryDirectory())
}

// respondLibrary answers with the packages of the given folder. A folder that
// cannot be created or read is reported as an error instead of looking like an
// empty library: on macOS a protected folder (Desktop, Documents, Downloads) or
// a read-only location must not show up as "there are no .ipa files yet".
func respondLibrary(w http.ResponseWriter, r *http.Request, directory string) {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to read the download folder: %v", err))
		return
	}

	items, err := listLibraryItems(directory)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to read the download folder: %v", err))
		return
	}

	query := r.URL.Query()
	sortLibraryItems(items, query.Get("sort"), query.Get("order"))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"directory": directory,
		"sort":      query.Get("sort"),
		"order":     query.Get("order"),
		"items":     items,
	})
}

// libraryInstallRequest is the payload of a one-click install from the library.
type libraryInstallRequest struct {
	FileName   string `json:"fileName"`
	UDID       string `json:"udid"`
	DeviceName string `json:"deviceName"`
	Network    bool   `json:"network"`
}

// handleAPILibraryInstall installs a package that is already in the download
// folder, so the browser does not have to upload gigabytes it just downloaded.
func handleAPILibraryInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req libraryInstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	udid := strings.TrimSpace(req.UDID)
	if udid == "" {
		jsonError(w, http.StatusBadRequest, "device UDID is required")
		return
	}

	path, err := libraryPackagePath(req.FileName)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	if strings.ToLower(filepath.Ext(path)) != ".ipa" {
		jsonError(w, http.StatusBadRequest, "only .ipa files can be installed")
		return
	}

	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		jsonError(w, http.StatusNotFound, "package not found in the download folder")
		return
	}

	installer := findInstallTool()
	// An Apple TV that Xcode controls is installed by devicectl, so the library
	// works on a Mac without libimobiledevice too.
	coreDevice := isCoreDeviceUDID(udid)
	if installer == "" && !coreDevice {
		jsonError(w, http.StatusServiceUnavailable,
			"ideviceinstaller is not installed. Install libimobiledevice (e.g. on macOS: brew install libimobiledevice, on Windows: iDevice Suite / libimobiledevice Windows build) and reconnect the device.")
		return
	}

	job := &installJob{
		ID:         uniqueID("install_"),
		UDID:       udid,
		DeviceName: strings.TrimSpace(req.DeviceName),
		Network:    req.Network || coreDevice,
		FileName:   filepath.Base(path),
		FilePath:   path,
		// The package belongs to the library, so a successful install must not
		// delete it the way an uploaded temporary file is deleted.
		KeepFile:   true,
		CoreDevice: coreDevice,
		Status:     "queued",
		CreatedAt:  time.Now().Unix(),
	}
	installJobs.add(job)
	enqueueInstall(job, installer, udid, req.Network || coreDevice)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":       true,
		"jobId":         job.ID,
		"queuePosition": installQueuePosition(job.ID),
	})
}

// libraryBatchInstallRequest queues several library packages for one device.
type libraryBatchInstallRequest struct {
	FileNames  []string `json:"fileNames"`
	UDID       string   `json:"udid"`
	DeviceName string   `json:"deviceName"`
	Network    bool     `json:"network"`
}

// handleAPILibraryInstallBatch installs a selection of library packages, one
// after another, through the per-device install queue.
func handleAPILibraryInstallBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req libraryBatchInstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	udid := strings.TrimSpace(req.UDID)
	if udid == "" {
		jsonError(w, http.StatusBadRequest, "device UDID is required")
		return
	}

	if len(req.FileNames) == 0 {
		jsonError(w, http.StatusBadRequest, "at least one package is required")
		return
	}

	if len(req.FileNames) > libraryBatchInstallLimit {
		jsonError(w, http.StatusBadRequest,
			fmt.Sprintf("at most %d packages can be installed at once", libraryBatchInstallLimit))
		return
	}

	installer := findInstallTool()
	// Same rule as a single install: devicectl replaces ideviceinstaller for a
	// set-top box Xcode controls.
	coreDevice := isCoreDeviceUDID(udid)
	if installer == "" && !coreDevice {
		jsonError(w, http.StatusServiceUnavailable,
			"ideviceinstaller is not installed. Install libimobiledevice (e.g. on macOS: brew install libimobiledevice, on Windows: iDevice Suite / libimobiledevice Windows build) and reconnect the device.")
		return
	}

	queued := make([]map[string]interface{}, 0, len(req.FileNames))
	skipped := make([]map[string]interface{}, 0)

	for _, rawName := range req.FileNames {
		path, err := libraryPackagePath(rawName)
		if err != nil {
			skipped = append(skipped, map[string]interface{}{"fileName": rawName, "message": err.Error()})

			continue
		}

		if strings.ToLower(filepath.Ext(path)) != ".ipa" {
			skipped = append(skipped, map[string]interface{}{"fileName": rawName, "message": "only .ipa files can be installed"})

			continue
		}

		if info, err := os.Stat(path); err != nil || info.IsDir() {
			skipped = append(skipped, map[string]interface{}{"fileName": rawName, "message": "package not found in the download folder"})

			continue
		}

		job := &installJob{
			ID:         uniqueID("install_"),
			UDID:       udid,
			DeviceName: strings.TrimSpace(req.DeviceName),
			Network:    req.Network || coreDevice,
			FileName:   filepath.Base(path),
			FilePath:   path,
			KeepFile:   true,
			CoreDevice: coreDevice,
			Status:     "queued",
			CreatedAt:  time.Now().Unix(),
		}
		installJobs.add(job)
		enqueueInstall(job, installer, udid, req.Network || coreDevice)

		queued = append(queued, map[string]interface{}{
			"fileName":      filepath.Base(path),
			"jobId":         job.ID,
			"queuePosition": installQueuePosition(job.ID),
		})
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"jobs":    queued,
		"skipped": skipped,
		"count":   len(queued),
	})
}

// handleAPILibraryDelete removes a package from the download folder.
func handleAPILibraryDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		FileName string `json:"fileName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	path, err := libraryPackagePath(req.FileName)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			jsonError(w, http.StatusNotFound, "package not found in the download folder")
			return
		}

		jsonError(w, http.StatusInternalServerError, fmt.Sprintf("failed to delete the package: %v", err))
		return
	}

	libraryCache.mu.Lock()
	delete(libraryCache.entries, path)
	libraryCache.mu.Unlock()

	jsonResponse(w, http.StatusOK, map[string]interface{}{"success": true})
}

// libraryPackagePath turns a file name from the library list into a path inside
// the download folder.
func libraryPackagePath(fileName string) (string, error) {
	return resolveLibraryPackagePath(libraryDirectory(), fileName)
}

// resolveLibraryPackagePath joins a file name to a directory. Anything that could
// escape the directory is rejected.
func resolveLibraryPackagePath(directory, fileName string) (string, error) {
	name := strings.TrimSpace(fileName)
	if name == "" {
		return "", fmt.Errorf("fileName is required")
	}

	if name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", fmt.Errorf("invalid file name")
	}

	return filepath.Join(directory, name), nil
}
