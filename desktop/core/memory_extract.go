// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-75eda6b93bfb66497cb8c265

package main

import (
	"errors"
	"regexp"
	"strings"
)

var memoryClauses = regexp.MustCompile("[\\n\\r。！？!?；;]+")
var projectFact = regexp.MustCompile("^(?:我们|我|这个项目|本项目|项目|本次|团队)?(?:已决定|决定|确定采用|约定|已完成|下一步是|技术栈是|默认使用|默认采用|使用的是|预算是|截止时间是|交付日期是|项目名称是|项目叫|目标是|规定|要求以后|每次都要|今后都|以后用|以后不要|以后希望|统一用|统一使用|习惯用|只接受|只用|更喜欢|希望以后|的工作是|的职业是|的语言是|的项目是|的称呼是)")
var englishFact = regexp.MustCompile("(?i)^(?:i prefer |my name is |we decided to |our project uses |always respond in |please remember |remember that )")
var guardMemory = regexp.MustCompile("(?i)(?:https?://[^ ]*[?&][^ ]*=|-----BEGIN |(?:sk|rk|pk)[-_][a-z0-9_-]{12,}|(?:github_pat_|gh[pousr]_)[a-z0-9_]{12,}|(?:密码|令牌|账号密码|身份证|银行卡|访问凭证|口令|助记词|私钥|验证码|支付密码)|(?:cookie|passphrase|credential|access[_ -]?token|auth[_ -]?token|session[_ -]?id|token|access[_ -]?key|apikey)\\s*[:=：]|[0-9]{15,})")

func unsafeNote(text string) bool {
	return sensitive.MatchString(text) || guardMemory.MatchString(text)
}

// Never infer a preference from assistant responses, tool output or quoted
// code. Reviewed imports and ordinary turn capture use the same local rules.
func (p *Profile) candidates(scope string, turns []string, limit int) []string {
	seen := map[string]bool{}
	for _, n := range p.Notes {
		// Don't resurrect something the user already archived.
		if n.Scope == "" || n.Scope == scope {
			seen[identity(n.Text)] = true
		}
	}
	out := []string{}
	for _, text := range turns {
		if unsafeNote(text) || strings.Contains(text, "~~~") || strings.Contains(text, "\x60\x60\x60") {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			if strings.ContainsAny(line, "?？") {
				continue
			}
			for _, part := range memoryClauses.Split(line, -1) {
				part = strings.TrimSpace(part)
				if len([]rune(part)) > 300 || strings.HasSuffix(part, "吗") || strings.HasSuffix(part, "呢") {
					continue
				}
				if m := intent.FindStringSubmatch(part); m != nil {
					part = strings.TrimSpace(m[1])
				} else if !preference.MatchString(part) && !projectFact.MatchString(part) && !englishFact.MatchString(part) {
					continue
				}
				key := identity(part)
				if len([]rune(key)) < 2 || seen[key] || unsafeNote(part) {
					continue
				}
				seen[key] = true
				out = append(out, part)
				if len(out) >= limit {
					return out
				}
			}
		}
	}
	return out
}

func (s *server) extract(scope string, q request) (any, error) {
	p := s.profile
	if !p.Policy.Enabled {
		return nil, errors.New("请先启用记忆")
	}
	if len(q.Artifacts) > 200 {
		return nil, errors.New("一次最多预览 200 条发言")
	}
	if q.Op == "prefs.extract.safe" || q.Op == "prefs.extract.preview" && q.Kind == "quotes" {
		out := []string{}
		seen := map[string]bool{}
		if q.Kind == "quotes" {
			for _, n := range p.Notes {
				if n.Scope == scope || n.Scope == "" {
					seen[identity(n.Text)] = true
				}
			}
		}
		left := 12000
		for _, row := range q.Artifacts {
			text := strings.TrimSpace(row)
			n := len([]rune(text))
			if n < 2 || n > left || unsafeNote(text) || seen[identity(text)] || strings.Contains(text, "\x60\x60\x60") || strings.Contains(text, "~~~") {
				continue
			}
			seen[identity(text)] = true
			out = append(out, text)
			left -= n
			if len(out) >= 60 {
				break
			}
		}
		return object{"items": out}, nil
	}
	if q.Op == "prefs.extract.preview" {
		return object{"items": p.candidates(scope, q.Artifacts, 80)}, nil
	}
	if s.readonly || !q.Confirm || len(q.Artifacts) == 0 || len(q.Artifacts) > 80 {
		return nil, errors.New("请勾选并确认要保存的记忆")
	}
	before := len(p.Notes)
	for _, text := range q.Artifacts {
		if err := p.add(text, scope, "reviewed"); err != nil {
			p.Notes = p.Notes[:before]
			return nil, err
		}
	}
	if err := s.commitMemory(); err != nil {
		return nil, err
	}
	return object{"added": len(p.Notes) - before}, nil
}
