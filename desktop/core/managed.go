// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-6f727d091c5462d30ad84d85

package main

import "errors"

// New desktop assistants use a fresh private Keework turn per assignment.
// Never swap an existing CLI thread, or reroute a phone grant to another model.
func (s *server) bindAgent(v *Pane, c *pipe, remote bool) error {
	if s.emit != nil && !remote {
		v.Engine = "keework"
		return nil
	}
	if c == nil || codex() == "" {
		return errors.New("未连接可用的只读助手，请检查运行服务")
	}
	v.Engine, v.Core = "codex", c.id
	return nil
}

func (s *server) checkAgent(v *Pane, c *pipe) error {
	if v == nil || v.Mode != "agent" {
		return errors.New("请选择本项目的托管助手")
	}
	if v.Engine == "keework" {
		if s.emit == nil {
			return errors.New("内置助手未就绪，请检查运行服务")
		}
	} else if c == nil || codex() == "" {
		return errors.New("旧助手需要原终端和 Codex，请恢复连接或选择新助手")
	}
	return nil
}

// Only the private parent transport may settle a still-active attempt. Normal
// center RPCs always have a request ID and are rejected even for a valid job ID.
func (s *server) managedResult(q request) (any, error) {
	if s.emit != nil && q.ID == "" && !s.readonly {
		for _, p := range s.projects {
			if !p.managed[q.Key] {
				continue
			}
			for _, r := range p.Runs {
				for _, t := range r.Tasks {
					a := last(t)
					if !pending(t) || a == nil || a.ID != q.Key || p.Panes[t.Pane].Busy != a.ID {
						continue
					}
					delete(p.managed, q.Key)
					x := result{Usage: clip(q.Name, 150)}
					if t.Status == "stopping" {
						x.Stopped = true
					} else if q.Confirm {
						x.Complete = true
						x.Text = clip(q.Text, 16000)
					} else {
						x.Reason = clip(q.Text, 250)
					}
					p.finish(r, t, x)
					return nil, p.save()
				}
			}
		}
	}
	return nil, errors.New("未匹配到正在执行的内置分工")
}
