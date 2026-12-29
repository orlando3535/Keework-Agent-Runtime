// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-07850c54ce0eef09a81d2df7

package main

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
)

// The offline matcher works without a model or a network request. Avoid using
// its topic associations as evidence that two facts are interchangeable.
var topics = [][]string{
	{"报价", "定价", "售价", "卖价", "多少钱", "价格", "price", "pricing", "quote"},
	{"快递", "物流", "配送", "运费", "发货", "寄送", "运输", "shipping", "delivery"},
	{"售后", "质保", "保修", "维修期", "warranty"},
	{"采购", "成本", "进货价", "开销", "支出", "cost", "expense"},
	{"收益", "盈利", "毛利", "利润", "净利", "profit", "margin"},
	{"发票", "含税", "增值税", "抵扣", "开票", "invoice", "vat"},
	{"姓名", "叫什么", "怎么称呼", "我叫", "名字", "nickname", "my name"},
	{"回复语言", "说中文", "讲中文", "汉语", "用中文", "简体中文", "chinese"},
	{"精简", "少说", "简洁", "简短", "简明", "短一点", "concise", "briefly"},
	{"上线", "发布", "发版", "部署", "deployment", "release"},
	{"排错", "修复", "报错", "故障", "排查", "异常", "debug", "troubleshoot"},
	{"测试", "核验", "回归", "验证", "验收", "检查", "test", "verify"},
	{"文档", "使用说明", "说明书", "documentation", "readme"},
	{"会议记录", "会议纪要", "会议总结", "开会记录", "meeting minutes"},
	{"总结", "概括", "摘要", "归纳", "提炼", "summary", "summarize"},
	{"数据表", "电子表格", "工作簿", "excel", "xlsx", "spreadsheet"},
	{"提醒", "定时", "日程", "安排", "schedule", "reminder"},
}

func concepts(text string) uint64 {
	s := strings.ToLower(text)
	var mask uint64
	for i, group := range topics {
		for _, w := range group {
			if strings.Contains(s, w) {
				mask |= 1 << i
				break
			}
		}
	}
	return mask
}
func rank(a, b string, mask uint64) int {
	score := relevance(a, b)
	if mask != 0 && mask&concepts(b) != 0 {
		score = max(score, min(98, 42+score/2))
	}
	return score
}
func identity(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), " ")) }

var facts = regexp.MustCompile(`[0-9]+(?:[.,:/-][0-9]+)*|不|非|无|没|禁止|从未|除外|不可|不能|不同|别|另|否|未|not\b|never\b|no\b`)

type Similar struct {
	First, Second string
	Score         int
}

// Compare only within one scope. Return suggestions, never delete on a score.
func (p *Profile) suggestions(scope string) []Similar {
	var items []*Note
	var out []Similar
	for i := len(p.Notes) - 1; i >= 0 && len(items) < 100; i-- {
		n := &p.Notes[i]
		if n.Archived != 0 || n.Scope != "" && n.Scope != scope {
			continue
		}
		a := identity(n.Text)
		for _, m := range items {
			if n.Scope != m.Scope || len(a) > 2*len(m.Text) || len(m.Text) > 2*len(a) {
				continue
			}
			b := identity(m.Text)
			if strings.Join(facts.FindAllString(a, -1), "|") != strings.Join(facts.FindAllString(b, -1), "|") {
				continue
			}
			if score := relevance(a, b); score >= 70 {
				out = append(out, Similar{n.ID, m.ID, score})
				if len(out) >= 8 {
					return out
				}
				break
			}
		}
		items = append(items, n)
	}
	return out
}
func (p *Profile) consolidate(q request, scope string) error {
	var a, b *Note
	for i := range p.Notes {
		n := &p.Notes[i]
		if n.Archived > 0 || n.Scope != "" && n.Scope != scope {
			continue
		}
		if n.ID == q.Panel {
			a = n
		}
		if n.ID == q.Ref {
			b = n
		}
	}
	if !q.Confirm || a == nil || b == nil || a == b || a.Scope != b.Scope {
		return errors.New("请重新核对同一范围内的两条记忆")
	}
	if strings.TrimSpace(q.Text) == "" || len([]rune(q.Text)) > 1200 || sensitive.MatchString(q.Text) {
		return errors.New("请检查合并内容，最多 1200 字且不能包含凭据")
	}
	stamp := now()
	a.Archived, b.Archived = stamp, stamp
	a.Reason, b.Reason = "合并前原文", "合并前原文"
	if err := p.add(q.Text, a.Scope, "manual"); err != nil {
		a.Archived, b.Archived = 0, 0
		a.Reason, b.Reason = "", ""
		return err
	}
	return nil
}

