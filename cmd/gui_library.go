package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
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
)

// libraryItem is one package the user can install in a single click.
type libraryItem struct {
	FileName         string `json:"fileName"`
	DisplayName      string `json:"displayName"`
	Version          string `json:"version,omitempty"`
	MinimumOSVersion string `json:"minimumOSVersion,omitempty"`
	Platform         string `json:"platform,omitempty"`
	Account          string `json:"account,omitempty"`
	Extension        string `json:"extension"`
	SizeBytes        int64  `json:"sizeBytes"`
	ModifiedAt       int64  `json:"modifiedAt"`
	// MetadataSource is "archive" when the name and the version came from the
	// package itself and "filename" when only the file name could be parsed.
	MetadataSource string `json:"metadataSource"`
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
// library the user installs from.
func libraryDirectory() string {
	return defaultDownloadDir()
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

	if metadata, err := readIPAFilenameMetadata(path); err == nil && item.Extension == ".ipa" {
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

		item.MetadataSource = "archive"
	} else if metadata, pkgErr := readMacOSPackageFilenameMetadata(path); pkgErr == nil && item.Extension == ".pkg" {
		if metadata.DisplayName != "" {
			item.DisplayName = metadata.DisplayName
		}

		if metadata.Version != "" {
			item.Version = metadata.Version
		}

		if metadata.MinimumOSVersion != "" {
			item.MinimumOSVersion = metadata.MinimumOSVersion
		}

		item.MetadataSource = "archive"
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

	directory := libraryDirectory()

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
	if installer == "" {
		jsonError(w, http.StatusServiceUnavailable,
			"ideviceinstaller is not installed. Install libimobiledevice (e.g. on macOS: brew install libimobiledevice, on Windows: iDevice Suite / libimobiledevice Windows build) and reconnect the device.")
		return
	}

	job := &installJob{
		ID:         fmt.Sprintf("install_%d", time.Now().UnixNano()),
		UDID:       udid,
		DeviceName: strings.TrimSpace(req.DeviceName),
		Network:    req.Network,
		FileName:   filepath.Base(path),
		FilePath:   path,
		// The package belongs to the library, so a successful install must not
		// delete it the way an uploaded temporary file is deleted.
		KeepFile:  true,
		Status:    "queued",
		CreatedAt: time.Now().Unix(),
	}
	installJobs.add(job)

	go executeInstallJob(job, installer, udid, req.Network)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"jobId":   job.ID,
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
