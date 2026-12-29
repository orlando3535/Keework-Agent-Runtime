// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-4f5744cf7e81605dddcf54d6

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func offlineTeam(t *testing.T) (*server, *project, *[]object) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s := &server{base: t.TempDir(), projects: map[string]*project{}, profile: defaults()}
	var frames []object
	s.emit = func(o object) error { frames = append(frames, o); return nil }
	p, err := s.project(request{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	p.problem = "host unavailable"
	view, err := s.execute(p, nil, request{Op: "view"})
	if err != nil {
		t.Fatal(err)
	}
	data := view.(object)
	if data["online"] != false || data["codex"] != false || data["keework"] != true {
		t.Fatal("incorrect offline status")
	}
	return s, p, &frames
}

func TestManagedOfflineRecoveryAndIdentity(t *testing.T) {
	s, p, frames := offlineTeam(t)
	legacy := &Pane{ID: uid(), Mode: "agent", Session: "original"}
	p.Panes[legacy.ID] = legacy
	if _, e := s.execute(p, nil, request{Op: "create", Key: uid(), Kind: "shell", Name: "terminal"}); e == nil {
		t.Fatal("created a terminal without a host")
	}
	m := Member{Pane: "new", Role: "review", Brief: "read file", Check: "evidence"}
	q := request{Op: "plan", Key: uid(), Text: "inspect", Budget: 2, Members: []Member{m}}
	q.Members[0].Pane = legacy.ID
	if _, e := s.execute(p, nil, q); e == nil || legacy.Engine != "" || legacy.Session != "original" {
		t.Fatal("repurposed a CLI identity")
	}
	q.Members[0].Pane = "new"
	if _, e := s.execute(p, nil, q); e != nil {
		t.Fatal(e)
	}
	if e := s.schedule(nil); e != nil {
		t.Fatal(e)
	}
	r := p.Runs[0]
	task := r.Tasks[0]
	id := last(task).ID
	if _, e := os.Stat(p.file(id) + ".pending"); !os.IsNotExist(e) {
		t.Fatal("created a CLI worker file")
	}
	if _, e := s.handle(request{ID: uid(), Op: "managed.result", Key: id, Confirm: true, Text: "forgery"}); e == nil {
		t.Fatal("accepted a renderer result")
	}
	if e := writeJSON(p.file(id)+".result", result{Complete: true, Text: "forgery"}); e != nil {
		t.Fatal(e)
	}
	p.collect(nil)
	if task.Status != "running" {
		t.Fatal("read a CLI result for a private turn")
	}
	delete(s.projects, p.Key)
	p, e := s.project(request{Dir: filepath.Clean(p.dir)})
	if e != nil {
		t.Fatal(e)
	}
	p.collect(nil)
	if e = s.schedule(nil); e != nil {
		t.Fatal(e)
	}
	task = p.Runs[0].Tasks[0]
	if task.Status != "failed" || last(task).Reply != "" || p.Panes[task.Pane].Busy != "" || len(*frames) != 1 {
		t.Fatal("replayed or lost interrupted work")
	}
	if _, e = s.execute(p, nil, request{Op: "retry", Key: uid(), Run: r.ID, Task: task.ID}); e != nil {
		t.Fatal(e)
	}
	if e = s.schedule(nil); e != nil {
		t.Fatal(e)
	}
	if _, e = s.handle(request{Op: "managed.result", Key: id, Confirm: true, Text: "stale"}); e == nil {
		t.Fatal("accepted a late result")
	}
	if _, e = s.execute(p, nil, request{Op: "stop", Key: uid(), Run: r.ID, Task: task.ID}); e != nil {
		t.Fatal(e)
	}
	if (*frames)[2]["event"] != "keework.stop" {
		t.Fatal("missing stop")
	}
	if _, e = s.handle(request{Op: "managed.result", Key: last(task).ID, Confirm: true, Text: "too late"}); e != nil {
		t.Fatal(e)
	}
	if task.Status != "stopped" || last(task).Reply != "" || p.Runs[0].Used != 2 {
		t.Fatal("stopped result was applied")
	}
}

func TestManagedOfflineParallelSummary(t *testing.T) {
	s, p, frames := offlineTeam(t)
	m := Member{Pane: "new", Role: "review", Brief: "read file", Check: "evidence"}
	q := request{Op: "plan", Key: uid(), Text: "inspect", Budget: 3, Autonomous: true, Members: []Member{m, m}}
	if _, e := s.execute(p, nil, q); e != nil {
		t.Fatal(e)
	}
	if e := s.schedule(nil); e != nil {
		t.Fatal(e)
	}
	if len(*frames) != 2 {
		t.Fatal("independent work did not run in parallel")
	}
	r := p.Runs[0]
	for _, task := range r.Tasks {
		if _, e := s.handle(request{Op: "managed.result", Key: last(task).ID, Confirm: true, Text: "verified"}); e != nil {
			t.Fatal(e)
		}
	}
	if e := s.schedule(nil); e != nil {
		t.Fatal(e)
	}
	if len(*frames) != 3 || len(r.Tasks) != 3 || !r.Tasks[2].Summary || r.Used != 3 {
		t.Fatal("summary slot was lost")
	}
	if _, e := s.handle(request{Op: "managed.result", Key: last(r.Tasks[2]).ID, Confirm: true, Text: "summary"}); e != nil {
		t.Fatal(e)
	}
	if e := s.schedule(nil); e != nil {
		t.Fatal(e)
	}
	if len(*frames) != 3 || r.Tasks[2].Status != "review" {
		t.Fatal("final summary bypassed user review")
	}
}