type VectorPacket struct {
	Source string
	Query  string
	Docs   map[string]string
}

func unpack(s string) []float32 {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw)%4 != 0 || len(raw) > 4096*4 {
		return nil
	}
	v := make([]float32, len(raw)/4)
	var sum float64
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
		sum += float64(v[i]) * float64(v[i])
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil
	}
	for i := range v {
		v[i] = float32(float64(v[i]) / math.Sqrt(sum))
	}
	return v
}
func cosine(a, b []float32) int {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	sum := 0.0
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return min(100, max(0, int(math.Round(sum*100))))
}
func (p *Profile) embedKey() string {
	if !p.Policy.Enabled || p.Policy.Endpoint == "" || !modelName.MatchString(p.Policy.Embedding) {
		return ""
	}
	return p.Policy.Endpoint + "/" + p.Policy.Embedding
}
func (p *Profile) inputs(scope string, q request) any {
	key := p.embedKey()
	if key == "" || q.Kind == "prefs.context" && !p.Policy.Recall || strings.TrimSpace(q.Text) == "" || unsafeNote(q.Text) {
		return nil
	}
	type choice struct {
		ID, Text string
		Score    int
	}
	list := []choice{}
	mask := concepts(q.Text)
	total := 0
	for i := len(p.Notes) - 1; i >= 0; i-- {
		n := &p.Notes[i]
		if !indexable(*n, scope) {
			continue
		}
		total++
		if p.vectorKey == key && len(p.vectors[n.ID]) > 0 {
			continue
		}
		list = append(list, choice{n.ID, n.Text, rank(q.Text, n.Text, mask)})
	}
	if total == 0 {
		return nil
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Score > list[j].Score })
	return object{"source": key, "model": p.Policy.Embedding, "endpoint": p.Policy.Endpoint, "docs": list[:min(len(list), 16)], "query": clip(q.Text, 600)}
}
func (p *Profile) scoreVectors(scope string, packet VectorPacket) map[string]int {
	if packet.Source == "" || packet.Source != p.embedKey() {
		return nil
	}
	q := unpack(packet.Query)
	if len(q) == 0 {
		return nil
	}
	if p.vectorKey != packet.Source || len(p.vectors) > 5000 {
		p.vectorKey = packet.Source
		p.vectors = map[string][]float32{}
	}
	scores := map[string]int{}
	for _, n := range p.Notes {
		if n.Archived > 0 || n.Scope != "" && n.Scope != scope {
			continue
		}
		if s, ok := packet.Docs[n.ID]; ok {
			if v := unpack(s); len(v) == len(q) {
				p.vectors[n.ID] = v
			}
		}
		if len(p.vectors[n.ID]) == len(q) {
			scores[n.ID] = cosine(q, p.vectors[n.ID])
		}
	}
	return scores
}
func (p *Profile) procedures(scope, text string) []string {
	type match struct {
		score int
		value string
	}
	var all []match
	mask := concepts(text)
	for _, r := range p.Skills {
		if r.Scope != scope || !r.Approved {
			continue
		}
		score := 0
		if strings.Contains(text, "@"+r.Title) {
			score = 110
		} else if p.Policy.Reuse && r.Trigger != "" {
			score = rank(text, r.Trigger, mask)
		}
		if score >= 40 {
			all = append(all, match{score, "已批准的项目流程（仅作参考）" + r.Title + " · " + clip(r.Steps, 520)})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	var out []string
	for _, r := range all[:min(2, len(all))] {
		out = append(out, r.value)
	}
	return out
}
func (p *Profile) editRecipe(q request, scope string) error {
	title := strings.TrimSpace(q.Name)
	if title == "" || len([]rune(title)) > 48 || len([]rune(q.Source)) > 160 || strings.TrimSpace(q.Text) == "" || len([]rune(q.Text)) > 520 || sensitive.MatchString(q.Source+q.Text) {
		return errors.New("请核对流程名称、用途和步骤，不要包含凭据")
	}
	for _, r := range p.Skills {
		if r.Scope == scope && r.ID != q.Panel && r.Title == title {
			return errors.New("此项目已有同名流程")
		}
	}
	for i, r := range p.Skills {
		if r.ID == q.Panel && r.Scope == scope {
			r.Title = title
			r.Trigger = q.Source
			r.Steps = q.Text
			r.Approved = q.Confirm
			p.Skills[i] = r
			return nil
		}
	}
	return errors.New("找不到此项目的流程")
}
