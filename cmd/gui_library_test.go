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

func TestParseLibraryFileNameReadsTheNamingScheme(t *testing.T) {
	tests := []struct {
		name        string
		fileName    string
		displayName string
		version     string
		minimumOS   string
		platform    string
		account     string
	}{
		{
			name:        "ipa without account",
			fileName:    "Pinterest_14.39_iOS16.0.ipa",
			displayName: "Pinterest",
			version:     "14.39",
			minimumOS:   "16.0",
			platform:    "iOS",
		},
		{
			name:        "ipa with account",
			fileName:    "Board Kings_2.3.1_iOS14.0_spdx15.ipa",
			displayName: "Board Kings",
			version:     "2.3.1",
			minimumOS:   "14.0",
			platform:    "iOS",
			account:     "spdx15",
		},
		{
			name:        "macos package",
			fileName:    "Xcode_15.0_macOS13.0_spdx15.pkg",
			displayName: "Xcode",
			version:     "15.0",
			minimumOS:   "13.0",
			platform:    "macOS",
			account:     "spdx15",
		},
		{
			name:        "plain store name",
			fileName:    "com.example.app.ipa",
			displayName: "com.example.app",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			displayName, version, minimumOS, platform, account := parseLibraryFileName(test.fileName)

			if displayName != test.displayName {
				t.Fatalf("display name = %q, want %q", displayName, test.displayName)
			}

			if version != test.version {
				t.Fatalf("version = %q, want %q", version, test.version)
			}

			if minimumOS != test.minimumOS {
				t.Fatalf("minimum OS = %q, want %q", minimumOS, test.minimumOS)
			}

			if platform != test.platform {
				t.Fatalf("platform = %q, want %q", platform, test.platform)
			}

			if account != test.account {
				t.Fatalf("account = %q, want %q", account, test.account)
			}
		})
	}
}

func TestSortLibraryItems(t *testing.T) {
	items := []libraryItem{
		{FileName: "b.ipa", DisplayName: "Bravo", SizeBytes: 300, ModifiedAt: 2},
		{FileName: "c.ipa", DisplayName: "Alpha", SizeBytes: 100, ModifiedAt: 3},
		{FileName: "a.ipa", DisplayName: "Charlie", SizeBytes: 200, ModifiedAt: 1},
	}

	order := func(list []libraryItem) []string {
		names := make([]string, 0, len(list))
		for _, item := range list {
			names = append(names, item.DisplayName)
		}

		return names
	}

	cases := []struct {
		sortBy string
		order  string
		want   []string
	}{
		{sortBy: "name", order: "asc", want: []string{"Alpha", "Bravo", "Charlie"}},
		{sortBy: "name", order: "desc", want: []string{"Charlie", "Bravo", "Alpha"}},
		{sortBy: "size", order: "asc", want: []string{"Alpha", "Charlie", "Bravo"}},
		{sortBy: "size", order: "desc", want: []string{"Bravo", "Charlie", "Alpha"}},
		{sortBy: "date", order: "asc", want: []string{"Charlie", "Bravo", "Alpha"}},
		{sortBy: "date", want: []string{"Alpha", "Bravo", "Charlie"}},
		{sortBy: "", order: "asc", want: []string{"Charlie", "Bravo", "Alpha"}},
		// The account is a filter now; an old link or a saved preference that
		// still asks for it must fall back to the date instead of failing.
		{sortBy: "account", order: "asc", want: []string{"Charlie", "Bravo", "Alpha"}},
	}

	for _, test := range cases {
		list := append([]libraryItem(nil), items...)
		sortLibraryItems(list, test.sortBy, test.order)

		got := order(list)
		for i := range test.want {
			if got[i] != test.want[i] {
				t.Fatalf("sort by %q %q = %v, want %v", test.sortBy, test.order, got, test.want)
			}
		}
	}
}

func TestResolveLibraryPackagePathRejectsTraversal(t *testing.T) {
	directory := t.TempDir()

	accepted := []string{"Game_1.0_iOS16.0.ipa", "Board Kings_2.3.1_iOS14.0_john.ipa"}
	for _, fileName := range accepted {
		path, err := resolveLibraryPackagePath(directory, fileName)
		if err != nil {
			t.Fatalf("resolveLibraryPackagePath(%q) returned an error: %v", fileName, err)
		}

		if got, want := path, filepath.Join(directory, fileName); got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
	}

	rejected := []string{"", "   ", "../secret.ipa", "sub/../x.ipa", "/etc/passwd", `sub\x.ipa`, "..", "."}
	for _, fileName := range rejected {
		if _, err := resolveLibraryPackagePath(directory, fileName); err == nil {
			t.Fatalf("resolveLibraryPackagePath(%q) accepted an unsafe name", fileName)
		}
	}
}

