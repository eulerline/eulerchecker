package action_test

// The platform is a double: a local server that holds one change request and
// its own record of who did what to it, and offers the published versions
// where GitHub offers release assets. Nothing here reaches the network.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	repository  = "example/project"
	number      = 7
	releaseRoot = "/eulerline/eulerchecker/releases/download/"
)

type user struct {
	Login string `json:"login"`
	ID    int    `json:"id"`
	Type  string `json:"type"`
}

var (
	author     = user{"author", 1, "User"}
	maintainer = user{"maintainer", 2, "User"}
	triager    = user{"triager", 3, "User"}
	writer     = user{"writer", 6, "User"}
	keeper     = user{"keeper", 7, "User"}
	bot        = user{"helper[bot]", 4, "Bot"}
	workflow   = user{"github-actions[bot]", 5, "Bot"}
)

// permissions is what each may do with the repository: the coarse permission
// and the role. The Author may maintain it too, so that the Author's mark is
// refused for being the Author's and for nothing else. The same holds for the
// bots.
var permissions = map[string][2]string{
	author.Login:     {"admin", "admin"},
	maintainer.Login: {"admin", "admin"},
	triager.Login:    {"read", "triage"},
	writer.Login:     {"write", "write"},
	keeper.Login:     {"write", "maintain"},
	bot.Login:        {"admin", "admin"},
	workflow.Login:   {"admin", "admin"},
}

// start is when the change request was opened. What happens later is dated
// by the platform, one minute apart.
var start = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

// record is one thing the platform saw happen to the change request.
type record struct {
	kind          string // "pushed", "labeled", "base_activity" or another issue event
	actor         user
	at            time.Time
	label         string
	app           bool // done through an app
	before, after string
	forced        bool
	activity      string // of a "base_activity"
}

type commit struct {
	sha               string
	author, committer user
	message           string
	authored          time.Time // what the commit says, set by whoever made it
}

type platform struct {
	mu      sync.Mutex
	server  *httptest.Server
	title   string
	body    string
	headRef string
	headSHA string
	baseRef string
	baseSHA string
	labels  []string
	commits []commit
	records []record
	// releases holds the assets of each published version, by tag.
	releases map[string]map[string][]byte
	// checksWritten lists the requests that would add a check or a status
	// beside the one the pipeline's own run shows.
	checksWritten []string

	// What a test can set to make the platform answer otherwise. The keys of
	// broken and of tamper are paths below the repository.
	headRepo   string                          // where the head branch is
	protection any                             // the answer about the base branch, if not nil
	broken     map[string]int                  // the status to answer with
	tamper     map[string]func(answer any) any // changes an answer
	pageSize   int                             // entries per page of a list; 0 is all
	brokenPage int                             // this page of any list fails
	nextAt     string                          // the host the link to a next page names
	mergeBases map[string]string               // for commits the checkout does not hold
	edited     map[string]time.Time            // when a label was last updated, if since the start
	requests   []request                       // what was asked for
}

type request struct {
	method, path, authorization string
	body                        string
}

func newPlatform(t *testing.T) *platform {
	t.Helper()
	p := &platform{
		title:    "A change",
		headRef:  "feature",
		baseRef:  "main",
		releases: map[string]map[string][]byte{},
		headRepo: repository,
		broken:   map[string]int{},
		tamper:   map[string]func(any) any{},
		edited:   map[string]time.Time{},
	}
	p.server = httptest.NewServer(p)
	t.Cleanup(p.server.Close)
	return p
}

func (p *platform) next() time.Time {
	return start.Add(time.Duration(len(p.records)+1) * time.Minute)
}

func (p *platform) pushed(by user, before, after string) {
	p.records = append(p.records, record{kind: "pushed", actor: by, at: p.next(), before: before, after: after})
	p.headSHA = after
}

// unmarked records that the label was taken away.
func (p *platform) unmarked(by user, label string) {
	kept := []string{}
	for _, name := range p.labels {
		if name != label {
			kept = append(kept, name)
		}
	}
	p.labels = kept
	p.records = append(p.records, record{kind: "unlabeled", actor: by, at: p.next(), label: label})
}

// event records something else that happened to the change request.
func (p *platform) event(kind string, by user) {
	p.records = append(p.records, record{kind: kind, actor: by, at: p.next()})
}

// renamed records nothing on the change request: the platform only notes when
// the label was last updated. relabels is for the one thing GitHub does not
// document, whether the events of the past then name the new label.
func (p *platform) renamed(from, to string, relabels bool) {
	p.edited[to] = p.next()
	for i, name := range p.labels {
		if name == from {
			p.labels[i] = to
		}
	}
	for i := range p.records {
		if relabels && p.records[i].label == from {
			p.records[i].label = to
		}
	}
	p.event("subscribed", triager) // moves the clock
}

