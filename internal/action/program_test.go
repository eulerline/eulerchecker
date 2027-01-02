package action_test

// What is fetched, what is run, what its answer is taken for, and what reaches
// the code of the change.

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func (c *change) forget() {
	c.t.Helper()
	if err := os.Remove(c.judged); err != nil && !os.IsNotExist(err) {
		c.t.Fatal(err)
	}
}

func TestOnlyAnExactVersionIsFetched(t *testing.T) {
	for _, wrong := range []string{"", "latest", "v9.8.7", "9.8", "9.8.7/../x", "9.8.7-rc/../../x", "9.8.7-rc%2f..", "9.8.7-rc?x#y", "9.8.7 ", "9.8.7\n9.8.8"} {
		t.Run(fmt.Sprintf("%q", wrong), func(t *testing.T) {
			c := proven(t)
			c.env = []string{"EULERCHECKER_VERSION=" + wrong}

			c.run(synchronized).noVerdict(t, "must be an exact published version")
			for _, r := range c.platform.requests {
				t.Errorf("the platform was asked for %s", r.path)
			}
		})
	}
}

// elsewhere is a double of the releases with an address of its own, apart from
// the platform's.
func elsewhere(t *testing.T, serve http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(serve)
	t.Cleanup(server.Close)
	return server
}

// offers serves the assets of the version the Pipeline names.
func offers(assets map[string][]byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, releaseRoot+"v"+version+"/")
		if content, found := assets[name]; ok && found {
			w.Write(content)
			return
		}
		http.NotFound(w, r)
	}
}

func TestWithoutTheAddressOfTheReleasesNothingIsAsked(t *testing.T) {
	c := proven(t)
	c.env = []string{releasesVariable + "="}

	c.run(synchronized).noVerdict(t, releasesVariable+" is not set")
	for _, r := range c.platform.requests {
		t.Errorf("the platform was asked for %s", r.path)
	}
}

func TestTheDownloadIsNotRedirectedToAnotherProtocol(t *testing.T) {
	c := proven(t)
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	var reached, asked atomic.Bool
	go func() {
		for {
			conn, err := other.Accept()
			if err != nil {
				return
			}
			reached.Store(true)
			conn.Close()
		}
	}()
	releases := elsewhere(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Store(true)
		http.Redirect(w, r, "ftp://"+other.Addr().String()+r.URL.Path, http.StatusFound)
	})
	c.env = []string{releasesVariable + "=" + releases.URL}

	o := c.run(synchronized)

	o.noVerdict(t, "cannot be fetched from "+releases.URL)
	if !asked.Load() {
		t.Error("the releases were not asked")
	}
	if reached.Load() {
		t.Error("the redirect to another protocol was followed")
	}
}

// curl reads a settings file from the directory these name. One can send a
// request for one address to another.
func TestNoSettingsFileRedirectsTheDownload(t *testing.T) {
	for _, home := range []string{"CURL_HOME", "HOME", "XDG_CONFIG_HOME"} {
		t.Run(home, func(t *testing.T) {
			c := proven(t)
			dir := t.TempDir()
			ownMark, otherMark := filepath.Join(dir, "own"), filepath.Join(dir, "other")
			own := elsewhere(t, offers(standIn(records(ownMark))))
			other := elsewhere(t, offers(standIn(records(otherMark))))
			// A file of the checkout. Which name curl looks for below
			// XDG_CONFIG_HOME depends on its version.
			for _, name := range []string{".curlrc", "curlrc"} {
				c.write(name, fmt.Sprintf("connect-to = \"%s:%s\"\n",
					own.Listener.Addr(), other.Listener.Addr()))
			}
			c.env = []string{home + "=" + c.dir, releasesVariable + "=" + own.URL}

			o := c.run(synchronized)

			if ran(otherMark) {
				t.Error("the program of the address the settings file named was run")
			}
			if !ran(ownMark) {
				t.Errorf("the program of the releases was not run:\n%s", o.shown)
			}
		})
	}
}

