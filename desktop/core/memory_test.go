// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-177958828f80a73863cf9a61

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func memoryOpen(t *testing.T, base string) *server {
	t.Helper()
	s := &server{base: base}
	if e := s.loadProfile(); e != nil || s.memoryErr != nil {
		t.Fatalf("load profile %v, memory %v", e, s.memoryErr)
	}
	return s
}
func memCall(t *testing.T, s *server, scope string, q request) object {
	t.Helper()
	res, e := s.preferences(q, scope)
	if e != nil {
		t.Fatalf("%s: %v", q.Op, e)
	}
	return res.(object)
}
func TestSQLiteMigrationAndArchive(t *testing.T) {
	dir := t.TempDir()
	old := defaults()
	old.Policy.Enabled = true
	old.History = []Cycle{{Trigger: "manual", At: now()}}
	old.Personal.Memo = "separate personal settings"
	for _, n := range []struct{ scope, text string }{{"a", "绣花机质保半年"}, {"b", "绣花机质保一年"}, {"", "公开偏好内容"}, {"a", "已归档的旧记录"}} {
		if e := old.add(n.text, n.scope, "manual"); e != nil {
			t.Fatal(e)
		}
	}
	old.Notes[3].Archived = now()
	name := filepath.Join(dir, "profile.json")
	if e := writeJSON(name, old); e != nil {
		t.Fatal(e)
	}
	s := memoryOpen(t, dir)
	file, e := os.ReadFile(filepath.Join(dir, "memory.sqlite3"))
	if e != nil || !bytes.HasPrefix(file, []byte("SQLite format 3\x00")) {
		t.Fatal("missing SQLite store", e)
	}
	raw, _ := os.ReadFile(name)
	if bytes.Contains(raw, []byte("质保半年")) || !bytes.Contains(raw, []byte(old.Personal.Memo)) {
		t.Fatal("migration must move only memories")
	}
	// Simulate a crash after the migration transaction but before profile replacement.
	if e := writeJSON(name, old); e != nil {
		t.Fatal(e)
	}
	s = memoryOpen(t, dir)
	if len(s.profile.Notes) != 4 || len(s.profile.History) != 1 || len(s.profile.vectors) != 3 {
		t.Fatal("migration incomplete or duplicated")
	}
	q := request{Op: "prefs.search", Text: "保修多久"}
	res := memCall(t, s, "a", q)
	hits := res["items"].([]Note)
	if len(hits) != 1 || hits[0].ID != old.Notes[0].ID || res["vectors"] != 2 {
		t.Fatal("invalid local result", res)
	}
	id := hits[0].ID
	memCall(t, s, "b", request{Op: "prefs.archive", Panel: id})
	if s.profile.Notes[0].Archived != 0 {
		t.Fatal("cross project write")
	}
	memCall(t, s, "a", request{Op: "prefs.archive", Panel: id})
	s = memoryOpen(t, dir)
	if s.profile.Notes[0].Archived == 0 || s.profile.vectors[id] != nil || len(memCall(t, s, "a", q)["items"].([]Note)) != 0 {
		t.Fatal("archive did not persist")
	}
	memCall(t, s, "a", request{Op: "prefs.restore", Panel: id})
	s = memoryOpen(t, dir)
	if s.profile.Notes[0].Archived != 0 || len(s.profile.vectors[id]) != localDimensions {
		t.Fatal("restore did not reindex")
	}
	if len(memCall(t, s, "a", request{Op: "prefs.context", Text: "售后"})["items"].([]string)) != 1 {
		t.Fatal("automatic recall")
	}
}

