// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-a4f5b35d4b0ba9cab324049c

package main

import (
	"errors"
	"regexp"
)

// Native adapters retain ownership of execution. Observations cannot dispatch,
// cancel or acknowledge a paid job. A stale callback may not replace a newer turn.
type Native struct {
	Source, Member, Kind, Session, Turn, Status, Title, Engine string
	Updated                                                    int64
	Artifacts                                                  []string
}

var refPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{2,159}$`)

func (p *project) native(q request, readonly bool) (any, error) {
	if q.Source == "" || len(q.Source) > 256 || q.Panel == "" || len(q.Panel) > 240 {
		return nil, errors.New("缺少来源或成员编号")
	}
	switch q.Kind {
	case "work", "direct", "codex", "dsh", "opencode":
	default:
		return nil, errors.New("未知的会话来源")
	}
	k := hash(q.Source + "\x00" + q.Panel + "\x00" + q.Kind)
	if p.Native == nil {
		p.Native = map[string]*Native{}
	}
	n := p.Native[k]
	if q.Op == "lookup" {
		if n == nil {
			return object{"session": ""}, nil
		}
		return object{"session": n.Session, "status": n.Status, "turn": n.Turn}, nil
	}
	if readonly || !validID.MatchString(q.Run) {
		return nil, errors.New("无效的执行编号")
	}
	if q.KeyName == "running" {
		if n != nil && n.Turn == q.Run {
			return object{"ok": true}, nil
		}
		prev := ""
		if n != nil {
			prev = n.Session
		}
		n = &Native{Source: q.Source, Member: q.Panel, Kind: q.Kind, Title: clip(q.Name, 90), Turn: q.Run, Session: prev, Status: "running", Engine: clip(q.Engine, 180)}
		p.Native[k] = n
	} else {
		if n == nil || n.Turn != q.Run || n.Status != "running" && n.Status != "unknown" {
			return object{"ignored": true}, nil
		}
		switch q.KeyName {
		case "done", "stopped", "unknown", "failed", "waiting":
		default:
			return nil, errors.New("未知执行状态")
		}
		n.Status = q.KeyName
		for _, name := range q.Artifacts {
			if len(n.Artifacts) < 30 {
				n.Artifacts = append(n.Artifacts, clip(name, 256))
			}
		}
	}
	if q.Ref != "" && refPattern.MatchString(q.Ref) && (q.Kind != "codex" || threadID.MatchString(q.Ref)) {
		if n.Session == "" || q.Ref == n.Session || q.Kind == "work" {
			n.Session = q.Ref
		}
	}
	n.Updated = now()
	p.event("native."+n.Status, q.Run, k, n.Title)
	if e := p.save(); e != nil {
		return nil, e
	}
	return object{"ok": true}, nil
}
