package cmd

import (
	"bytes"
	"os"
	"path"
	"testing"
)

// TestDocsDemoAssetsMatchTheGUI keeps the GitHub Pages demo from drifting away
// from the interface again. The page in docs/ is the same GUI: its scripts and
// styles are copies, so they have to be byte-identical to the embedded assets.
// The demo-specific pieces live elsewhere (docs/demo-api.js substitutes the API,
// docs/assets/demo.css holds the banner, docs/index.html only rewrites the asset
// paths and adds the metadata), which is why those files are not compared here.
func TestDocsDemoAssetsMatchTheGUI(t *testing.T) {
	if _, err := os.Stat("../docs"); err != nil {
		t.Skip("docs demo is not part of this checkout")
	}

	shared := []string{
		"app.js",
		"style.css",
	}

	for _, name := range shared {
		want, err := embeddedAssets.ReadFile(path.Join("gui_assets", name))
		if err != nil {
			t.Fatalf("cannot read the embedded %s: %v", name, err)
		}

		got, err := os.ReadFile(path.Join("..", "docs", "assets", name))
		if err != nil {
			t.Fatalf("cannot read the demo copy of %s: %v", name, err)
		}

		if !bytes.Equal(want, got) {
			t.Errorf("docs/assets/%s is not the current GUI: copy cmd/gui_assets/%s over it so the demo shows the same interface", name, name)
		}
	}
}

// TestDocsDemoLocalesCoverTheGUI checks that every string the GUI can show also
// exists in the demo, so no demo tab ever falls back to raw keys. Extra keys are
// allowed: the demo banner has a few of its own.
func TestDocsDemoLocalesCoverTheGUI(t *testing.T) {
	if _, err := os.Stat("../docs"); err != nil {
		t.Skip("docs demo is not part of this checkout")
	}

	const embeddedDir = "gui_assets/locales"
	const demoDir = "docs/assets/locales"

	index := readLocaleIndex(t, embeddedAssets, "gui", embeddedDir)

	for _, code := range index.Languages {
		gui := readLocaleDocument(t, embeddedAssets, "gui", embeddedDir, code)

		demoDoc := readLocaleDocument(t, os.DirFS(".."), "docs", demoDir, code)

		missing := make([]string, 0, 4)
		for key := range gui.Strings {
			if _, ok := demoDoc.Strings[key]; !ok {
				missing = append(missing, key)
			}
		}
		if len(missing) > 0 {
			t.Errorf("docs/assets/locales/%s.json misses %d keys the GUI uses (first: %v); copy cmd/gui_assets/locales/%s.json over it", code, len(missing), missing[0], code)
		}
	}
}
