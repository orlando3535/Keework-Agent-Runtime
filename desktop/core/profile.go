// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-a407fba856d5da55f7c155cc

package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Policy struct {
	ManualOnly                                                            bool
	LogLimit                                                              int
	CompactJSON                                                           bool
	Endpoint, Embedding                                                   string
	Reuse                                                                 bool
	Compress, FoldLogs                                                    bool
	Enabled, Recall, Rewrite, Daily, Extract, AutoSave, Managed, Delegate bool
	Limit, Threshold, TTL, Retention, MinTools, Parallel                  int
	Hour                                                                  string
	Disabled                                                              []string
}
type Role struct {
	ID, Name, Goal, Focus, Prompt, Model string
	Active                               bool
	Targets                              []string
}
type Note struct {
	ID, Text, Scope, Origin, Reason string
	Created, Used, Archived         int64
}
type Cycle struct {
	Checked, Duplicates, Expired, Purged int
	At                                   int64
	Trigger                              string
}
type Recipe struct {
	Trigger                 string
	ID, Title, Steps, Scope string
	Approved                bool
}
type Profile struct {
	MemoryDB  int
	vectors   map[string][]float32
	vectorKey string
	Personal  Personal
	Policy    Policy
	Roles     []Role
	Notes     []Note
	History   []Cycle
	Skills    []Recipe
	LastDay   string
}

func defaults() *Profile {
	p := &Profile{Personal: Personal{Limit: 20, Report: true, Soul: "像 ENTP 搭档一样好奇、机敏，直说判断，敢于质疑前提，再给一个能动手验证的办法。闲聊可以风趣，正事说清风险和下一步。"}, Policy: Policy{Compress: true, CompactJSON: true, LogLimit: 3000, Managed: true, Delegate: true, Recall: true, Rewrite: true, Limit: 5, Threshold: 10, TTL: 30, Retention: 0, MinTools: 5, Hour: "03:00", Parallel: 3}}
	for _, x := range [][3]string{
		{"设计师", "核对用户流程、布局和交互细节", "视觉层次、信息密度、可访问性"},
		{"产品经理", "梳理用户目标与优先级，给出验收边界", "用户故事、范围与交付"},
		{"开发工程师", "检查实现和依赖，提出最小可验证的修改", "代码、架构、测试"},
		{"研究员", "核对来源，区分证据和推测", "资料、事实与比较"},
		{"运维", "检查部署条件、失败恢复和可观测性", "构建、发布、回滚"},
		{"规划师", "拆分里程碑，明确分工与前置关系", "计划、依赖与资源"},
		{"评估员", "根据验收标准独立复核，列出反例", "回归、风险与验收"},
	} {
		p.Roles = append(p.Roles, Role{ID: uid(), Name: x[0], Goal: x[1], Focus: x[2], Active: true, Prompt: "以" + x[0] + "的身份工作。" + x[1] + "。说明可验证依据并标注不确定性。"})
	}
	for i := range p.Roles {
		for j, r := range p.Roles {
			if i != j {
				p.Roles[i].Targets = append(p.Roles[i].Targets, r.ID)
			}
		}
	}
	return p
}
func (s *server) saveProfile() error {
	view := *s.profile
	if view.MemoryDB == 1 {
		view.Notes, view.History, view.LastDay = nil, nil, ""
	}
	return writeJSON(filepath.Join(s.base, "profile.json"), &view)
}
func (s *server) loadProfile() error {
	s.profile = defaults()
	err := readJSON(filepath.Join(s.base, "profile.json"), s.profile)
	if err != nil && !os.IsNotExist(err) {
		return errors.New("设置读取失败，原文件已保留")
	}
	migrate := s.profile.MemoryDB == 0
	s.memory, s.memoryErr = nil, nil
	if !s.readonly || !migrate {
		// The old profile stays untouched until the SQLite transaction commits.
		// An interrupted cutover can reopen an already migrated store.
		s.memoryErr = s.openMemory()
		if s.memoryErr == nil && !s.readonly {
			s.memoryErr = s.saveMemory()
			if migrate && s.memoryErr == nil {
				return s.saveProfile()
			}
		}
	}
	if os.IsNotExist(err) && !s.readonly && s.memoryErr == nil {
		return s.saveProfile()
	}
	return nil
}
func normalize(x string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, x)
}
func grams(s string) map[string]bool {
	r := []rune(normalize(s))
	out := map[string]bool{}
	for i := 1; i < len(r); i++ {
		out[string(r[i-1:i+1])] = true
	}
	return out
}
func relevance(a, b string) int {
	a = normalize(a)
	b = normalize(b)
	if a == "" || b == "" {
		return 0
	}
	if strings.Contains(b, a) || strings.Contains(a, b) {
		return 100
	}
	x, y := grams(a), grams(b)
	if len(x)+len(y) == 0 {
		return 0
	}
	n := 0
	for g := range x {
		if y[g] {
			n++
		}
	}
	return n * 200 / (len(x) + len(y))
}

