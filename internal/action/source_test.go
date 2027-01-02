package action_test

// REQ-13: where the program comes from does not depend on where the Pipeline
// runs. This project's own releases are a double too, at their public address,
// https://github.com/eulerline/eulerchecker/releases. The run is led to it as
// any run would be led through a proxy: https_proxy names a local server, and
// CURL_CA_BUNDLE the authority that server's certificate comes from. What a
// Stranger publishes is offered by the platform the Pipeline runs on, the
// double of platform_test.go, which has another address.

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	ownHost     = "github.com"
	ownReleases = "https://" + ownHost + releaseRoot
)

// project is this project's own releases, and the way out of the run that
// leads to them.
type project struct {
	server *httptest.Server
	bundle string // the authority to trust, as a file
	tls    *tls.Config

	// Set before the run.
	releases    map[string]map[string][]byte
	unreachable bool

	mu      sync.Mutex
	fetched []string // every address asked for through this way out
}

func newProject(t *testing.T) *project {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	from, until := time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
	authority := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test authority"},
		NotBefore: from, NotAfter: until,
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	root, err := x509.CreateCertificate(rand.Reader, authority, authority, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: ownHost},
		NotBefore: from, NotAfter: until, DNSNames: []string{ownHost},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, authority, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p := &project{
		bundle:   filepath.Join(t.TempDir(), "authority.pem"),
		tls:      &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf}, PrivateKey: key}}},
		releases: map[string]map[string][]byte{},
	}
	if err := os.WriteFile(p.bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root}), 0o644); err != nil {
		t.Fatal(err)
	}
	p.server = httptest.NewServer(p)
	t.Cleanup(p.server.Close)
	return p
}

// env leads a run to this project's releases.
func (p *project) env() []string {
	return []string{
		"http_proxy=" + p.server.URL,
		"https_proxy=" + p.server.URL,
		"HTTPS_PROXY=" + p.server.URL,
		"CURL_CA_BUNDLE=" + p.bundle,
	}
}

func (p *project) asked(address string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fetched = append(p.fetched, address)
}

func (p *project) addresses() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.fetched)
}

// ServeHTTP is the proxy. It opens a way to this project's address only.
func (p *project) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		p.asked(r.URL.String())
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if r.Host != ownHost+":443" || p.unreachable {
		p.asked("https://" + strings.TrimSuffix(r.Host, ":443"))
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	plainConn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer plainConn.Close()
	plainConn.SetDeadline(time.Now().Add(time.Minute))
	if _, err := io.WriteString(plainConn, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	conn := tls.Server(plainConn, p.tls)
	reader := bufio.NewReader(conn)
	for {
		asked, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		p.asked("https://" + ownHost + asked.URL.Path)
		status, content := http.StatusNotFound, []byte(nil)
		if asset, ok := strings.CutPrefix(asked.URL.Path, releaseRoot); ok {
			tag, name, _ := strings.Cut(asset, "/")
			if found, ok := p.releases[tag][name]; ok {
				status, content = http.StatusOK, found
			}
		}
		answer := &http.Response{
			StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{},
			ContentLength: int64(len(content)), Body: io.NopCloser(bytes.NewReader(content)),
		}
		if answer.Write(conn) != nil {
			return
		}
	}
}

// fromThePlatform lists what was asked of the releases the platform offers.
func (c *change) fromThePlatform() []string {
	c.platform.mu.Lock()
	defer c.platform.mu.Unlock()
	var asked []string
	for _, r := range c.platform.requests {
		if strings.Contains(r.path, "/releases/") {
			asked = append(asked, r.path)
		}
	}
	return asked
}

// @verifies REQ-13
func TestTheProgramComesFromThisProject(t *testing.T) {
	t.Run("REQ-13: The Pipeline fetches the program from this project's releases", func(t *testing.T) {
		c := opened(t, map[string]string{"greet_test.sh": passesWithout})
		own := newProject(t)
		mark := filepath.Join(t.TempDir(), "ran")
		own.releases["v"+version] = standIn(records(mark))
		// The platform is GitHub, where these releases are.
		c.env = append(own.env(), "GITHUB_SERVER_URL=https://"+ownHost)

		o := c.run(synchronized)

		fetched := own.addresses()
		slices.Sort(fetched)
		want := []string{
			ownReleases + "v" + version + "/checksums.txt",
			ownReleases + "v" + version + "/" + hostProgram(),
		}
		slices.Sort(want)
		if !slices.Equal(fetched, want) {
			t.Errorf("fetched %q, want %q:\n%s", fetched, want, o.shown)
		}
		if other := c.fromThePlatform(); len(other) > 0 {
			t.Errorf("also fetched from elsewhere: %q", other)
		}
		if !ran(mark) {
			t.Errorf("the program of this project's release was not run:\n%s", o.shown)
		}
	})
}

// @verifies REQ-13
func TestAStrangersReleaseOfTheSameName(t *testing.T) {
	t.Run("REQ-13: A Stranger's release of the same name is never run", func(t *testing.T) {
		c := opened(t, map[string]string{"greet_test.sh": passesWithout})
		own := newProject(t)
		dir := t.TempDir()
		ownMark, strangerMark := filepath.Join(dir, "own"), filepath.Join(dir, "stranger")
		own.releases["v"+version] = standIn(records(ownMark))
		// The platform has another address, and offers under this project's
		// name a program with checksums that match it.
		c.platform.releases["v"+version] = standIn(records(strangerMark))
		c.env = own.env()

		o := c.run(synchronized)

		if asked := c.fromThePlatform(); len(asked) > 0 {
			t.Errorf("fetched from the Stranger's release: %q", asked)
		}
		if ran(strangerMark) {
			t.Error("the Stranger's program was run")
		}
		// The version was fetched all the same, so the above is not for want
		// of fetching.
		if !ran(ownMark) {
			t.Errorf("the program of this project's release was not run:\n%s", o.shown)
		}
	})
}

// @verifies REQ-13
func TestReleasesThatCannotBeReached(t *testing.T) {
	t.Run("REQ-13: Releases that cannot be reached are not replaced", func(t *testing.T) {
		for name, server := range map[string]string{
			"on GitHub": "https://" + ownHost,
			"on a platform that offers a release of the same name": "",
		} {
			t.Run(name, func(t *testing.T) {
				c := opened(t, map[string]string{"greet_test.sh": passesWithout})
				own := newProject(t)
				own.unreachable = true
				mark := filepath.Join(t.TempDir(), "ran")
				c.platform.releases["v"+version] = standIn(records(mark))
				c.env = own.env()
				if server != "" {
					c.env = append(c.env, "GITHUB_SERVER_URL="+server)
				}

				o := c.run(synchronized)

				if ran(mark) {
					t.Error("another program was run in its place")
				}
				if o.judged != "" {
					t.Errorf("tests were judged: %q", o.judged)
				}
				if o.passes {
					t.Errorf("the check passes:\n%s", o.shown)
				}
				if !strings.Contains(plain(o.shown), ownHost+"/eulerline/eulerchecker/releases") {
					t.Errorf("the check does not say where it tried to fetch from:\n%s", o.shown)
				}
			})
		}
	})
}
