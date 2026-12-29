// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-430264deded23c9d8cbc1985

package main

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func teamFixture(t *testing.T) (*server, *project, *Run) {
	t.Helper()
	s := &server{profile: defaults(), base: t.TempDir(), projects: map[string]*project{}}
	dir, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.project(request{Dir: dir})
	if e != nil {
		t.Fatal(e)
	}
	var team []Member
	for i, id := range []string{"aa", "bb"} {
		p.Panes[id] = &Pane{ID: id, Mode: "agent"}
		team = append(team, Member{Pane: id, Role: id, ProfileID: s.profile.Roles[i].ID, Brief: "核对", Check: "结论"})
	}
	r, e := p.plan(request{Autonomous: true, Budget: 4, Text: "测试", Members: team})
	if e != nil {
		t.Fatal(e)
	}
	p.Runs = append(p.Runs, r)
	return s, p, r
}
func submit(t *Task, r *Run, text string) {
	t.Status = "review"
	t.Tries = append(t.Tries, Attempt{ID: uid(), Reply: text, Status: "review"})
	r.Used++
}
func TestAutonomousRouteAndRecovery(t *testing.T) {
	s, p, r := teamFixture(t)
	submit(r.Tasks[0], r, "结论 A\nKW_SEND {\"to\":2,\"message\":\"逐项核对证据\",\"delegate\":true}")
	r.Paused = true
	p.advance(r)
	if len(r.Messages) != 0 {
		t.Fatal("paused task routed")
	}
	r.Paused = false
	p.advance(r)
	p.advance(r)
	if len(r.Messages) != 1 || len(r.Tasks) != 3 || remaining(r) != 0 || r.Tasks[2].After != 1 {
		t.Fatal("handoff not durable or duplicate")
	}
	if strings.Contains(p.prompt(r, r.Tasks[0]), "逐项核对证据") || !strings.Contains(p.prompt(r, r.Tasks[2]), "结论 A") {
		t.Fatal("cross-pane boundaries")
	}
	if p.follow(r, request{Op: "wake", Panel: "bb", Text: "one more"}) == nil {
		t.Fatal("summary reservation taken")
	}
	if e := p.save(); e != nil {
		t.Fatal(e)
	}
	dirs := s.resumable()
	if len(dirs) != 1 || dirs[0] != p.dir {
		t.Fatal(dirs)
	}
	s.projects = map[string]*project{}
	p, e := s.project(request{Dir: p.dir})
	if e != nil {
		t.Fatal(e)
	}
	r = p.Runs[0]
	submit(r.Tasks[1], r, "结论 B\nKW_SEND {\"to\":1,\"message\":\"超预算\",\"delegate\":true}")
	submit(r.Tasks[2], r, "补充证据")
	p.advance(r)
	p.advance(r)
	if len(r.Tasks) != 4 || !r.Tasks[3].Summary || !strings.Contains(p.prompt(r, r.Tasks[3]), "补充证据") || len(r.Messages) != 1 {
		t.Fatal("summary count, contents or cap")
	}
	submit(r.Tasks[3], r, "汇总报告")
	p.advance(r)
	if r.Tasks[3].Status != "review" || r.Used != r.Budget {
		t.Fatal("final report must await acceptance")
	}
}
func TestAutonomyBoundaries(t *testing.T) {
	s, p, r := teamFixture(t)
	s.profile.Roles[0].Targets = nil
	submit(r.Tasks[0], r, "A\nKW_SEND {\"to\":2,\"message\":\"测试\",\"delegate\":true}")
	r.Tasks[1].Artifact = "x"
	submit(r.Tasks[1], r, "B")
	p.advance(r)
	if len(r.Messages) != 0 || r.Tasks[1].Status != "review" {
		t.Fatal("role or artifact gate bypass")
	}
	if e := p.change(r, r.Tasks[1], request{Op: "accept"}); e == nil {
		t.Fatal("missing file")
	}
	os.WriteFile(filepath.Join(p.dir, "x"), []byte("file"), 0600)
	if e := p.change(r, r.Tasks[1], request{Op: "accept"}); e != nil {
		t.Fatal(e)
	}
	p.advance(r)
	if len(r.Tasks) != 3 {
		t.Fatal("manual gate")
	}
}
func TestCostClaimAndSettlement(t *testing.T) {
	s := &server{base: t.TempDir(), profile: defaults()}
	p := &s.profile.Personal
	p.Forward = true
	p.Cap = 4000
	p.Rates = []Rate{{"p/m", 2, 1, 4}}
	q := request{Op: "agent.claim", Kind: "wechat", Key: uid(), Meter: Meter{Model: "p/m", Input: 1000, Output: 300}}
	if _, e := s.personal(q); e != nil || p.Held != 3200 {
		t.Fatal(e, p.Held)
	}
	id := q.Key
	q.Key = uid()
	if _, e := s.personal(q); e == nil {
		t.Fatal("parallel overdraw")
	}
	p.Rates[0].Input = 3
	finish := request{Op: "agent.finish", Key: id, Confirm: true, Meter: Meter{Model: "p/m", Reported: true, Input: 500, Cached: 150, Output: 60}}
	for range 2 {
		if _, e := s.personal(finish); e != nil {
			t.Fatal(e)
		}
	}
	if p.Held != 0 || p.Spent != 1090 || p.Used != 1 {
		t.Fatal(*p)
	}
	q.Meter.Model = "unknown"
	if _, e := s.personal(q); e == nil {
		t.Fatal("unpriced admitted")
	}
	q.Meter = Meter{Model: "p/m", Input: 100, Output: 100}
	if _, e := s.personal(q); e != nil {
		t.Fatal(e)
	}
	if _, e := s.personal(request{Op: "agent.finish", Key: q.Key}); e != nil || p.Held != 700 {
		t.Fatal("unknown charge must retain hold")
	}
	if e := s.loadProfile(); e != nil || s.profile.Personal.Held != 700 {
		t.Fatal("recovery", e)
	}
}
func TestScheduledApproval(t *testing.T) {
	s := &server{base: t.TempDir(), profile: defaults()}
	p := &s.profile.Personal
	at := time.Now()
	if _, e := s.personal(request{Op: "agent.job", Confirm: true, Alarm: Alarm{Ask: true, Daily: true, Due: at.UnixMilli(), Text: "文字内容", Model: "foo"}}); e != nil {
		t.Fatal(e)
	}
	if s.due(at.UnixMilli()) != nil {
		t.Fatal("approval was not granted")
	}
	id := p.Jobs[0].ID
	if _, e := s.personal(request{Op: "agent.review", Task: id, Kind: "allow", Confirm: true}); e != nil {
		t.Fatal(e)
	}
	q := request{Op: "agent.claim", Kind: "schedule", Task: id, Key: uid(), Meter: Meter{Model: "foo"}}
	if _, e := s.personal(q); e != nil {
		t.Fatal(e)
	}
	key := q.Key
	q.Key = uid()
	if _, e := s.personal(q); e == nil {
		t.Fatal("duplicate work")
	}
	if _, e := s.personal(request{Op: "agent.finish", Key: key, Confirm: true, Text: "结果"}); e != nil {
		t.Fatal(e)
	}
	if p.Jobs[0].State != "approval" || p.Jobs[0].Due <= at.UnixMilli() || p.Jobs[0].Last != "结果" {
		t.Fatal("next cycle")
	}
}
func vec(x, y float32) string {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b, math.Float32bits(x))
	binary.LittleEndian.PutUint32(b[4:], math.Float32bits(y))
	return base64.StdEncoding.EncodeToString(b)
}
func TestScopedSearchAndRecipes(t *testing.T) {
	s := &server{profile: defaults(), base: t.TempDir()}
	p := s.profile
	p.Policy.Enabled = true
	p.Policy.Reuse = true
	p.Policy.Endpoint = "p"
	p.Policy.Embedding = "m"
	for _, v := range []string{"售后半年", "我喜欢清晨的蓝调", "我喜欢清晨的蓝调音乐", "价钱1.2", "价钱12"} {
		if err := p.add(v, "a", "manual"); err != nil {
			t.Fatal(err)
		}
	}
	p.add("售后半年", "b", "manual")
	if len(p.Notes) != 6 || len(p.matches("a", "保修多久", true)) != 1 {
		t.Fatal("local search")
	}
	if p.inputs("a", request{Text: "password=xxx"}) != nil {
		t.Fatal("sensitive query")
	}
	id := p.Notes[1].ID
	scores := p.scoreVectors("a", VectorPacket{Source: "p/m", Query: vec(0, 1), Docs: map[string]string{id: vec(0, 3), p.Notes[5].ID: vec(0, 1)}})
	if len(scores) != 1 || p.scored("a", "音乐推荐", false, scores)[0].ID != id {
		t.Fatal("bad vector rank or scope")
	}
	if len(p.suggestions("a")) != 1 {
		t.Fatal("duplicate candidates", p.suggestions("a"))
	}
	if e := p.consolidate(request{Panel: id, Ref: p.Notes[2].ID, Confirm: true, Text: "合并结论"}, "a"); e != nil || p.Notes[1].Archived == 0 || p.Notes[2].Archived == 0 {
		t.Fatal("merge")
	}
	p.Skills = []Recipe{{Scope: "a", Approved: true, Title: "发货建议", Trigger: "物流费用", Steps: "列出明细"}}
	if len(p.procedures("a", "运费")) != 1 || len(p.procedures("b", "@发货建议")) != 0 {
		t.Fatal("skill routing")
	}
}