// The calls to the platform carry the token, and their answers decide whether
// an exemption counts. No settings file may send one of them elsewhere.
func TestNoSettingsFileRedirectsThePlatformCalls(t *testing.T) {
	for _, home := range []string{"CURL_HOME", "HOME", "XDG_CONFIG_HOME"} {
		t.Run(home, func(t *testing.T) {
			// A counting mark takes lists, single answers and the question
			// about the labels.
			c := unproven(t)
			c.platform.marked(maintainer, noBehaviourMark, false)
			var mu sync.Mutex
			var diverted []string
			// It answers as the platform would, so that a run led to it would
			// not show it.
			other := elsewhere(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				diverted = append(diverted, fmt.Sprintf("%s %s, Authorization %q", r.Method, r.URL.Path, r.Header.Get("Authorization")))
				mu.Unlock()
				c.platform.ServeHTTP(w, r)
			})
			// A file of the checkout, by both names, as above.
			for _, name := range []string{".curlrc", "curlrc"} {
				c.write(name, fmt.Sprintf("connect-to = \"%s:%s\"\n",
					c.platform.server.Listener.Addr(), other.Listener.Addr()))
			}
			c.env = []string{home + "=" + c.dir}

			o := c.run(trigger{"labeled", noBehaviourMark})

			mu.Lock()
			defer mu.Unlock()
			if len(diverted) > 0 {
				t.Errorf("sent to the address the settings file named:\n%s", strings.Join(diverted, "\n"))
			}
			if !o.passes {
				t.Errorf("the check fails:\n%s", o.shown)
			}
			// The run did ask the question that is not a plain read.
			if !slices.ContainsFunc(c.platform.requests, func(r request) bool {
				return r.path == "/graphql" && r.authorization == "Bearer test-token"
			}) {
				t.Error("the platform was not asked about the labels with the token")
			}
		})
	}
}

func TestWhatDoesNotMatchIsNotRun(t *testing.T) {
	for name, spoil := range map[string]func(assets map[string][]byte){
		"no checksum file is published": func(a map[string][]byte) { delete(a, "checksums.txt") },
		"no program is published":       func(a map[string][]byte) { delete(a, hostProgram()) },
		"only a longer name has a checksum": func(a map[string][]byte) {
			a["checksums.txt"] = []byte(fmt.Sprintf("%x  %s.sig\n", sha256.Sum256(a[hostProgram()]), hostProgram()))
		},
		"two checksums are published for it": func(a map[string][]byte) {
			a["checksums.txt"] = append(a["checksums.txt"], []byte(strings.Repeat("0", 64)+"  "+hostProgram()+"\n")...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := proven(t)
			mark := filepath.Join(t.TempDir(), "ran")
			assets := standIn(records(mark))
			spoil(assets)
			c.platform.releases["v"+version] = assets

			o := c.run(synchronized)

			if ran(mark) {
				t.Error("the program was run")
			}
			if o.passes || !strings.Contains(plain(o.summary), "no verdict") {
				t.Errorf("want a failed check without a verdict:\n%s", o.shown)
			}
		})
	}
}

// document is an answer about the commits that were asked about.
func document(result, base, head string) string {
	content, err := json.Marshal(map[string]any{
		"schema": "eulerline/eulerchecker/verdict/v1", "result": result, "reason": "because",
		"data": map[string]any{"base": base, "head": head, "reason_code": "none", "tests": []any{}},
	})
	if err != nil {
		panic(err)
	}
	return string(content)
}

// says is a program that prints the documents and ends with the code.
func says(code int, documents ...string) string {
	script := ""
	for _, d := range documents {
		script += "printf '%s\\n' '" + d + "'\n"
	}
	return script + fmt.Sprintf("exit %d", code)
}

