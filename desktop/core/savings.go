// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-6183e42fc52d4505582e8bd7

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Counts struct{ Calls, Input, Output, Micros int64 }
type Sample struct {
	At   int64
	Name string
	Counts
}
type Ledger struct {
	Seen   []string `json:"seen"`
	Days   map[string]map[string]Counts
	Recent []Sample
}

func (s *server) loadLedger() error {
	s.ledger = Ledger{Days: map[string]map[string]Counts{}}
	e := readJSON(filepath.Join(s.base, "savings.json"), &s.ledger)
	if os.IsNotExist(e) {
		return nil
	}
	return e
}
func estimate(text string) int64 {
	// Relative local estimate only. Provider tokenizers vary.
	var ascii, wide int64
	for _, r := range text {
		if r < 128 {
			ascii++
		} else if unicode.IsLetter(r) {
			wide += 3
		} else {
			wide += 4
		}
	}
	return (ascii + wide + 3) / 4
}

var diagnostic = regexp.MustCompile(`(?i)(error|fatal|panic|fail|warn|denied|exception|cannot|traceback|exit code|错误|失败|警告|异常|拒绝)`)
var escapeColor = regexp.MustCompile(`\x1b\[[0-9;]*m`)
var commandName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,24}$`)

func compact(raw string, logs bool) string {
	if len(raw) < 400 {
		return raw
	}
	lines := strings.Split(escapeColor.ReplaceAllString(raw, ""), "\n")
	var out []string
	omitted := 0
	flush := func() {
		if omitted > 0 {
			out = append(out, "… "+strconv.Itoa(omitted)+" 行已折叠 …")
			omitted = 0
		}
	}
	for i := 0; i < len(lines); {
		line := lines[i]
		j := i + 1
		for j < len(lines) && lines[j] == line {
			j++
		}
		if j-i >= 4 {
			flush()
			out = append(out, line, "[上一行共 "+strconv.Itoa(j-i)+" 次]")
			i = j
			continue
		}
		if logs && len(lines) > 240 && i >= 60 && i < len(lines)-80 && !diagnostic.MatchString(lines[i-1]) && !diagnostic.MatchString(line) && !diagnostic.MatchString(lines[i+1]) {
			omitted++
			i++
			continue
		}
		flush()
		out = append(out, line)
		i++
	}
	flush()
	text := strings.Join(out, "\n")
	if estimate(text) >= estimate(raw) {
		return raw
	}
	return text
}

// Shrink structured results without parsing numbers into floating point, or
// deleting content. A valid JSON value must never be folded as a build log.
func shrink(raw, kind string, cfg Policy) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var b bytes.Buffer
		if json.Compact(&b, []byte(raw)) == nil {
			if cfg.CompactJSON && estimate(b.String()) < estimate(raw) {
				return b.String()
			}
			return raw
		}
	}
	logs := kind == "log" && cfg.FoldLogs
	text := compact(raw, logs)
	// Keep complete head, tail, and diagnostic lines plus two lines of context.
	// The target is soft so long stack traces can exceed it.
	if !logs || cfg.LogLimit < 500 || estimate(text) <= int64(cfg.LogLimit) {
		return text
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 10 {
		return text
	}
	keep := make([]bool, len(lines))
	budget := int64(cfg.LogLimit - 50)
	mark := func(i int) {
		if !keep[i] {
			keep[i] = true
			budget -= estimate(lines[i]) + 1
		}
	}
	for i, line := range lines {
		if diagnostic.MatchString(line) {
			for j := max(0, i-2); j <= min(len(lines)-1, i+2); j++ {
				mark(j)
			}
		}
	}
	for i := 0; i < len(lines) && (i < 3 || budget > 0); i++ {
		mark(i)
		mark(len(lines) - 1 - i)
	}
	var out []string
	for i := 0; i < len(lines); {
		if keep[i] {
			out = append(out, lines[i])
			i++
			continue
		}
		start := i
		for i < len(lines) && !keep[i] {
			i++
		}
		out = append(out, "… "+strconv.Itoa(i-start)+" 行日志已省略，完整内容见执行记录 …")
	}
	value := strings.Join(out, "\n")
	if estimate(value) >= estimate(text) {
		return text
	}
	return value
}
func (s *server) savings(q request) (any, error) {
	if q.Op == "prefs.savings" {
		return object{"Days": s.ledger.Days, "Recent": s.ledger.Recent}, nil
	}
	if s.readonly || !s.profile.Policy.Compress || len(q.Text) > 300000 || q.Text == "" {
		return object{}, nil
	}
	start := time.Now()
	name := strings.ToLower(q.Name)
	if !commandName.MatchString(name) {
		name = "shell"
	}
	value := shrink(q.Text, q.Kind, s.profile.Policy)
	if len(q.Key) == 64 {
		for _, key := range s.ledger.Seen {
			if key == q.Key {
				if value == q.Text {
					return object{}, nil
				}
				return object{"output": value}, nil
			}
		}
		s.ledger.Seen = append([]string{q.Key}, s.ledger.Seen...)
		if len(s.ledger.Seen) > 1500 {
			s.ledger.Seen = s.ledger.Seen[:1500]
		}
	}
	item := Counts{1, estimate(q.Text), estimate(value), time.Since(start).Microseconds()}
	day := start.Format("2006-01-02")
	if s.ledger.Days == nil {
		s.ledger.Days = map[string]map[string]Counts{}
	}
	if s.ledger.Days[day] == nil {
		s.ledger.Days[day] = map[string]Counts{}
	}
	for k := range s.ledger.Days {
		if k < start.AddDate(0, 0, -29).Format("2006-01-02") {
			delete(s.ledger.Days, k)
		}
	}
	d := s.ledger.Days[day]
	if len(d) > 120 {
		name = "shell"
	}
	c := d[name]
	c.Calls++
	c.Input += item.Input
	c.Output += item.Output
	c.Micros += item.Micros
	d[name] = c
	s.ledger.Recent = append([]Sample{{start.UnixMilli(), name, item}}, s.ledger.Recent...)
	if len(s.ledger.Recent) > 40 {
		s.ledger.Recent = s.ledger.Recent[:40]
	}
	if e := writeJSON(filepath.Join(s.base, "savings.json"), s.ledger); e != nil {
		return nil, e
	}
	if value == q.Text {
		return object{}, nil
	}
	return object{"output": value}, nil
}
