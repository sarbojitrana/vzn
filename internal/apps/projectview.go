// Package apps connects standalone tools to vzn.
package apps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"github.com/sarbojitrana/project-view/projects"
	"github.com/sarbojitrana/vzn/internal/shell"
)

const (
	refreshAfter = time.Hour // GitHub allows 60 requests an hour, shared by all visitors
	retryAfter   = time.Minute
	longestWait  = 2 * time.Second // must be less than the shell's limit for a line
)

var errLoading = errors.New("still loading the projects, try again in a few seconds")

// ProjectView shows the projects chosen in the file at configPath. Visitors share
// one saved list, so however many there are, GitHub sees about one request an hour.
func ProjectView(configPath string, client *projects.Client) shell.App {
	pv := &projectView{path: configPath, client: client}
	if cfg, err := projects.Load(configPath); err == nil {
		go pv.get(context.Background(), cfg) // so that the first visitor needn't wait
	}
	return shell.App{Summary: "see my projects, live from GitHub and GitLab", Run: pv.run}
}

type projectView struct {
	path   string
	client *projects.Client

	mu      sync.Mutex
	cfg     projects.Config
	list    []projects.Project
	err     error
	due     time.Time     // when to fetch again
	loading chan struct{} // closed when the current fetch ends; nil if there is none
}

func (pv *projectView) run(ctx context.Context, c shell.AppCall) int {
	fail := func(msg string) int {
		fmt.Fprintf(c.Err, "project-view: %s\n", msg)
		return 1
	}
	if len(c.Args) > 0 {
		if c.Args[0] == "configure" || c.Args[0] == "set-password" {
			return fail("only the owner can do that, on their own computer")
		}
		return fail("unknown command, run it without any arguments")
	}
	cfg, err := projects.Load(pv.path)
	if errors.Is(err, projects.ErrNotConfigured) {
		return fail("not configured yet")
	}
	if err == nil {
		var list []projects.Project
		if list, err = pv.get(ctx, cfg); err == nil {
			if len(list) == 0 {
				return fail("there are no projects to show")
			}
			projects.Write(c.Out, list, c.Terminal)
			return 0
		}
	}
	if errors.Is(err, errLoading) {
		return fail(err.Error())
	}
	// The details are for the owner's log; they may include paths on the server.
	slog.Error("project-view", "err", err)
	return fail("can't load the projects right now, try again in a minute")
}

// get returns the saved list, and starts a fetch if it is due. It waits for one
// only if there is no list yet, and then not for long.
func (pv *projectView) get(ctx context.Context, cfg projects.Config) ([]projects.Project, error) {
	pv.mu.Lock()
	if !reflect.DeepEqual(cfg, pv.cfg) {
		pv.cfg, pv.list, pv.err, pv.due, pv.loading = cfg, nil, nil, time.Time{}, nil
	}
	if pv.loading == nil && time.Now().After(pv.due) {
		pv.loading = make(chan struct{})
		go pv.fetch(cfg, pv.loading)
	}
	list, err, loading := pv.list, pv.err, pv.loading
	pv.mu.Unlock()

	if list != nil || loading == nil {
		return list, err
	}
	select {
	case <-loading:
	case <-time.After(longestWait):
		return nil, errLoading
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	pv.mu.Lock()
	defer pv.mu.Unlock()
	return pv.list, pv.err
}

// fetch isn't tied to the visitor who caused it, whose line may be stopped first.
func (pv *projectView) fetch(cfg projects.Config, done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list, err := pv.client.Show(ctx, cfg)

	pv.mu.Lock()
	defer pv.mu.Unlock()
	defer close(done)
	if pv.loading != done {
		return // the config changed meanwhile, so this list is out of date
	}
	pv.loading = nil
	if err != nil {
		slog.Error("project-view: refresh failed", "err", err)
		pv.due = time.Now().Add(retryAfter)
		if pv.list == nil {
			pv.err = err
		}
		return
	}
	if list == nil {
		list = []projects.Project{} // fetched and empty, unlike not fetched
	}
	pv.list, pv.err, pv.due = list, nil, time.Now().Add(refreshAfter)
}