func TestListLibraryItemsReadsArchiveMetadata(t *testing.T) {
	directory := t.TempDir()

	ipaPath := filepath.Join(directory, "Pinterest_14.39_iOS16.0_spdx15.ipa")
	writeTestIPA(t, ipaPath)

	// A download in progress, a hidden file and an unrelated file must all be
	// invisible in the library.
	inProgress := filepath.Join(directory, "Big Game_1.0_iOS16.0.ipa.tmp")
	if err := os.WriteFile(inProgress, []byte("partial"), 0o600); err != nil {
		t.Fatalf("failed to create a partial download: %v", err)
	}

	if err := os.WriteFile(filepath.Join(directory, ".hidden.ipa"), []byte("x"), 0o600); err != nil {
		t.Fatalf("failed to create a hidden file: %v", err)
	}

	if err := os.WriteFile(filepath.Join(directory, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatalf("failed to create an unrelated file: %v", err)
	}

	items, err := listLibraryItems(directory)
	if err != nil {
		t.Fatalf("listLibraryItems returned an error: %v", err)
	}

	if len(items) != 1 {
		t.Fatalf("library items = %d, want 1", len(items))
	}

	item := items[0]
	if item.FileName != "Pinterest_14.39_iOS16.0_spdx15.ipa" {
		t.Fatalf("fileName = %q", item.FileName)
	}

	if item.DisplayName != "Pinterest" {
		t.Fatalf("display name = %q, want %q", item.DisplayName, "Pinterest")
	}

	if item.Version != "14.39" {
		t.Fatalf("version = %q, want %q", item.Version, "14.39")
	}

	if item.MinimumOSVersion != "16.0" {
		t.Fatalf("minimum OS = %q, want %q", item.MinimumOSVersion, "16.0")
	}

	if item.Platform != "iOS" {
		t.Fatalf("platform = %q, want %q", item.Platform, "iOS")
	}

	if item.Account != "spdx15" {
		t.Fatalf("account = %q, want %q", item.Account, "spdx15")
	}

	if item.MetadataSource != "archive" {
		t.Fatalf("metadata source = %q, want %q", item.MetadataSource, "archive")
	}

	if item.Extension != ".ipa" {
		t.Fatalf("extension = %q", item.Extension)
	}

	if item.SizeBytes <= 0 {
		t.Fatalf("size = %d, want the real file size", item.SizeBytes)
	}

	if item.ModifiedAt <= 0 {
		t.Fatalf("modified = %d, want the real modification time", item.ModifiedAt)
	}
}

func TestListLibraryItemsFallsBackToTheFileName(t *testing.T) {
	directory := t.TempDir()

	if err := os.WriteFile(filepath.Join(directory, "Board Kings_2.3.1_iOS14.0_john.ipa"), []byte("not a zip"), 0o600); err != nil {
		t.Fatalf("failed to create the package: %v", err)
	}

	items, err := listLibraryItems(directory)
	if err != nil {
		t.Fatalf("listLibraryItems returned an error: %v", err)
	}

	if len(items) != 1 {
		t.Fatalf("library items = %d, want 1", len(items))
	}

	item := items[0]
	if item.DisplayName != "Board Kings" || item.Version != "2.3.1" || item.Account != "john" {
		t.Fatalf("parsed item = %+v", item)
	}

	if item.MetadataSource != "filename" {
		t.Fatalf("metadata source = %q, want %q", item.MetadataSource, "filename")
	}
}

func TestListLibraryItemsMissingDirectoryIsEmpty(t *testing.T) {
	items, err := listLibraryItems(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("listLibraryItems returned an error: %v", err)
	}

	if len(items) != 0 {
		t.Fatalf("library items = %d, want an empty list", len(items))
	}
}

func TestLibraryMetadataCacheFollowsTheFile(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "Pinterest_14.39_iOS16.0.ipa")
	writeTestIPA(t, path)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("failed to stat the package: %v", err)
	}

	first := libraryItemFor(directory, filepath.Base(path), info)
	if first.MetadataSource != "archive" {
		t.Fatalf("metadata source = %q, want %q", first.MetadataSource, "archive")
	}

	second := libraryItemFor(directory, filepath.Base(path), info)
	if second.DisplayName != first.DisplayName || second.SizeBytes != first.SizeBytes {
		t.Fatalf("cached item = %+v, want %+v", second, first)
	}

	// Replacing the file invalidates the cached metadata: the archive now lacks
	// an Info.plist, so the name can only come from the file name.
	if err := os.WriteFile(path, []byte("replaced"), 0o600); err != nil {
		t.Fatalf("failed to replace the package: %v", err)
	}

	replacedInfo, err := os.Stat(path)
	if err != nil {
		t.Fatalf("failed to stat the replaced package: %v", err)
	}

	third := libraryItemFor(directory, filepath.Base(path), replacedInfo)
	if third.MetadataSource != "filename" {
		t.Fatalf("metadata source = %q, want the cache to be invalidated", third.MetadataSource)
	}
}

// The library tab must not tell "nothing downloaded yet" when the folder cannot
// be created at all: on macOS a protected or read-only location looks exactly
// like that, and the reason has to reach the user.
func TestRespondLibraryReportsAFolderItCannotCreate(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "apps")

	if err := os.WriteFile(blocked, []byte("a file, not a folder"), 0o644); err != nil {
		t.Fatalf("failed to prepare the blocking file: %v", err)
	}

	recorder := httptest.NewRecorder()
	respondLibrary(recorder, httptest.NewRequest(http.MethodGet, "/api/library", nil), blocked)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}

	var body struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}

	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode the answer: %v", err)
	}

	if body.Success {
		t.Fatal("the answer must not claim success")
	}

	if !strings.Contains(body.Message, "failed to read the download folder") {
		t.Fatalf("message = %q, want the folder to be named as the reason", body.Message)
	}
}

// A folder that does not exist yet is created and read as empty, so the first
// launch after a fresh download folder still shows the library tab normally.
func TestRespondLibraryCreatesTheMissingFolder(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "apps")

	recorder := httptest.NewRecorder()
	respondLibrary(recorder, httptest.NewRequest(http.MethodGet, "/api/library?sort=date&order=desc", nil), directory)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	if _, err := os.Stat(directory); err != nil {
		t.Fatalf("the folder was not created: %v", err)
	}

	var body struct {
		Success   bool          `json:"success"`
		Directory string        `json:"directory"`
		Items     []libraryItem `json:"items"`
	}

	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode the answer: %v", err)
	}

	if !body.Success || body.Directory != directory || len(body.Items) != 0 {
		t.Fatalf("answer = %+v, want an empty library in %q", body, directory)
	}
}