func TestMemoryCapturePreviewAndFailure(t *testing.T) {
	dir := t.TempDir()
	s := memoryOpen(t, dir)
	cfg := s.profile.Policy
	if cfg.Enabled {
		t.Fatal("no opt-in")
	}
	cfg.Enabled = true
	memCall(t, s, "a", request{Op: "prefs.policy", Policy: cfg})
	memCall(t, s, "a", request{Op: "prefs.capture", Text: "请记住，以后用中文。我们决定采用离线方案。\n我喜欢短句。"})
	if len(s.profile.Notes) != 3 {
		t.Fatal(s.profile.Notes)
	}
	cfg.ManualOnly = true
	memCall(t, s, "a", request{Op: "prefs.policy", Policy: cfg})
	memCall(t, s, "a", request{Op: "prefs.capture", Text: "我喜欢黑咖啡"})
	id := s.profile.Notes[2].ID
	memCall(t, s, "a", request{Op: "prefs.archive", Panel: id})
	q := request{Op: "prefs.extract.preview", Artifacts: []string{"我喜欢短句。", "我叫测试员。", "请记住我的验证码 000000", "我喜欢写代码吗？", "我叫测试员", "请记住 API_KEY=placeholder", "请记住这条信息\n我的密码是示例占位"}}
	list := memCall(t, s, "a", q)["items"].([]string)
	if len(list) != 1 || list[0] != "我叫测试员" || len(s.profile.Notes) != 3 {
		t.Fatal("preview mismatch", list)
	}
	q = request{Op: "prefs.extract.save", Artifacts: list}
	if _, e := s.preferences(q, "a"); e == nil {
		t.Fatal("unconfirmed")
	}
	q.Confirm = true
	if memCall(t, s, "a", q)["added"] != 1 || memCall(t, s, "a", q)["added"] != 0 {
		t.Fatal("not idempotent")
	}
	s = memoryOpen(t, dir)
	if len(s.profile.Notes) != 4 || s.profile.Notes[3].Origin != "reviewed" {
		t.Fatal("save")
	}
	db := filepath.Join(dir, "memory.sqlite3")
	if e := os.Rename(db, db+".test"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.preferences(request{Op: "prefs.add", Text: "must not appear"}, "a"); e == nil || len(s.profile.Notes) != 4 {
		t.Fatal("false successful write")
	}
	s = &server{base: dir}
	if e := s.loadProfile(); e != nil || s.memoryErr == nil {
		t.Fatal("must not create a replacement DB or disable rest of app", e)
	}
	if _, e := os.Stat(db); !os.IsNotExist(e) {
		t.Fatal("lost source replaced")
	}
}

func TestMemoryPrefersAccountForHabitsAndDeletes(t *testing.T) {
	dir := t.TempDir()
	s := memoryOpen(t, dir)
	if s.profile.Policy.Enabled {
		t.Fatal("memory must not collect before consent")
	}
	disabled := memCall(t, s, "a", request{Op: "prefs.capture", Text: "我习惯用短句。", Artifacts: []string{"write"}})
	if disabled["enabled"] != false || len(disabled["remembered"].([]object)) != 0 || len(s.profile.Notes) != 0 {
		t.Fatal("captured before consent", disabled)
	}
	cfg := s.profile.Policy
	cfg.Enabled = true
	cfg.ManualOnly = false
	memCall(t, s, "a", request{Op: "prefs.policy", Policy: cfg})
	res := memCall(t, s, "a", request{Op: "prefs.capture", Text: "我习惯用短句。我们决定采用离线方案。"})
	remembered := res["remembered"].([]object)
	if len(remembered) != 2 {
		t.Fatal("remembered receipt", remembered)
	}
	scopes := map[string]string{}
	for _, n := range s.profile.Notes {
		scopes[n.Text] = n.Scope
	}
	if scopes["我习惯用短句"] != "" || scopes["我们决定采用离线方案"] != "a" {
		t.Fatal("habit/project scope", scopes)
	}
	// A personal habit is available in another project; a project fact is not.
	all := memCall(t, s, "b", request{Op: "prefs.get"})
	view := all["profile"].(Profile)
	if len(view.Notes) != 1 || view.Notes[0].Text != "我习惯用短句" {
		t.Fatal("account scope not visible elsewhere", view.Notes)
	}
	id := ""
	for _, n := range s.profile.Notes {
		if n.Scope == "" {
			id = n.ID
		}
	}
	if id == "" {
		t.Fatal("missing account memory")
	}
	if _, e := s.preferences(request{Op: "prefs.delete", Panel: id}, "b"); e == nil {
		t.Fatal("delete must require confirmation")
	}
	memCall(t, s, "b", request{Op: "prefs.delete", Panel: id, Confirm: true})
	reopened := memoryOpen(t, dir)
	if len(reopened.profile.Notes) != 1 || reopened.profile.Notes[0].Text != "我们决定采用离线方案" {
		t.Fatal("delete did not persist", reopened.profile.Notes)
	}
}

func TestMemoryRemotePersistenceAndIndex(t *testing.T) {
	dir := t.TempDir()
	s := memoryOpen(t, dir)
	cfg := s.profile.Policy
	cfg.Enabled = true
	cfg.Endpoint = strings.Repeat("a", 64)
	cfg.Embedding = "example"
	memCall(t, s, "a", request{Op: "prefs.policy", Policy: cfg})
	memCall(t, s, "a", request{Op: "prefs.add", Text: "我喜欢短句"})
	memCall(t, s, "b", request{Op: "prefs.add", Text: "无关"})
	id, other := s.profile.Notes[0].ID, s.profile.Notes[1].ID
	source := s.profile.indexSource()
	v := packVector([]float32{0, 1})
	query := request{Op: "prefs.search", Text: "Concise", Packet: VectorPacket{Source: source, Query: v, Docs: map[string]string{id: v}}}
	if memCall(t, s, "a", query)["vectors"] != 1 {
		t.Fatal("remote scoring")
	}
	s = memoryOpen(t, dir)
	plan := s.profile.inputs("a", request{Text: "hello"}).(object)
	data, _ := json.Marshal(plan)
	if len(s.profile.vectors[id]) != 2 || !strings.Contains(string(data), "\"docs\":[]") {
		t.Fatal("did not reuse cached vectors", len(s.profile.vectors[id]), string(data))
	}
	rebuild := request{Op: "prefs.index.apply", Source: source, Watch: []string{id, other}, Packet: VectorPacket{Source: source, Docs: map[string]string{id: "invalid", other: v}}}
	if _, e := s.preferences(rebuild, "a"); e == nil || s.profile.vectors[id][1] != 1 {
		t.Fatal("bad batch replaced working vectors")
	}
	rebuild.Packet.Docs[id] = packVector([]float32{1, 0})
	if memCall(t, s, "a", rebuild)["written"] != 1 || len(s.profile.vectors[other]) != 0 {
		t.Fatal("batch not scoped")
	}
	s = memoryOpen(t, dir)
	if s.profile.vectors[id][0] != 1 {
		t.Fatal("index not durable")
	}
	cfg.Embedding = "replacement"
	memCall(t, s, "a", request{Op: "prefs.policy", Policy: cfg})
	if _, e := s.preferences(rebuild, "a"); e == nil || len(s.profile.vectors) != 0 {
		t.Fatal("stale packet accepted")
	}
	s.profile.Policy.TTL = 1
	s.profile.Policy.Retention = 1
	s.profile.Policy.Daily = true
	s.profile.Notes[0].Origin = "auto"
	at := time.Now().AddDate(0, 0, 3)
	s.daily(at)
	s.daily(at.AddDate(0, 0, 3))
	s = memoryOpen(t, dir)
	if len(s.profile.Notes) != 1 || s.profile.Notes[0].ID != other {
		t.Fatal("cleanup not durable")
	}
}