// baseUpdated records an update of the base branch, and moves it there.
func (p *platform) baseUpdated(activity string, before, after string) {
	p.records = append(p.records, record{kind: "base_activity", actor: maintainer, at: p.next(), before: before, after: after, activity: activity})
	p.baseSHA = after
}

// marked records that the label was set on the change request.
func (p *platform) marked(by user, label string, throughApp bool) {
	p.labels = append(p.labels, label)
	p.records = append(p.records, record{kind: "labeled", actor: by, at: p.next(), label: label, app: throughApp})
}

func (p *platform) baseChanged(by user, ref, sha string) {
	p.records = append(p.records, record{kind: "base_ref_changed", actor: by, at: p.next()})
	p.baseRef, p.baseSHA = ref, sha
}

func (p *platform) pullRequest() map[string]any {
	labels := []map[string]any{}
	for _, name := range p.labels {
		labels = append(labels, map[string]any{"name": name})
	}
	repo := map[string]any{"full_name": repository, "default_branch": "main"}
	headRepo := map[string]any{"full_name": p.headRepo, "default_branch": "main"}
	return map[string]any{
		"number":     number,
		"state":      "open",
		"title":      p.title,
		"body":       p.body,
		"user":       author,
		"labels":     labels,
		"commits":    len(p.commits),
		"created_at": start,
		"head":       map[string]any{"ref": p.headRef, "sha": p.headSHA, "repo": headRepo},
		"base":       map[string]any{"ref": p.baseRef, "sha": p.baseSHA, "repo": repo},
	}
}

// labelsUpdated answers the one question the check asks in GraphQL: the labels
// that are on the change request now, and when each was last updated.
func (p *platform) labelsUpdated() map[string]any {
	nodes := []any{}
	for _, name := range p.labels {
		at, edited := p.edited[name]
		if !edited {
			at = start.Add(-time.Hour)
		}
		nodes = append(nodes, map[string]any{"name": name, "updatedAt": at})
	}
	return map[string]any{"data": map[string]any{"repository": map[string]any{
		"pullRequest": map[string]any{"labels": map[string]any{"nodes": nodes}}}}}
}

// asksForTheLabels tells whether a GraphQL request only reads, and is about
// this change request.
func asksForTheLabels(body string) bool {
	var asked struct {
		Query     string
		Variables map[string]any
	}
	owner, name, _ := strings.Cut(repository, "/")
	return json.Unmarshal([]byte(body), &asked) == nil &&
		strings.HasPrefix(asked.Query, "query(") && !strings.Contains(asked.Query, "mutation") &&
		strings.Contains(asked.Query, "updatedAt") &&
		asked.Variables["owner"] == owner && asked.Variables["name"] == name && asked.Variables["number"] == float64(number)
}

// events is the platform's record of the change request, as the issue events
// and the timeline give it. The timeline also lists the commits, which carry
// only their own dates.
func (p *platform) events(timeline bool) []map[string]any {
	list := []map[string]any{}
	if timeline {
		for _, c := range p.commits {
			list = append(list, map[string]any{
				"event":     "committed",
				"sha":       c.sha,
				"message":   c.message,
				"author":    map[string]any{"date": c.authored},
				"committer": map[string]any{"date": c.authored},
			})
		}
	}
	for i, r := range p.records {
		if r.kind == "base_activity" {
			continue
		}
		if r.kind == "pushed" {
			if r.forced {
				list = append(list, map[string]any{"id": i + 1, "event": "head_ref_force_pushed", "actor": r.actor, "created_at": r.at})
			}
			continue
		}
		e := map[string]any{"id": i + 1, "event": r.kind, "actor": r.actor, "created_at": r.at, "performed_via_github_app": nil}
		if r.kind == "labeled" || r.kind == "unlabeled" {
			e["label"] = map[string]any{"name": r.label}
		}
		if r.app {
			e["performed_via_github_app"] = map[string]any{"id": 99, "slug": "helper"}
		}
		list = append(list, e)
	}
	return list
}

// baseActivity is the platform's record of the updates of the base branch,
// newest first.
func (p *platform) baseActivity() []map[string]any {
	list := []map[string]any{}
	for i := len(p.records) - 1; i >= 0; i-- {
		r := p.records[i]
		if r.kind != "base_activity" {
			continue
		}
		list = append(list, map[string]any{
			"id": i + 1, "ref": "refs/heads/" + p.baseRef, "before": r.before, "after": r.after,
			"activity_type": r.activity, "actor": r.actor, "timestamp": r.at,
		})
	}
	return list
}

// pushes is the platform's record of the pushes to the head branch, newest
// first, with the runs it started for them.
func (p *platform) pushes() (activity, runs []map[string]any) {
	activity, runs = []map[string]any{}, []map[string]any{}
	for i := len(p.records) - 1; i >= 0; i-- {
		r := p.records[i]
		if r.kind != "pushed" {
			continue
		}
		activity = append(activity, map[string]any{
			"id": i + 1, "ref": "refs/heads/" + p.headRef, "before": r.before, "after": r.after,
			"activity_type": "push", "actor": r.actor, "timestamp": r.at,
		})
		runs = append(runs, map[string]any{
			"id": i + 1, "event": "pull_request", "head_sha": r.after, "head_branch": p.headRef,
			"created_at": r.at, "actor": r.actor, "triggering_actor": r.actor,
		})
	}
	return activity, runs
}