var filler = regexp.MustCompile(`(请问|麻烦你|你还记得|还记得|帮我|可以帮忙|是什么|有没有|怎么|吗|呢)`)

func (p *Profile) matches(scope, query string, auto bool) []Note {
	return p.scored(scope, query, auto, p.searchScores(scope, request{Text: query}))
}
func (p *Profile) scored(scope, query string, auto bool, scores map[string]int) []Note {
	cfg := p.Policy
	if auto && (!cfg.Enabled || !cfg.Recall) {
		return nil
	}
	if cfg.Rewrite {
		query = filler.ReplaceAllString(query, "")
	}
	type hit struct {
		n     *Note
		score int
	}
	mask := concepts(query)
	var hits []hit
	for i := range p.Notes {
		n := &p.Notes[i]
		if n.Archived > 0 || n.Scope != "" && n.Scope != scope {
			continue
		}
		score := max(rank(query, n.Text, mask), scores[n.ID])
		if auto && strings.HasPrefix(n.Text, "我叫") {
			score = max(score, 15)
		}
		if score >= cfg.Threshold && score > 0 {
			hits = append(hits, hit{n, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var list []Note
	for _, h := range hits[:min(len(hits), cfg.Limit)] {
		if auto {
			h.n.Used = now()
		}
		list = append(list, *h.n)
	}
	return list
}

var sensitive = regexp.MustCompile(`(?i)(password|api.?key|authorization|bearer |secret|token[=: ]|sk-[a-z0-9]{8}|密钥|验证码|密码|口令|私钥)`)
var intent = regexp.MustCompile(`^(?:请你?|帮我|麻烦你)?(?:记住|记一下|记得)[：:，, ]*(.+)$`)
var preference = regexp.MustCompile(`^(?:我叫|我的名字是|我(?:习惯|喜欢|不喜欢|偏好|更喜欢|更习惯|通常|一般|平时|经常)|以后请|以后都用|以后叫我|以后(?:回复|回答|说话|写|用(?:中文|简体|繁体|英文))|(?:回复|回答|说话)(?:时|请|都|一律)?(?:用|保持|简短|详细|中文|英文))`)

func (p *Profile) add(text, scope, origin string) error {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 1200 || unsafeNote(text) || normalize(text) == "" {
		return errors.New("请输入 1 至 1200 字的内容，请勿存入凭据或密码")
	}
	for _, n := range p.Notes {
		if n.Archived == 0 && n.Scope == scope && identity(n.Text) == identity(text) {
			return nil
		}
	}
	if len(p.Notes) >= 5000 {
		return errors.New("记忆库已满，请先整理")
	}
	p.Notes = append(p.Notes, Note{uid(), text, scope, origin, "", now(), now(), 0})
	return nil
}
func (p *Profile) capture(scope, text string, tools []string) bool {
	changed := false
	text = strings.TrimSpace(text)
	trigger := clip(text, 120)
	if text == "" || unsafeNote(text) {
		return false
	}
	if p.Policy.Enabled && !p.Policy.ManualOnly {
		for _, fact := range p.candidates(scope, []string{text}, 6) {
			target := scope
			if preference.MatchString(fact) {
				target = ""
			}
			if p.add(fact, target, "auto") == nil {
				changed = true
			}
		}
	}
	if p.Policy.Extract && len(tools) >= p.Policy.MinTools {
		var steps []string
		for _, tool := range tools {
			if refPattern.MatchString(tool) && (len(steps) == 0 || steps[len(steps)-1] != tool) {
				steps = append(steps, tool)
			}
		}
		if len(steps) < 2 {
			return changed
		}
		outline := strings.Join(steps[:min(len(steps), 16)], " → ")
		for _, r := range p.Skills {
			if r.Scope == scope && r.Steps == outline {
				return changed
			}
		}
		p.Skills = append(p.Skills, Recipe{Trigger: trigger, ID: uid(), Title: "工作流程 " + steps[0] + " " + uid()[:4], Steps: outline, Scope: scope, Approved: p.Policy.AutoSave})
		changed = true
	}
	return changed
}

// Reversible by default. Retention zero keeps archives until explicit action.
func (p *Profile) cycle(at time.Time, trigger string, preview bool) Cycle {
	c := Cycle{At: at.UnixMilli(), Trigger: trigger}
	keep := map[string]bool{}
	next := make([]Note, 0, len(p.Notes))
	for _, n := range p.Notes {
		if n.Archived > 0 {
			if p.Policy.Retention > 0 && ageDays(c.At, n.Archived) >= p.Policy.Retention {
				c.Purged++
				continue
			}
		} else {
			c.Checked++
			key := n.Scope + "\x00" + identity(n.Text)
			if n.Origin == "auto" && ageDays(c.At, n.Used) >= p.Policy.TTL {
				n.Reason = "临时记忆过期"
				c.Expired++
			} else if keep[key] {
				n.Reason = "重复"
				c.Duplicates++
			} else {
				keep[key] = true
			}
			if n.Reason != "" {
				n.Archived = c.At
			}
		}
		next = append(next, n)
	}
	if !preview {
		p.Notes = next
		p.LastDay = at.Format("2006-01-02")
		p.History = append([]Cycle{c}, p.History...)
		if len(p.History) > 20 {
			p.History = p.History[:20]
		}
	}
	return c
}
func ageDays(a, b int64) int { return int((a - b) / 86400000) }
func (s *server) daily(at time.Time) {
	p := s.profile
	if s.readonly || s.memoryErr != nil || p == nil || !p.Policy.Enabled || !p.Policy.Daily {
		return
	}
	due, e := time.ParseInLocation("2006-01-02 15:04", at.Format("2006-01-02")+" "+p.Policy.Hour, at.Location())
	if e != nil {
		return
	}
	if at.Before(due) {
		due = due.AddDate(0, 0, -1)
	}
	if p.LastDay < due.Format("2006-01-02") {
		p.cycle(at, "scheduled", false)
		p.LastDay = due.Format("2006-01-02")
		_ = s.commitMemory()
	}
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,100}$`)

func (p *Profile) role(id string) *Role {
	for i := range p.Roles {
		if p.Roles[i].ID == id {
			return &p.Roles[i]
		}
	}
	return nil
}
func (s *server) preferences(q request, scope string) (any, error) {
	p := s.profile
	if s.memoryErr != nil && q.Op != "prefs.get" && q.Op != "prefs.role" && q.Op != "prefs.recipe" && q.Op != "prefs.skill" && q.Op != "prefs.policy" {
		return nil, s.memoryErr
	}
	if strings.HasPrefix(q.Op, "prefs.index.") {
		return s.indexStep(scope, q)
	}
	switch q.Op {
	case "prefs.get":
		view := *p
		view.Notes = nil
		view.Skills = nil
		view.Personal = Personal{}
		for _, n := range p.Notes {
			if n.Scope == "" || n.Scope == scope {
				view.Notes = append(view.Notes, n)
			}
		}
		for _, r := range p.Skills {
			if r.Scope == scope {
				view.Skills = append(view.Skills, r)
			}
		}
		data := object{"profile": view, "scope": scope, "index": p.indexStats(scope)}
		if s.memoryErr != nil {
			data["memoryError"] = s.memoryErr.Error()
		}
		return data, nil
	case "prefs.extract.preview", "prefs.extract.save", "prefs.extract.safe":
		return s.extract(scope, q)
	case "prefs.inputs":
		return p.inputs(scope, q), nil
	case "prefs.similar":
		return p.suggestions(scope), nil
	case "prefs.search":
		scores := p.searchScores(scope, q)
		if !s.readonly && len(q.Packet.Docs) > 0 {
			if err := s.commitMemory(); err != nil {
				return nil, err
			}
		}
		return object{"items": p.scored(scope, clip(q.Text, 600), false, scores), "vectors": len(scores)}, nil
	case "prefs.preview":
		return p.cycle(time.Now(), "preview", true), nil
	case "prefs.context":
		var out []string
		if !s.readonly {
			for _, n := range p.scored(scope, clip(q.Text, 600), true, p.searchScores(scope, q)) {
				out = append(out, clip(n.Text, 360))
			}
			if len(out) > 0 || len(q.Packet.Docs) > 0 {
				if err := s.commitMemory(); err != nil {
					return nil, err
				}
			}
			out = append(p.procedures(scope, q.Text), out...)
		}
		return object{"items": out, "disabled": p.Policy.Disabled}, nil
	}
	if s.readonly {
		return nil, errors.New("当前为只读模式")
	}
	oldPolicy := p.Policy
	beforeSkills := len(p.Skills)
	var captureResult object
	switch q.Op {
	case "prefs.policy":
		cfg := q.Policy
		if _, e := time.Parse("15:04", cfg.Hour); e != nil || cfg.Limit < 1 || cfg.Limit > 20 || cfg.Threshold < 0 || cfg.Threshold > 100 || cfg.TTL < 1 || cfg.TTL > 3650 || cfg.Retention < 0 || cfg.Retention > 3650 || cfg.MinTools < 2 || cfg.MinTools > 30 || cfg.Parallel < 1 || cfg.Parallel > 6 || cfg.LogLimit < 0 || cfg.LogLimit > 16000 {
			return nil, errors.New("设置值超出范围")
		}
		if !p.Policy.Daily && cfg.Daily {
			p.LastDay = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		}
		if cfg.Endpoint != "" && (len(cfg.Endpoint) != 64 || !modelName.MatchString(cfg.Embedding)) {
			return nil, errors.New("请核对嵌入服务与模型编号")
		}
		p.Policy = cfg
	case "prefs.merge":
		if e := p.consolidate(q, scope); e != nil {
			return nil, e
		}
	case "prefs.recipe":
		if e := p.editRecipe(q, scope); e != nil {
			return nil, e
		}
	case "prefs.role":
		r := q.Role
		if strings.TrimSpace(r.Name) == "" || len(r.Name) > 120 || len(r.Prompt) > 6000 || r.Model != "" && !modelName.MatchString(r.Model) {
			return nil, errors.New("请核对角色名、提示词和模型编号")
		}
		if r.ID == "" {
			r.ID = uid()
			p.Roles = append(p.Roles, r)
		} else if old := p.role(r.ID); old != nil {
			*old = r
		} else {
			return nil, errors.New("角色已变更")
		}
	case "prefs.capture":
		before := len(p.Notes)
		p.capture(scope, q.Text, q.Artifacts)
		remembered := make([]object, 0, len(p.Notes)-before)
		for _, n := range p.Notes[before:] {
			remembered = append(remembered, object{"text": n.Text, "scope": n.Scope})
		}
		captureResult = object{"ok": true, "enabled": p.Policy.Enabled, "remembered": remembered}
		if len(remembered) == 0 && len(p.Skills) == beforeSkills {
			return captureResult, nil
		}
	case "prefs.add":
		if q.Kind == "account" {
			scope = ""
		}
		if err := p.add(q.Text, scope, "manual"); err != nil {
			return nil, err
		}
	case "prefs.delete":
		if !q.Confirm {
			return nil, errors.New("请确认删除")
		}
		before := len(p.Notes)
		kept := p.Notes[:0]
		for _, n := range p.Notes {
			if n.ID == q.Panel && (n.Scope == "" || n.Scope == scope) {
				continue
			}
			kept = append(kept, n)
		}
		p.Notes = kept
		if len(p.Notes) == before {
			return object{"ok": true}, nil
		}
	case "prefs.archive", "prefs.restore", "prefs.clear":
		if q.Op == "prefs.clear" && !q.Confirm {
			return nil, errors.New("请确认归档")
		}
		for i := range p.Notes {
			n := &p.Notes[i]
			if (n.Scope != "" && scope != n.Scope) || (q.Op != "prefs.clear" && n.ID != q.Panel) {
				continue
			}
			if q.Op == "prefs.restore" {
				n.Archived = 0
				n.Used = now()
				n.Reason = ""
			} else if n.Archived == 0 {
				n.Archived = now()
				n.Reason = "手动归档"
			}
		}
	case "prefs.cycle":
		p.cycle(time.Now(), "manual", false)
	case "prefs.skill":
		for i := range p.Skills {
			if p.Skills[i].Scope == scope && p.Skills[i].ID == q.Panel {
				p.Skills[i].Approved = q.Confirm
			}
		}
	default:
		return nil, errors.New("未知的设置选项")
	}
	switch q.Op {
	case "prefs.role", "prefs.recipe", "prefs.skill":
		return object{"ok": true}, s.saveProfile()
	case "prefs.policy":
		if err := s.saveProfile(); err != nil {
			p.Policy = oldPolicy
			return nil, err
		}
	case "prefs.capture":
		if len(p.Skills) != beforeSkills {
			if err := s.saveProfile(); err != nil {
				p.Skills = p.Skills[:beforeSkills]
				return nil, err
			}
		}
		if err := s.commitMemory(); err != nil {
			return nil, err
		}
		return captureResult, nil
	}
	return object{"ok": true}, s.commitMemory()
}
