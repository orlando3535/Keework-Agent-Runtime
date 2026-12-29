// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-e50ca23738db2ee372dcbb45

// keework-core is a single-writer coordinator. Only its parent has the stdio
// transport. The parent runs private Keework turns. The session host owns PTYs.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type request struct {
	Packet                                                                        VectorPacket
	Alarm                                                                         Alarm
	Meter                                                                         Meter
	Remote                                                                        bool
	Autonomous                                                                    bool
	Personal                                                                      Personal
	Policy                                                                        Policy
	Role                                                                          Role
	Ref, Engine                                                                   string
	Artifacts                                                                     []string
	ID, Op, Client, Key, Dir, Panel, Text, Kind, Name, Source, Run, Task, KeyName string
	Members                                                                       []Member
	Budget                                                                        int
	Confirm, SaveTeam                                                             bool
	Watch                                                                         []string
}
type server struct {
	ledger    Ledger
	profile   *Profile
	memory    *memorySnapshot
	memoryErr error
	base      string
	projects  map[string]*project
	cursor    int
	jobCursor int
	readonly  bool
	emit      func(object) error
}

func (s *server) project(q request) (*project, error) {
	if !filepath.IsAbs(q.Dir) || !samePath(q.Dir) {
		return nil, errors.New("请重新授权项目目录")
	}
	key := hash(filepath.Base(s.base) + "|" + pathKey(q.Dir))
	if p := s.projects[key]; p != nil {
		return p, nil
	}
	p, e := openProject(s.base, q.Dir, key)
	if e == nil {
		s.projects[key] = p
		p.profile = s.profile
	}
	return p, e
}
func (s *server) sync() (*pipe, error) {
	for _, p := range s.projects {
		if e := p.save(); e != nil {
			return nil, e
		}
	}
	c, err := dial()
	var rows []terminal
	if err == nil {
		rows, err = c.list()
	}
	if err != nil && c != nil {
		c.Close()
		c = nil
	}
	for _, p := range s.projects {
		if err != nil {
			p.problem = err.Error()
			clear(p.leases)
			p.collect(nil)
		} else {
			p.refresh(c, rows)
			p.jobs = map[string]bool{}
			for _, t := range rows {
				if t.Labels["kw_scope"] == p.Key && t.State == "live" {
					p.jobs[t.Labels["kw_job"]] = true
				}
			}
			p.collect(p.jobs)
		}
		if e := p.save(); e != nil {
			if c != nil {
				c.Close()
			}
			return nil, e
		}
	}
	return c, nil
}
func (p *project) liveJob(id string) bool { return p.jobs[id] }