func TestCompactStructuredAndDiagnosticOutput(t *testing.T) {
	cfg := defaults().Policy
	raw := strings.Repeat(" ", 300) + "{ \"big\": 9007199254740993, \"msg\": \"a  b\" }"
	if got := shrink(raw, "shell", cfg); got != "{\"big\":9007199254740993,\"msg\":\"a  b\"}" {
		t.Fatal(got)
	}
	cfg.CompactJSON = false
	if shrink(raw, "shell", cfg) != raw {
		t.Fatal("compact disabled")
	}
	cfg.FoldLogs = true
	cfg.LogLimit = 500
	log := "start\n"
	for i := range 135 {
		log += hash(string(rune(i+50))) + "\n"
		if i == 70 {
			log += "ERROR useful trace\n"
		}
	}
	log += "end"
	out := shrink(log, "log", cfg)
	if len(out) >= len(log) || !strings.Contains(out, "ERROR useful trace") || !strings.HasPrefix(out, "start") || !strings.HasSuffix(out, "end") {
		t.Fatal("lost diagnostic")
	}
}

func TestRevokeWhileWaiting(t *testing.T) {
	s, p, r := teamFixture(t)
	submit(r.Tasks[0], r, "已核对\nKW_SEND {\"to\":2,\"message\":\"补充证据\",\"delegate\":true}")
	p.advance(r)
	if len(r.Tasks) != 3 || !p.authorizedHandoff(r, r.Tasks[2]) {
		t.Fatal("valid handoff refused")
	}
	s.profile.Roles[0].Targets = nil
	if p.authorizedHandoff(r, r.Tasks[2]) {
		t.Fatal("revoked handoff dispatched")
	}
}
func TestRotateDueJobs(t *testing.T) {
	s := &server{profile: defaults()}
	p := &s.profile.Personal
	p.Jobs = []Alarm{{ID: "no-price", State: "ready"}, {ID: "paused", State: "approval"}, {ID: "check", State: "ready"}}
	for _, id := range []string{"no-price", "check", "no-price"} {
		if j := s.due(100); j == nil || j.ID != id {
			t.Fatal("blocked by earlier job", j)
		}
	}
}