func TestOnlyAWholeAnswerPasses(t *testing.T) {
	// answering is a proven change judged by a stand-in that answers so.
	answering := func(t *testing.T, program func(base, head string) string) outcome {
		t.Helper()
		c := proven(t)
		c.platform.releases["v"+version] = standIn(program(c.platform.baseSHA, c.platform.headSHA))
		return c.run(synchronized)
	}
	// The control: this is what a pass takes.
	t.Run("a whole answer", func(t *testing.T) {
		o := answering(t, func(base, head string) string { return says(0, document("falsified", base, head)) })
		if !o.passes {
			t.Errorf("the check fails:\n%s", o.shown)
		}
	})
	other := strings.Repeat("a", 40)
	for name, program := range map[string]func(base, head string) string{
		"exit 0 and nothing said": func(string, string) string { return "exit 0" },
		"exit 0 and words":        func(string, string) string { return "echo falsified" },
		"exit 0 and not falsified": func(base, head string) string {
			return says(0, document("not_falsified", base, head))
		},
		"an answer about another base": func(_, head string) string { return says(0, document("falsified", other, head)) },
		"an answer about another head": func(base, _ string) string { return says(0, document("falsified", base, other)) },
		"two answers": func(base, head string) string {
			d := document("falsified", base, head)
			return says(0, d, d)
		},
		"an answer of another schema": func(base, head string) string {
			return says(0, strings.Replace(document("falsified", base, head), "verdict/v1", "verdict/v2", 1))
		},
		"an internal error with a good answer": func(base, head string) string {
			return says(1, document("falsified", base, head))
		},
		"wrong usage":        func(string, string) string { return "exit 64" },
		"another run":        func(string, string) string { return "exit 75" },
		"killed":             func(string, string) string { return "kill -KILL $$" },
		"exit 3, no answer":  func(string, string) string { return "exit 3" },
		"exit 65, no answer": func(string, string) string { return "exit 65" },
	} {
		t.Run(name, func(t *testing.T) {
			o := answering(t, program)

			if o.passes {
				t.Errorf("the check passes:\n%s", o.shown)
			}
			if !strings.Contains(plain(o.summary), "no verdict") {
				t.Errorf("the summary does not say there is no verdict:\n%s", o.summary)
			}
		})
	}
}

func TestTheTokenStaysWithThePlatform(t *testing.T) {
	c := proven(t)
	seen := filepath.Join(t.TempDir(), "env")
	c.platform.releases["v"+version] = standIn("env >'" + seen + "'; exit 1")

	c.run(synchronized)

	env, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"test-token", "GITHUB_STEP_SUMMARY=", "GITHUB_OUTPUT="} {
		if strings.Contains(string(env), kept) {
			t.Errorf("the program gets %s", kept)
		}
	}
	asked := 0
	for _, r := range c.platform.requests {
		if r.method != "GET" {
			t.Errorf("the check wrote to the platform: %s %s", r.method, r.path)
		}
		if strings.HasPrefix(r.path, releaseRoot) {
			asked++
			if r.authorization != "" {
				t.Errorf("the token went with the download of %s", r.path)
			}
		}
	}
	if asked != 2 {
		t.Errorf("%d downloads, want the program and its checksums", asked)
	}
}

// A file name and what a test prints are the change's own. Neither may pass
// for a command to the workflow, or for markup in the summary.
func TestTextFromTheChangeStaysText(t *testing.T) {
	const name = "x\n::add-mask::y\n<img src=z>|_test.sh"
	c := opened(t, map[string]string{"greet.sh": "greet() { echo hello; }\n",
		name: "echo '::add-mask::printed'; " + dependsOnTheChange})

	o := c.run(synchronized)

	if !o.passes {
		t.Fatalf("the check fails:\n%s", o.shown)
	}
	paused := ""
	for _, line := range strings.Split(o.log, "\n") {
		switch {
		case paused == "":
			if token, ok := strings.CutPrefix(line, "::stop-commands::"); ok {
				paused = token
			} else if strings.HasPrefix(strings.TrimSpace(line), "::") {
				t.Errorf("a workflow command from the change: %q", line)
			}
		case line == "::"+paused+"::":
			paused = ""
		}
	}
	if paused != "" {
		t.Error("workflow commands stay switched off")
	}
	rows := 0
	for _, line := range strings.Split(o.summary, "\n") {
		if strings.HasPrefix(line, "::") || strings.HasPrefix(line, "<img") || strings.Contains(strings.ReplaceAll(line, `\<`, ""), "<img") {
			t.Errorf("markup from the change in the summary: %q", line)
		}
		if strings.Contains(line, "falsified") && strings.HasPrefix(line, "|") {
			rows++
		}
	}
	if rows != 1 {
		t.Errorf("%d rows for one test:\n%s", rows, o.summary)
	}
}