func (s *server) execute(p *project, c *pipe, q request) (any, error) {
	v := p.Panes[q.Panel]
	switch q.Op {
	case "run.result":
		r := p.find(q.Run)
		if r == nil || !r.Remote || len(r.Tasks) != 1 || p.Seen[q.Key].Target != q.Run {
			return nil, errors.New("未找到对应的手机任务")
		}
		t := r.Tasks[0]
		reply := ""
		if a := last(t); a != nil && (t.Status == "review" || t.Status == "accepted") {
			reply = clip(a.Reply, 1200)
		}
		return object{"status": t.Status, "reply": reply}, nil
	case "attach":
		return object{"ok": true}, nil
	case "view":
		held := object{}
		screens := object{}
		for id, l := range p.leases {
			if l.Until > now() {
				held[id] = l.Client == q.Client
			}
		}
		for i, id := range q.Watch {
			if i >= 2 || c == nil {
				break
			}
			x := p.Panes[id]
			if x == nil || x.Address == "" || x.Status == "missing" || x.Status == "changed" {
				continue
			}
			if text, e := c.screen(x, p.dir); e == nil {
				screens[id] = text
			}
		}
		return object{"state": p.State, "online": c != nil, "version": p.version, "error": p.problem, "screens": screens, "held": held, "keework": s.emit != nil, "codex": codex() != "", "readonly": s.readonly, "directory": p.dir, "roles": s.profile.Roles, "policy": s.profile.Policy}, nil
	case "release":
		for id, l := range p.leases {
			if l.Client == q.Client && (id == q.Panel || q.Panel == "") {
				delete(p.leases, id)
			}
		}
		return object{"ok": true}, nil
	}
	if s.readonly {
		return nil, errors.New("协作中心处于只读模式")
	}
	if q.Op == "control" {
		if c == nil || v == nil || v.Mode == "agent" {
			return nil, errors.New("无法接管此终端")
		}
		if _, e := c.verify(v, p.dir, true); e != nil {
			return nil, e
		}
		if l := p.leases[v.ID]; l.Until > now() && l.Client != q.Client {
			return nil, errors.New("另一个窗口正在控制该终端")
		}
		if !q.Confirm && !p.owned(v, q.Client) {
			return nil, errors.New("需要明确接管终端")
		}
		p.leases[v.ID] = Lease{q.Client, now() + 90000}
		return object{"ok": true}, nil
	}
	if !validID.MatchString(q.Key) {
		return nil, errors.New("缺少有效的请求编号")
	}
	payload := q
	payload.ID = ""
	payload.Client = ""
	data, _ := json.Marshal(payload)
	signature := hash(string(data))
	if rec, ok := p.Seen[q.Key]; ok {
		if rec.Signature != signature {
			return nil, errors.New("请求编号已用于不同操作")
		}
		if rec.Target == "pending" {
			return nil, errors.New("上次投递尚未确认，请先核对原终端，未重复发送")
		}
		return object{"id": rec.Target, "replay": true}, nil
	}
	target := ""
	r := p.find(q.Run)
	switch q.Op {
	case "create":
		name := strings.TrimSpace(clip(q.Name, 42))
		if name == "" {
			return nil, errors.New("请填写会话名")
		}
		v = &Pane{ID: uid(), Name: name, Mode: q.Kind, Status: "idle", Updated: now()}
		switch v.Mode {
		case "shell":
			if c == nil {
				return nil, errors.New(p.problem)
			}
			v.Core = c.id
			v.Status = "starting"
			p.Panes[v.ID] = v
			p.Seen[q.Key] = Receipt{signature, "pending"}
			p.dirty = true
			if e := p.save(); e != nil {
				return nil, e
			}
			t, e := c.run(p.dir, shell(), name, map[string]string{"kw_scope": p.Key, "kw_pane": v.ID})
			if e != nil {
				return nil, e
			}
			p.bind(v, t)
			v.Status = t.phase()
		case "agent":
			if err := s.bindAgent(v, c, false); err != nil {
				return nil, err
			}
			p.Panes[v.ID] = v
		default:
			return nil, errors.New("请选择托管助手或终端")
		}
		target = v.ID
		p.event("create", "", v.ID, name)
	case "send", "key", "kill":
		if c == nil || v == nil || v.Mode == "agent" || !p.owned(v, q.Client) {
			return nil, errors.New("请先接管当前终端")
		}
		_, e := c.verify(v, p.dir, true)
		if e != nil {
			return nil, e
		}
		args := object{"terminal": v.Address}
		method := "terminal.send"
		switch q.Op {
		case "send":
			if strings.TrimSpace(q.Text) == "" || len(q.Text) > 12000 || strings.ContainsAny(q.Text, "\x00\x1b") {
				return nil, errors.New("请输入有效内容")
			}
			args["text"] = q.Text
		case "kill":
			if v.Mode != "shell" || !q.Confirm {
				return nil, errors.New("仅能结束本项目新建的终端")
			}
			method = "terminal.kill"
		case "key":
			switch q.KeyName {
			case "up", "down", "left", "right", "tab", "enter", "esc", "ctrl+c":
			default:
				return nil, errors.New("不支持的按键")
			}
			args["keys"] = []string{q.KeyName}
			method = "terminal.keys"
		}
		p.Seen[q.Key] = Receipt{signature, "pending"}
		p.dirty = true
		if e := p.save(); e != nil {
			return nil, e
		}
		if e := c.call(method, args, nil); e != nil {
			return nil, e
		}
		target = v.ID
		if q.Op == "kill" {
			delete(p.leases, v.ID)
		}
		// Terminal input can contain secrets. Only keep a delivery receipt.
		p.event(q.Op, "", target, v.Name)
	case "plan":
		if q.Remote && (s.profile.Personal.RemoteOff || q.Autonomous || q.SaveTeam || q.Budget != 1 || len(q.Members) != 1 || q.Members[0].Pane != "new" || q.Members[0].ProfileID != "" || q.Members[0].Artifact != "") {
			return nil, errors.New("未允许此手机任务执行")
		}

		if !s.profile.Policy.Managed {
			return nil, errors.New("请在设置中开启托管助手")
		}
		var created []*Pane
		if q.SaveTeam && strings.TrimSpace(q.Name) == "" {
			return nil, errors.New("请填写常驻小队名称")
		}
		for i, m := range q.Members {
			if m.Pane != "new" {
				if err := s.checkAgent(p.Panes[m.Pane], c); err != nil {
					return nil, err
				}
				continue
			}
			id := uid()
			pane := &Pane{ID: id, Name: clip(m.Role, 40), Status: "idle", Mode: "agent", Updated: now()}
			if err := s.bindAgent(pane, c, q.Remote); err != nil {
				return nil, err
			}
			created = append(created, pane)
			q.Members[i].Pane = id
		}
		for _, pane := range created {
			p.Panes[pane.ID] = pane
		}
		run, e := p.plan(q)
		if e != nil {
			for _, pane := range created {
				delete(p.Panes, pane.ID)
			}
			return nil, e
		}
		if q.SaveTeam {
			if run.Team == "" {
				return nil, errors.New("请填写常驻小队名称")
			}
			team := Team{uid(), run.Team, q.Members, q.Budget}
			p.Teams = append(p.Teams, team)
		}
		p.Runs = append(p.Runs, run)
		target = run.ID
		p.event("plan", run.ID, run.Lead, run.Goal)
	case "wake", "synthesize":
		if !s.profile.Policy.Managed {
			return nil, errors.New("托管助手已关闭")
		}
		if r != nil {
			id := q.Panel
			if q.Op == "synthesize" {
				id = r.Lead
			}
			if e := s.checkAgent(p.Panes[id], c); e != nil {
				return nil, e
			}
		}
		if e := p.follow(r, q); e != nil {
			return nil, e
		}
		target = r.ID
	case "note":
		if r == nil || strings.TrimSpace(q.Text) == "" || len(q.Text) > 4000 {
			return nil, errors.New("请选择工作并填写留言")
		}
		if q.Panel != "" {
			valid := false
			for _, t := range r.Tasks {
				if t.Pane == q.Panel {
					valid = true
				}
			}
			if !valid {
				return nil, errors.New("接收者不在本次分工内")
			}
		}
		target = r.ID
		p.event("note", r.ID, q.Panel, q.Text)
	case "pause", "resume":
		if r == nil {
			return nil, errors.New("请先选择任务")
		}
		r.Paused = q.Op == "pause"
		target = r.ID
		p.event(q.Op, r.ID, "", r.Goal)
	case "accept", "reject", "retry", "stop", "resolve":
		if r == nil {
			return nil, errors.New("任务不存在")
		}
		t := findTask(r, q.Task)
		if q.Op == "retry" && t != nil {
			if err := s.checkAgent(p.Panes[t.Pane], c); err != nil {
				return nil, err
			}
		}
		if e := p.change(r, t, q); e != nil {
			return nil, e
		}
		if q.Op == "stop" && t.Status == "stopping" && p.managed[last(t).ID] && s.emit != nil {
			if err := s.emit(object{"event": "keework.stop", "job": last(t).ID}); err != nil {
				return nil, err
			}
		}
		target = r.ID
	default:
		return nil, errors.New("未知的协作操作")
	}
	p.Seen[q.Key] = Receipt{signature, target}
	p.dirty = true
	if e := p.save(); e != nil {
		return nil, e
	}
	return object{"id": target}, nil
}
func (s *server) handle(q request) (any, error) {
	if q.Op == "framework.info" {
		return json.RawMessage(keeworkOrigin), nil
	}
	if q.Op == "managed.result" {
		return s.managedResult(q)
	}
	if !validID.MatchString(q.Client) {
		return nil, errors.New("视图编号无效")
	}
	p, e := s.project(q)
	if e != nil {
		return nil, e
	}
	if q.Op == "resume.list" {
		return s.resumable(), nil
	}
	if q.Op == "remote.start" {
		if !q.Confirm || strings.TrimSpace(q.Text) == "" || sensitive.MatchString(q.Text) {
			return nil, errors.New("请核对手机任务并移除敏感字段")
		}
		q = request{Op: "plan", Key: q.Key, Client: q.Client, Dir: q.Dir, Text: q.Text, Remote: true, Budget: 1, Name: "手机任务", Members: []Member{{Pane: "new", Role: "只读助手", Brief: "根据目标在获准项目中核对信息，给出简短答复", Check: "说明结论、依据和无法验证的部分，保护本地隐私"}}}
	}
	if q.Op == "pricing" {
		return pricing(q.Text)
	}
	if q.Op == "prefs.savings" || q.Op == "compress" {
		return s.savings(q)
	}
	if strings.HasPrefix(q.Op, "agent.") {
		return s.personal(q)
	}
	if strings.HasPrefix(q.Op, "prefs.") {
		return s.preferences(q, p.Key)
	}
	if q.Op == "observe" || q.Op == "lookup" {
		return p.native(q, s.readonly)
	}
	c, e := s.sync()
	if e != nil {
		return nil, e
	}
	if c != nil {
		defer c.Close()
	}
	out, e := s.execute(p, c, q)
	if e == nil && (c != nil || s.emit != nil) {
		e = s.schedule(c)
	}
	return out, e
}
func (s *server) tick() {
	for _, p := range s.projects {
		for _, r := range p.Runs {
			for _, t := range r.Tasks {
				ready := r.Autonomous && !r.Paused && !t.Summary && t.Status == "review" && t.Artifact == "" && t.Resource == "" && s.profile.Policy.Managed && s.profile.Policy.Delegate
				if ready || pending(t) || (!r.Paused && t.Status == "queued" && r.Used < r.Budget) {
					c, e := s.sync()
					if e == nil && (c != nil || s.emit != nil) {
						if c != nil {
							defer c.Close()
						}
						if e = s.schedule(c); e != nil {
							fmt.Fprintln(os.Stderr, e)
						}
					}
					return
				}
			}
		}
	}
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "--provenance" {
		fmt.Println(keeworkOrigin)
		return
	}
	if len(os.Args) != 3 {
		os.Exit(2)
	}
	if os.Args[1] == "worker" {
		os.Exit(worker(os.Args[2]))
	}
	if os.Args[1] == "session-host" && filepath.IsAbs(os.Args[2]) {
		os.Exit(serveSessionHost(os.Args[2]))
	}
	if os.Args[1] != "serve" || !filepath.IsAbs(os.Args[2]) {
		os.Exit(2)
	}
	s := server{base: os.Args[2], projects: map[string]*project{}, readonly: os.Getenv("KEEWORK_CENTER_READONLY") == "1"}
	if os.MkdirAll(s.base, 0700) != nil {
		os.Exit(3)
	}
	lock, e := lockStore(filepath.Join(s.base, "writer.lock"))
	if e != nil {
		os.Exit(4)
	}
	defer lock.Close()
	defer closeSessionHost()
	if err := s.loadProfile(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	s.profile.Personal.interrupt()
	if s.loadLedger() != nil {
		s.ledger = Ledger{Days: map[string]map[string]Counts{}}
	}
	s.daily(time.Now())
	requests := make(chan request, 32)
	go func() {
		defer close(requests)
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 65536), 512<<10)
		for sc.Scan() {
			var q request
			if json.Unmarshal(sc.Bytes(), &q) == nil {
				requests <- q
			} else {
				requests <- request{}
			}
		}
	}()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	enc := json.NewEncoder(os.Stdout)
	if os.Getenv("KEEWORK_TEAM_BRIDGE") == "1" && !s.readonly {
		s.emit = func(frame object) error { return enc.Encode(frame) }
	}
	for {
		select {
		case <-tick.C:
			s.daily(time.Now())
			s.tick()
		case q, ok := <-requests:
			if !ok {
				return
			}
			value, e := s.handle(q)
			res := object{"id": q.ID, "data": value}
			if e != nil {
				res["error"] = e.Error()
			}
			if enc.Encode(res) != nil {
				return
			}
		}
	}
}
