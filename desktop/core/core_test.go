// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-a2be0e837f4ff94cbf2869a4

package main

import (
	"strings"
	"testing"
	"time"
)

func TestPlanBudgetAndLease(t *testing.T) {
	base, dir := t.TempDir(), t.TempDir()
	p, err := openProject(base, dir, hash(dir))
	if err != nil {
		t.Fatal(err)
	}
	p.profile = defaults()
	a := &Pane{ID: "a", Mode: "agent"}
	p.Panes[a.ID] = a
	m := Member{Pane: "a", Role: "review", Brief: "review", Check: "cite evidence"}
	q := request{Budget: 2, Text: "Review the plan", Members: []Member{m, m}}
	q.Members[1].After = 1
	r, err := p.plan(q)
	if err != nil {
		t.Fatal(err)
	}
	if remaining(r) != 0 || p.follow(r, request{Op: "synthesize"}) == nil {
		t.Fatal("promised reviewer slot spent")
	}
	r.Budget++
	if p.follow(r, request{Op: "synthesize"}) == nil {
		t.Fatal("premature summary")
	}
	q.Members[0].After = 2
	if _, err = p.plan(q); err == nil {
		t.Fatal("forward dependency")
	}
	q.Members[0].After = 0
	q.Members[0].Artifact = "../outside"
	if _, err = p.plan(q); err == nil {
		t.Fatal("escaped project")
	}
	p.leases["a"] = Lease{"editor", now() + 60000}
	if !p.owned(a, "editor") || p.owned(a, "visitor") {
		t.Fatal("lease owner")
	}
	p.Runs = append(p.Runs, r)
	p.event("queue", r.ID, "a", "queued")
	if err = p.save(); err != nil {
		t.Fatal(err)
	}
	p, err = openProject(base, dir, hash(dir))
	if err != nil || p.find(r.ID) == nil || p.Seq != 1 || p.owned(a, "editor") {
		t.Fatal("state should persist without control", err)
	}
}
func TestPreferencesScopedAndReversible(t *testing.T) {
	p := defaults()
	if len(p.Roles) != 7 || p.capture("a", "请记住我喜欢中文", nil) {
		t.Fatal("defaults")
	}
	p.Policy.Enabled = true
	for _, scope := range []string{"a", "a", "b"} {
		if err := p.add("绣花机售后半年", scope, "auto"); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.Notes) != 2 || len(p.matches("a", "绣花机售后", true)) != 1 || len(p.matches("c", "绣花机售后", true)) != 0 {
		t.Fatal("scope or dedup")
	}
	p.Policy.Extract = true
	p.capture("a", "核实方案", []string{"read", "fetch", "write", "review", "read"})
	if len(p.Skills) != 1 || p.Skills[0].Approved {
		t.Fatal("new recipes should require review")
	}
	at := time.Now().AddDate(0, 0, 32)
	if p.cycle(at, "preview", true).Expired != 2 || p.Notes[0].Archived != 0 {
		t.Fatal("preview mutated notes")
	}
	p.cycle(at, "manual", false)
	if len(p.matches("a", "绣花机", true)) != 0 || len(p.Notes) != 2 {
		t.Fatal("archive")
	}
}
func TestWechatPrivateGrant(t *testing.T) {
	s := &server{base: t.TempDir(), profile: defaults()}
	scope := strings.Repeat("a", 64)
	grant := request{Op: "agent.wechatOwner", Kind: "wechat", Confirm: true, KeyName: scope}
	if _, err := s.personal(grant); err != nil {
		t.Fatal(err)
	}
	if err := s.loadProfile(); err != nil {
		t.Fatal(err)
	}
	p := &s.profile.Personal
	if p.Forward || p.WechatOwner != scope || p.WechatSince <= 0 {
		t.Fatal("private opt-in not persisted independently")
	}
	p.Limit = 1
	q := request{Kind: "wechat", Key: uid(), Source: "wechat-owner", KeyName: scope}
	for _, alter := range []func(*request){
		func(r *request) { r.Kind = "wecom" }, func(r *request) { r.Kind = "feishu" },
		func(r *request) { r.KeyName = "" }, func(r *request) { r.Source = "" },
		func(r *request) { r.Task = "x" }, func(r *request) { r.Remote = true },
	} {
		other := q
		alter(&other)
		if p.reserve(other, time.Now()) == nil {
			t.Fatal("scope escaped")
		}
	}
	if err := p.reserve(q, time.Now()); err != nil {
		t.Fatal(err)
	}
	q.Key = uid()
	if p.reserve(q, time.Now()) == nil {
		t.Fatal("quota bypass")
	}
}
func TestUsageSurvivesReload(t *testing.T) {
	s := &server{base: t.TempDir(), profile: defaults()}
	if err := s.loadLedger(); err != nil {
		t.Fatal(err)
	}
	s.profile.Personal.Limit = 1
	claim := request{Op: "agent.claim", Kind: "wechat", Key: "sample001"}
	if _, err := s.personal(claim); err == nil {
		t.Fatal("channel access without opt-in")
	}
	s.profile.Personal.Forward = true
	if _, err := s.personal(claim); err != nil {
		t.Fatal(err)
	}
	q := request{Op: "compress", Key: hash("cmd"), Name: "node", Text: strings.Repeat("repeat command output\n", 200) + "FAIL at 23"}
	for i := 0; i < 2; i++ {
		out, err := s.savings(q)
		if err != nil {
			t.Fatal(err)
		}
		got := out.(object)["output"].(string)
		if !strings.Contains(got, "FAIL at 23") || len(got) >= len(q.Text) {
			t.Fatal("diagnostic lost")
		}
		if err := s.loadLedger(); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.ledger.Recent) != 1 {
		t.Fatal("counted replay")
	}
	if err := s.loadProfile(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.personal(claim); err == nil {
		t.Fatal("replayed message")
	}
	claim.Key = "sample002"
	if _, err := s.personal(claim); err == nil {
		t.Fatal("budget exceeded")
	}
}

func TestPricePreview(t *testing.T) {
	out, e := pricing(`{"cost":14000,"prices":[15000,16000]}`)
	if e != nil {
		t.Fatal(e)
	}
	r := out.(object)["rows"].([]PriceRow)
	if r[0].Spread != 1000 || r[1].Spread != 2000 || r[1].Percent != 12.5 {
		t.Fatal(r)
	}
	for _, bad := range []string{`{}`, `{"cost":123,"prices":[0]}`, `{"cost":56.999,"prices":[57]}`} {
		if _, e := pricing(bad); e == nil {
			t.Fatal("accepted invalid input", bad)
		}
	}
}