func (p *platform) commitList() []map[string]any {
	list := []map[string]any{}
	for _, c := range p.commits {
		who := func(u user) map[string]any {
			return map[string]any{"name": u.Login, "email": u.Login + "@example.invalid", "date": c.authored}
		}
		list = append(list, map[string]any{
			"sha": c.sha, "author": c.author, "committer": c.committer,
			"commit": map[string]any{"message": c.message, "author": who(c.author), "committer": who(c.committer)},
		})
	}
	return list
}

func (p *platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	path := r.URL.Path
	body, _ := io.ReadAll(r.Body)
	p.requests = append(p.requests, request{r.Method, path, r.Header.Get("Authorization"), string(body)})
	if asset, ok := strings.CutPrefix(path, releaseRoot); ok {
		tag, name, _ := strings.Cut(asset, "/")
		if content, ok := p.releases[tag][name]; ok {
			w.Write(content)
			return
		}
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && (strings.Contains(path, "/check-runs") || strings.Contains(path, "/statuses")) {
		p.checksWritten = append(p.checksWritten, r.Method+" "+path)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("{}"))
		return
	}
	rest, ok := strings.CutPrefix(path, "/repos/"+repository+"/")
	if fork, forked := strings.CutPrefix(path, "/repos/"+p.headRepo+"/"); forked && p.headRepo != repository {
		// A fork answers for its own branches only.
		rest, ok = "fork/"+fork, fork == "activity"
	}
	graphql := path == "/graphql" && r.Method == http.MethodPost && asksForTheLabels(string(body))
	if graphql {
		rest = "graphql"
	} else if !ok || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	pull, issue := "pulls/7", "issues/7"
	activity, runs := p.pushes()
	var answer any
	if status, ok := p.broken[rest]; ok {
		w.WriteHeader(status)
		return
	}
	ref := r.URL.Query().Get("ref")
	switch {
	case graphql:
		answer = p.labelsUpdated()
	case rest == pull:
		answer = p.pullRequest()
	case rest == pull+"/commits":
		answer = p.commitList()
	case rest == issue:
		pr := p.pullRequest()
		answer = map[string]any{"number": number, "user": author, "labels": pr["labels"], "title": p.title, "body": p.body}
	case rest == issue+"/labels":
		answer = p.pullRequest()["labels"]
	case rest == issue+"/events":
		answer = p.events(false)
	case rest == issue+"/timeline":
		answer = p.events(true)
	case rest == "branches/"+p.baseRef:
		answer = map[string]any{"name": p.baseRef, "protected": true, "commit": map[string]any{"sha": p.baseSHA}}
		if p.protection != nil {
			answer = p.protection
		}
	case rest == "activity" && ref == "refs/heads/"+p.baseRef:
		answer = p.baseActivity()
	case rest == "activity" && p.headRepo == repository, rest == "fork/activity":
		answer = activity
	case rest == "activity":
		answer = []map[string]any{}
	case strings.HasPrefix(rest, "compare/"):
		before, _, _ := strings.Cut(strings.TrimPrefix(rest, "compare/"), "...")
		mergeBase, known := p.mergeBases[before]
		if !known {
			http.NotFound(w, r)
			return
		}
		answer = map[string]any{"merge_base_commit": map[string]any{"sha": mergeBase}}
	case rest == "actions/runs":
		answer = map[string]any{"total_count": len(runs), "workflow_runs": runs}
	case strings.HasPrefix(rest, "collaborators/") && strings.HasSuffix(rest, "/permission"):
		login := strings.TrimSuffix(strings.TrimPrefix(rest, "collaborators/"), "/permission")
		may, known := permissions[login]
		if !known {
			may = [2]string{"read", "read"}
		}
		answer = map[string]any{"permission": may[0], "role_name": may[1], "user": map[string]any{"login": login}}
	default:
		http.NotFound(w, r)
		return
	}
	if change, ok := p.tamper[rest]; ok {
		answer = change(answer)
	}
	if list, ok := answer.([]map[string]any); ok && p.pageSize > 0 {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		if page == p.brokenPage {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		from, to := min((page-1)*p.pageSize, len(list)), min(page*p.pageSize, len(list))
		if to < len(list) {
			host := p.server.URL
			if p.nextAt != "" {
				host = p.nextAt
			}
			query := r.URL.Query()
			query.Set("page", strconv.Itoa(page+1))
			w.Header().Set("Link", "<"+host+path+"?"+query.Encode()+`>; rel="next"`)
		}
		answer = list[from:to]
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(answer)
}
