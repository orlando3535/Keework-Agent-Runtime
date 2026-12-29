// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-d84a5c9b3216dabb2e7a5fb6

package main

import (
	"errors"
	"fmt"
	"strings"
)

// Queued work reserves its next call. A retry or mention cannot consume the
// last slot promised to a downstream reviewer.
func remaining(r *Run) int {
	n := r.Budget - r.Used
	reserve := r.Autonomous
	for _, t := range r.Tasks {
		if t.Summary {
			reserve = false
		}
		if t.Status == "queued" {
			n--
		}
	}
	if reserve {
		n--
	}
	return n
}

func (p *project) follow(r *Run, q request) error {
	if r == nil || remaining(r) < 1 && !(r.Autonomous && q.Op == "synthesize" && remaining(r) == 0) {
		return errors.New("没有未分配的调用次数")
	}
	if r.Paused {
		return errors.New("请先恢复分派")
	}
	if r.Remote {
		return errors.New("手机任务使用独立的单轮会话")
	}
	var m Member
	switch q.Op {
	case "synthesize":
		for _, t := range r.Tasks {
			if t.Status != "accepted" || last(t) == nil {
				return errors.New("所有分工通过后才能汇总")
			}
			if t.Summary {
				return errors.New("已有负责人汇总")
			}
		}
		m = Member{Pane: r.Lead, Role: "负责人汇总", Brief: "汇总已验收结果，说明分歧、证据和下一步。", Check: "涵盖各项已验收结果，标注尚未验证的内容"}
	case "wake":
		if q.Panel == "" || strings.TrimSpace(q.Text) == "" || len(q.Text) > 4000 {
			return errors.New("请指定一名成员和内容")
		}
		for _, t := range r.Tasks {
			if t.Summary {
				return errors.New("已经进入汇总，请另开任务")
			}
			if t.Pane == q.Panel {
				m = Member{Pane: t.Pane, Role: t.Role, ProfileID: t.ProfileID, Brief: clip(q.Text, 1400), Check: "直接回应定向问题，给出依据"}
			}
		}
		if m.Pane == "" {
			return errors.New("接收者不在本小队")
		}
		if q.Task != "" {
			src := findTask(r, q.Task)
			if p.profile != nil {
				if !p.profile.Policy.Delegate {
					return errors.New("当前已关闭成员转交")
				}
				if src != nil && src.ProfileID != "" {
					from := p.profile.role(src.ProfileID)
					allowed := false
					if from != nil && from.Active {
						for _, id := range from.Targets {
							if id == m.ProfileID {
								allowed = true
							}
						}
					}
					if !allowed {
						return errors.New("此角色不允许转交给选定成员")
					}
				}
			}
			if src == nil || src.Status != "accepted" {
				return errors.New("仅可转交已验收结果")
			}
			for i, t := range r.Tasks {
				if t == src {
					m.After = i + 1
				}
			}
		}
	default:
		return errors.New("无效的协作请求")
	}
	r.Tasks = append(r.Tasks, &Task{ID: uid(), Member: m, Status: "queued", Summary: q.Op == "synthesize"})
	p.event(q.Op, r.ID, m.Pane, m.Brief)
	return nil
}

func summaryContext(r *Run) string {
	var b strings.Builder
	for i, t := range r.Tasks {
		if !t.Summary && t.Status == "accepted" && last(t) != nil {
			fmt.Fprintf(&b, "\n第 %d 项 · %s · %s\n%s", i+1, clip(t.Role, 80), clip(t.Brief, 240), clip(last(t).Reply, 10000/len(r.Tasks)))
		}
	}
	return b.String()
}
