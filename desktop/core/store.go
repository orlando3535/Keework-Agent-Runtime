// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-a3da3704d3f52a078cb8c8f9

package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const schema = 1

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,96}$`)

func uid() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func clip(s string, max int) string {
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}
func now() int64 { return time.Now().UnixMilli() }
func writeJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func readJSON(path string, value any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}

type Pane struct {
	Engine                                                     string
	ID, Name, Mode, Core, Address, Status, Kind, Session, Busy string
	Created, Updated                                           int64
	PID                                                        int
}
type Member struct {
	ProfileID                                    string
	Pane, Role, Brief, Check, Artifact, Resource string
	After                                        int
}
type Team struct {
	ID, Name string
	Members  []Member
	Budget   int
}
type Attempt struct {
	Automatic, Routed                          bool
	ID, Status, Reply, Reason, Usage, Terminal string
	Start, End                                 int64
}
type Task struct {
	Depth   int
	Summary bool
	Member
	ID, Status, Feedback string
	Tries                []Attempt
}
type Run struct {
	Remote                       bool
	Autonomous                   bool
	Roster                       int
	Messages                     []DispatchNote
	ID, Goal, Source, Team, Lead string
	Tasks                        []*Task
	Budget, Used                 int
	At                           int64
	Paused                       bool
}
type Event struct {
	Seq, At               int64
	Run, Pane, Kind, Text string
}
type Receipt struct{ Signature, Target string }
type State struct {
	Native  map[string]*Native
	Version int
	Key     string
	Panes   map[string]*Pane
	Teams   []Team
	Runs    []*Run
	Events  []Event
	Seq     int64
	Seen    map[string]Receipt `json:"-"`
}
type diskState struct {
	Directory string
	State
	Receipts map[string]Receipt
}
type Lease struct {
	Client string
	Until  int64
}
type project struct {
	profile *Profile
	State
	dir, root string
	jobs      map[string]bool
	managed   map[string]bool // private stdio requests, never restored from disk
	leases    map[string]Lease
	dirty     bool
	current   string
	version   string
	problem   string
}

func openProject(base, dir, key string) (*project, error) {
	p := &project{root: filepath.Join(base, key), dir: dir, leases: make(map[string]Lease)}
	if e := os.MkdirAll(p.root, 0700); e != nil {
		return nil, e
	}
	var d diskState
	err := readJSON(filepath.Join(p.root, "center.json"), &d)
	if os.IsNotExist(err) {
		p.State = State{Version: schema, Key: key, Panes: map[string]*Pane{}, Seen: map[string]Receipt{}}
		return p, nil
	}
	if err != nil || d.Version != schema || d.Key != key || d.Panes == nil || d.Receipts == nil {
		return nil, errors.New("协作记录损坏或版本不兼容，原文件已保留")
	}
	p.State = d.State
	p.Seen = d.Receipts
	for _, n := range p.Native {
		if n.Status == "running" {
			n.Status = "unknown"
			p.dirty = true
		}
	}
	return p, nil
}
func (p *project) save() error {
	if !p.dirty {
		return nil
	}
	if e := writeJSON(filepath.Join(p.root, "center.json"), diskState{Directory: p.dir, State: p.State, Receipts: p.Seen}); e != nil {
		return fmt.Errorf("保存协作记录失败，已暂停操作：%w", e)
	}
	p.dirty = false
	return nil
}
func (p *project) event(kind, run, pane, text string) {
	p.Seq++
	p.Events = append(p.Events, Event{p.Seq, now(), run, pane, kind, clip(text, 4000)})
	if len(p.Events) > 500 {
		p.Events = p.Events[len(p.Events)-500:]
	}
	p.dirty = true
}
func (p *project) owned(v *Pane, client string) bool {
	l := p.leases[v.ID]
	return l.Client == client && l.Until > now()
}
func (p *project) bind(v *Pane, t terminal) {
	if v.Address != t.Address || v.Created != t.Created || v.PID != t.PID || v.Core != p.current {
		delete(p.leases, v.ID)
	}
	v.Address, v.Core, v.Created, v.PID = t.Address, p.current, t.Created, t.PID
	v.Updated = now()
	p.dirty = true
}
func local(t terminal) bool {
	return t.Address != "" && !strings.ContainsAny(t.Address, "/\\") && t.Created > 0
}
func (p *project) refresh(c *pipe, rows []terminal) {
	p.current, p.version, p.problem = c.id, c.version, ""
	found := map[string]bool{}
	for _, t := range rows {
		if !local(t) || !t.sameDir(p.dir) {
			continue
		}
		key := t.Labels["kw_scope"]
		id := t.Labels["kw_pane"]
		if key != "" && key != p.Key {
			continue
		}
		if key == "" {
			if t.State != "live" {
				continue
			}
			id = hash(c.id + "|" + t.Address + "|" + fmt.Sprint(t.Created))[:32]
			if p.Panes[id] == nil {
				name := clip(t.Name, 48)
				if name == "" && len(t.Argv) > 0 {
					name = filepath.Base(t.Argv[0])
				}
				if name == "" {
					name = "外部终端"
				}
				v := &Pane{ID: id, Name: name, Mode: "external"}
				p.Panes[id] = v
				p.bind(v, t)
			}
		}
		v := p.Panes[id]
		if v == nil || v.Core != c.id {
			continue
		}
		if v.Mode == "agent" {
			if v.Busy != "" && v.Busy == t.Labels["kw_job"] && v.Address == "" {
				p.bind(v, t)
			}
			if v.Address == t.Address && v.Created == t.Created {
				found[id] = true
			}
			continue
		}
		if v.Address == "" && v.Mode == "shell" && key == p.Key {
			p.bind(v, t)
		}
		if v.Address != t.Address || v.Created != t.Created {
			continue
		}
		found[id] = true
		phase := t.phase()
		kind := ""
		if t.Status != nil {
			kind = t.Status.Kind
		}
		if t.State == "live" && t.PID != v.PID {
			phase = "changed"
		}
		if v.Status != phase || v.Kind != kind {
			v.Status, v.Kind, v.Updated = phase, kind, now()
			p.dirty = true
			if phase == "changed" || phase == "exited" {
				delete(p.leases, id)
			}
		}
	}
	for id, v := range p.Panes {
		if !found[id] && v.Mode != "agent" && v.Status != "missing" && v.Status != "exited" {
			v.Status = "missing"
			v.Updated = now()
			delete(p.leases, id)
			p.dirty = true
		}
	}
}
