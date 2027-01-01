package apps

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sarbojitrana/project-view/projects"
	"github.com/sarbojitrana/vzn/internal/shell"
)

const config = `{"github":"me","projects":[{"host":"github","repo":"me/%s"}]}`

type fixture struct {
	pv       *projectView
	requests atomic.Int32
	broken   atomic.Bool
	delay    atomic.Int64 // extra time to answer
}

func setup(t *testing.T) *fixture {
	f := &fixture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		time.Sleep(20 * time.Millisecond) // long enough for visitors to overlap
		time.Sleep(time.Duration(f.delay.Load()))
		if f.broken.Load() {
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, `[{"name":"a","full_name":"me/a","html_url":"https://github.com/me/a"},{"name":"b","full_name":"me/b"}]`)
	}))
	t.Cleanup(srv.Close)
	f.pv = &projectView{path: filepath.Join(t.TempDir(), "config.json"), client: &projects.Client{GitHubURL: srv.URL}}
	return f
}

func (f *fixture) choose(repo string) { os.WriteFile(f.pv.path, fmt.Appendf(nil, config, repo), 0o600) }

func (f *fixture) run(args ...string) string {
	var out bytes.Buffer
	f.pv.run(context.Background(), shell.AppCall{Args: args, Out: &out, Err: &out})
	return out.String()
}

func TestProjectView(t *testing.T) {
	f := setup(t)
	if got := f.run(); got != "project-view: not configured yet\n" {
		t.Errorf("unconfigured: %q", got)
	}
	for _, cmd := range []string{"configure", "set-password"} {
		if got := f.run(cmd); !strings.Contains(got, "only the owner") {
			t.Errorf("%s: %q", cmd, got)
		}
	}

	f.choose("a")
	want := "1. a\n   Repository link : https://github.com/me/a\n"
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if got := f.run(); got != want {
				t.Errorf("got %q", got)
			}
		})
	}
	wg.Wait()
	if n := f.requests.Load(); n != 1 {
		t.Errorf("50 visitors caused %d requests", n)
	}

	f.choose("b") // must take effect at once, without showing a
	if got := f.run(); got != "1. b\n" {
		t.Errorf("after a config change: %q", got)
	}
}

func TestProjectViewWhenGitHubFails(t *testing.T) {
	f := setup(t)
	f.choose("a")
	f.broken.Store(true)
	for range 5 {
		if got := f.run(); !strings.Contains(got, "try again in a minute") || strings.Contains(got, f.pv.path) {
			t.Errorf("got %q", got)
		}
	}
	if n := f.requests.Load(); n != 1 {
		t.Errorf("5 failures in a row caused %d requests", n)
	}

	f.broken.Store(false)
	f.pv.due = time.Time{}
	f.run()
	f.broken.Store(true)
	f.pv.mu.Lock()
	f.pv.due = time.Time{}
	f.pv.mu.Unlock()
	for range 3 { // a failed refresh keeps the old list
		if got := f.run(); !strings.HasPrefix(got, "1. a\n") {
			t.Errorf("with a saved list: %q", got)
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func TestProjectViewWhenGitHubIsSlow(t *testing.T) {
	f := setup(t)
	f.choose("a")
	f.delay.Store(int64(longestWait + 500*time.Millisecond))
	if got := f.run(); !strings.Contains(got, "still loading") {
		t.Errorf("first try: %q", got)
	}
	if got := f.run(); !strings.HasPrefix(got, "1. a\n") { // the same fetch carried on
		t.Errorf("second try: %q", got)
	}
	if n := f.requests.Load(); n != 1 {
		t.Errorf("%d requests", n)
	}
}

func TestProjectViewLoadsBeforeTheFirstVisitor(t *testing.T) {
	f := setup(t)
	f.choose("a")
	ProjectView(f.pv.path, f.pv.client)
	for range 100 {
		if f.requests.Load() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("nothing was fetched at startup")
}
