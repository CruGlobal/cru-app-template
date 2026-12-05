package opstest

import (
	"bytes"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestNoErrorReportSettingsInRepo pins where error reports go and with what
// token: only the environment says. The app's Terraform sets
// ROLLBAR_ENDPOINT and the token at run time, so no file may name the
// endpoint's host or give a token a value. The needles are split so this
// file does not match itself.
func TestNoErrorReportSettingsInRepo(t *testing.T) {
	hosts := []string{"flightdeck" + ".cru.org", "api" + ".rollbar.com"}
	token := regexp.MustCompile(`ROLLBAR_(ACCESS|CLIENT)_TOKEN\s*[=:]\s*["']?[A-Za-z0-9]`)
	repo, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	files := repo.FS()
	err = fs.WalkDir(files, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.IsDir() && d.Name() == ".git":
			return fs.SkipDir
		case d.IsDir():
			return nil
		// Each developer's own settings: git-ignored, never committed.
		case rel == ".env.development":
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
			return err
		}
		b, err := fs.ReadFile(files, rel)
		if err != nil {
			return err
		}
		// A built binary (./server) holds the SDK's own default endpoint;
		// only text files are the repo's own words.
		if bytes.IndexByte(b, 0) >= 0 {
			return nil
		}
		text := string(b)
		for _, host := range hosts {
			if strings.Contains(text, host) {
				t.Errorf("%s names %s; the endpoint comes only from ROLLBAR_ENDPOINT", rel, host)
			}
		}
		if m := token.FindString(text); m != "" {
			t.Errorf("%s gives a Rollbar token a value (%q); tokens come only from the environment", rel, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestOnlyErrreportImportsRollbar pins the lint rule that keeps the Rollbar
// SDK inside internal/errreport, where it is set up to fail closed.
func TestOnlyErrreportImportsRollbar(t *testing.T) {
	config := read(t, ".golangci.yml")
	for _, want := range []string{
		"\n    - depguard\n",
		`"!**/internal/errreport/*.go"`,
		"- pkg: github.com/rollbar/rollbar-go\n",
	} {
		if !strings.Contains(config, want) {
			t.Errorf(".golangci.yml must hold %q", strings.TrimSpace(want))
		}
	}
}
