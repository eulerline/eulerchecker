package action_test

// Where the program comes from, at the edges: releases of this project that
// lack a file, and releases that send the download on.

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// A file this project's release does not have is not looked for on the platform
// the Pipeline runs on, and the check says which address had none.
//
// @verifies REQ-13
func TestWhatThisProjectDoesNotOfferIsNotTakenElsewhere(t *testing.T) {
	for lacking, asset := range map[string]string{"program": hostProgram(), "checksums": "checksums.txt"} {
		t.Run("REQ-13: A Stranger's release of the same name is never run - no "+lacking+" in this project's", func(t *testing.T) {
			c := proven(t)
			own := newProject(t)
			mark := filepath.Join(t.TempDir(), "ran")
			assets := standIn(records(mark))
			delete(assets, asset)
			own.releases["v"+version] = assets
			// The platform has both files, and they match.
			c.platform.releases["v"+version] = standIn(records(mark))
			c.env = own.env()

			o := c.run(synchronized)

			if asked := c.fromThePlatform(); len(asked) > 0 {
				t.Errorf("fetched from the Stranger's release: %q", asked)
			}
			if ran(mark) {
				t.Error("a program was run")
			}
			if o.passes || o.judged != "" {
				t.Errorf("want a failed check that judged nothing:\n%s", o.shown)
			}
			tried := plain("cannot be fetched from " + ownReleases + "v" + version + "/" + asset)
			for where, text := range map[string]string{"log": o.log, "summary": o.summary} {
				if !strings.Contains(plain(text), tried) {
					t.Errorf("the %s does not name the address it tried:\n%s", where, text)
				}
			}
		})
	}
}

// secured is a double of the releases that is reached over HTTPS, and the
// setting that has the run trust it.
func secured(t *testing.T, serve http.HandlerFunc) (*httptest.Server, string) {
	t.Helper()
	server := httptest.NewTLSServer(serve)
	t.Cleanup(server.Close)
	bundle := filepath.Join(t.TempDir(), "authority.pem")
	content := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(bundle, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return server, "CURL_CA_BUNDLE=" + bundle
}

// GitHub sends a download on to another host. The run follows, over HTTPS
// only: a program and its checksums that came in the clear match each other
// whoever changed them on the way.
func TestWhereADownloadFromHTTPSMayBeSent(t *testing.T) {
	for name, secure := range map[string]bool{"to another server over HTTPS": true, "to HTTP": false} {
		t.Run(name, func(t *testing.T) {
			c := proven(t)
			mark := filepath.Join(t.TempDir(), "ran")
			assets := offers(standIn(records(mark)))
			var sentOn, arrived atomic.Bool
			serve := func(w http.ResponseWriter, r *http.Request) {
				arrived.Store(true)
				assets(w, r)
			}
			var target *httptest.Server
			if secure {
				// Both doubles have the same certificate.
				target, _ = secured(t, serve)
			} else {
				target = elsewhere(t, serve)
			}
			releases, trusted := secured(t, func(w http.ResponseWriter, r *http.Request) {
				sentOn.Store(true)
				http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
			})
			c.env = []string{trusted, releasesVariable + "=" + releases.URL}

			o := c.run(synchronized)

			if !sentOn.Load() {
				t.Fatalf("the releases were not asked:\n%s", o.shown)
			}
			if arrived.Load() != secure {
				t.Errorf("the redirect was followed: %t, want %t", arrived.Load(), secure)
			}
			if ran(mark) != secure {
				t.Errorf("the program was run: %t, want %t:\n%s", ran(mark), secure, o.shown)
			}
		})
	}
}
