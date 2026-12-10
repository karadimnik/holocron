package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// AGENTS.md rule 6: no em dash in any text, so none in a page, a script or a style sheet the browser gets.
func TestStaticAssetsHaveNoEmDash(t *testing.T) {
	forms := []string{"\u2014", "&mdash;", "&#8212;", "&#x2014;", `\u2014`}
	err := fs.WalkDir(staticFiles, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := staticFiles.ReadFile(path)
		if err != nil {
			return err
		}
		lower := strings.ToLower(string(b))
		for _, form := range forms {
			if n := strings.Count(lower, strings.ToLower(form)); n > 0 {
				t.Errorf("%s holds %q %d time(s); use a plain -", path, form, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A camera's second line ("No footage since ...", "relay · 3 min ago · 6.4 GB") wraps rather than being cut
// with an ellipsis, in the table and in the phone's compact rows; the System panel's descriptions keep no
// paragraph margin on top of the form's grid gap.
func TestCameraLinesWrapAndSystemPanelSpacing(t *testing.T) {
	b, err := staticFiles.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, sel := range []string{`.err`, `.crow .sb`} {
		rule := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(sel) + `\{([^}]*)\}`).FindStringSubmatch(css)
		if rule == nil {
			t.Errorf("style.css has no rule %s", sel)
			continue
		}
		for _, clip := range []string{"ellipsis", "nowrap", "overflow:hidden", "max-width"} {
			if strings.Contains(rule[1], clip) {
				t.Errorf("%s holds %s: the line is cut instead of wrapped", sel, clip)
			}
		}
	}
	if !strings.Contains(css, "\n#aSystemPanel .form>p{margin:0}\n") {
		t.Error("style.css lost the rule that removes the paragraph margin in Admin > System")
	}
}

// R25: the camera login's note carries the "Restart needed ... run: holocron restart --detach"
// paragraph under the store lines, so it is announced (a status live region) and keeps its lines.
func TestCameraLoginNoteIsALiveRegionThatKeepsItsLines(t *testing.T) {
	js, err := staticFiles.ReadFile("static/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `<span class="formnote" id="aCamNote" role="status"></span>`) {
		t.Error("admin.js: the camera login note is not a role=status live region")
	}
	css, err := staticFiles.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), "\n#aCamNote{white-space:pre-line}\n") {
		t.Error("style.css: the camera login note runs its lines together")
	}
}

// The Settings screen's scan: its three actions call the three routes with no address of the page's
// own, a write waits for unsaved camera edits, and the panel is gone on a view-only address.
func TestDiscoverPanelActions(t *testing.T) {
	js, err := staticFiles.ReadFile("static/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`sendJSON("POST", "api/admin/discover", {})`,
		`writeDiscovered("api/admin/discover/fix", { camera: button.dataset.fix })`,
		`writeDiscovered("api/admin/discover/macs", {})`,
		`if (button.dataset.add !== undefined) addDiscovered(`,
		`if (viewOnly || discBusy || camerasDirty()) return;`,
		"cannot learn a camera's stream name or login",
	} {
		if !strings.Contains(string(js), want) {
			t.Errorf("admin.js lost %q", want)
		}
	}
	app, _ := staticFiles.ReadFile("static/app.js")
	for _, want := range []string{`el("discoverPanel").classList.toggle("hide", viewOnly)`, `delete row.mac`} {
		if !strings.Contains(string(app), want) {
			t.Errorf("app.js lost %q", want)
		}
	}
	if !strings.Contains(string(js), "cannot learn a camera's stream name or login") {
		t.Error("the page no longer says what the scan cannot learn")
	}
}
