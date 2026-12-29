// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-cad5fe8cf85700f7af1e5b2c

package main

import (
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

// Currency is CNY. Amounts are integer micro-yuan. The price snapshot on a
// receipt, not the current settings, applies when concurrent calls complete.
type Rate struct {
	Model                 string
	Input, Cached, Output float64
}
type Meter struct {
	Model                 string
	Input, Cached, Output int
	Reported              bool
}
type Alarm struct {
	ID, Name, Text, Model, Clock, State, Last, Run string
	Due                                            int64
	Daily, Ask                                     bool
}
type Personal struct {
	KeepAlive                                 bool
	Soul, User, Memo, Diary, Date, Day        string
	Limit, Used                               int
	Report, Forward, RemoteOff, ReviewReplies bool
	// Independent, per-pair grant for plain text only. Never accept it through agent.settings.
	WechatOwner      string
	WechatSince      int64
	History          []Activity
	Rates            []Rate
	Cap, Spent, Held int64
	Jobs             []Alarm
}
type Activity struct {
	ID, Source, State, Day, Task, Model string
	At                                  int64
	Tokens, Input, Output, Cached       int
	Price                               Rate
	Held, Cost                          int64
	Priced, Settled                     bool
}

func (p *Personal) getJob(id string) *Alarm {
	for i := range p.Jobs {
		if p.Jobs[i].ID == id {
			return &p.Jobs[i]
		}
	}
	return nil
}

// Rotate even if admission fails for a missing provider or a full budget.
func (s *server) due(at int64) *Alarm {
	p := &s.profile.Personal
	for range p.Jobs {
		i := s.jobCursor % len(p.Jobs)
		s.jobCursor = (i + 1) % len(p.Jobs)
		j := &p.Jobs[i]
		if j.State == "ready" && j.Due <= at {
			return j
		}
	}
	return nil
}
func (j *Alarm) next(at time.Time, state string) {
	j.State = state
	if !j.Daily {
		return
	}
	// Keep wall-clock time on daylight saving transitions. Skip missed days.
	if x, err := time.ParseInLocation("2006-01-02 15:04", at.Format("2006-01-02")+" "+j.Clock, at.Location()); err == nil {
		if !x.After(at) {
			x = x.AddDate(0, 0, 1)
		}
		j.Due = x.UnixMilli()
		j.State = "ready"
		if j.Ask {
			j.State = "approval"
		}
	}
}
func (m Meter) valid() bool {
	return m.Input > 0 && m.Input <= 10000000 && m.Output >= 0 && m.Output <= 1000000 && m.Cached >= 0 && m.Cached <= m.Input
}
func (m Meter) price(rate Rate) int64 {
	return int64(math.Ceil(float64(m.Input-m.Cached)*rate.Input + float64(m.Cached)*rate.Cached + float64(m.Output)*rate.Output))
}
func (p *Personal) reserve(q request, at time.Time) error {
	if !validID.MatchString(q.Key) {
		return errors.New("无效任务编号")
	}
	if q.Source == "wechat-owner" {
		if q.Kind != "wechat" || q.Remote || q.Task != "" || p.WechatOwner == "" || q.KeyName != p.WechatOwner {
			return errors.New("微信本人私聊授权已变化")
		}
	} else if q.Kind == "schedule" {
		j := p.getJob(q.Task)
		if j == nil || j.State != "ready" || j.Due > at.UnixMilli() || j.Model != q.Meter.Model {
			return errors.New("该日程尚未到期或未获批准")
		}
	} else if !slices.Contains([]string{"wechat", "feishu", "wecom"}, q.Kind) || !p.Forward {
		return errors.New("未授权渠道模型处理")
	}
	for _, x := range p.History {
		if x.ID == q.Key {
			return errors.New("消息已处理")
		}
	}
	if p.Used >= p.Limit {
		return errors.New("已达到今日后台调用上限")
	}
	a := Activity{ID: q.Key, Source: q.Kind, Task: q.Task, Model: q.Meter.Model, Day: p.Day, At: at.UnixMilli(), State: "running"}
	for _, rate := range p.Rates {
		if rate.Model == a.Model {
			if !q.Meter.valid() || q.Meter.Cached != 0 || q.Meter.Output < 1 {
				return errors.New("调用用量预估无效")
			}
			a.Price = rate
			a.Priced = true
			a.Held = q.Meter.price(rate)
			break
		}
	}
	if p.Cap > 0 {
		if !a.Priced {
			return errors.New("未设置此模型单价，已阻止后台调用")
		}
		if p.Spent+p.Held+a.Held > p.Cap {
			return errors.New("今日剩余预算不足，任务未发送给模型")
		}
	}
	p.Held += a.Held
	p.Used++
	if q.Kind == "schedule" {
		j := p.getJob(q.Task)
		j.State = "running"
		j.Run = q.Key
	}
	history := []Activity{a}
	for _, old := range p.History {
		if len(history) < 200 || old.State == "running" || old.Day == p.Day && old.Held > 0 {
			history = append(history, old)
		}
	}
	p.History = history
	return nil
}
func (p *Personal) settle(q request, at time.Time) error {
	for i := range p.History {
		a := &p.History[i]
		if a.ID != q.Key {
			continue
		}
		if a.State != "running" {
			return nil
		}
		a.State = "failed"
		if q.Confirm {
			a.State = "done"
		}
		a.Tokens = max(0, q.Budget)
		m := q.Meter
		if m.Reported && m.valid() && m.Model == a.Model {
			a.Input, a.Output, a.Cached = m.Input, m.Output, m.Cached
			a.Tokens = m.Input + m.Output
			if a.Priced {
				a.Cost = m.price(a.Price)
				a.Settled = true
				if a.Day == p.Day {
					p.Held -= a.Held
					p.Spent += a.Cost
				}
				a.Held = 0
			}
		}
		// Unknown usage keeps its reservation. Network errors are not evidence
		// the provider didn't charge for a request.
		if a.Source == "schedule" {
			if j := p.getJob(a.Task); j != nil && j.Run == a.ID {
				j.Last = clip(q.Text, 1600)
				j.next(at, a.State)
			}
		}
		return nil
	}
	return errors.New("未找到此调用的预留记录")
}
func (p *Personal) configure(a Personal) error {
	if a.Limit < 0 || a.Limit > 5000 || a.Cap < 0 || a.Cap > 1e13 || len(a.Rates) > 80 || len(a.Soul) > 6000 || len(a.User) > 6000 || len(a.Memo) > 12000 || len(a.Diary) > 12000 || sensitive.MatchString(strings.Join([]string{a.User, a.Soul, a.Memo, a.Diary}, "\n")) {
		return errors.New("请检查长度、预算、每日上限，并移除凭据或密码")
	}
	if a.Date != p.Day && a.Diary != "" {
		return errors.New("日期已变化，请刷新后再写入当天笔记")
	}
	seen := map[string]bool{}
	for _, r := range a.Rates {
		if seen[r.Model] || len(r.Model) > 256 || strings.TrimSpace(r.Model) == "" || r.Input <= 0 || r.Output <= 0 || r.Input > 1e5 || r.Output > 1e5 || r.Cached < 0 || r.Cached > r.Input {
			return errors.New("请核对输入、缓存命中和输出单价")
		}
		seen[r.Model] = true
	}
	p.Limit, p.Forward, p.Report = a.Limit, a.Forward, a.Report
	p.KeepAlive = a.KeepAlive
	p.RemoteOff, p.ReviewReplies = a.RemoteOff, a.ReviewReplies
	p.User, p.Memo, p.Soul, p.Diary = a.User, a.Memo, a.Soul, a.Diary
	p.Rates, p.Cap = a.Rates, a.Cap
	return nil
}

func (s *server) personal(q request) (any, error) {
	p := s.profile.Personal
	at := time.Now()
	day := at.Format("2006-01-02")
	if p.Day != day {
		p.Used = 0
		p.Spent = 0
		p.Held = 0
		p.Day = day
	}
	if p.Date != day {
		p.Diary = ""
		p.Date = day
	}
	if q.Op == "agent.get" {
		return p, nil
	}
	if s.readonly {
		return nil, errors.New("当前为只读模式")
	}
	if q.Op == "agent.due" {
		return s.due(at.UnixMilli()), nil
	}
	p.Jobs = slices.Clone(p.Jobs)
	switch q.Op {
	case "agent.wechatOwner":
		if q.Kind != "wechat" {
			return nil, errors.New("仅支持微信本人私聊")
		}
		p.WechatOwner, p.WechatSince = "", 0
		if q.Confirm {
			if digest, err := hex.DecodeString(q.KeyName); err != nil || len(digest) != 32 {
				return nil, errors.New("请先核对微信绑定")
			}
			p.WechatOwner, p.WechatSince = q.KeyName, at.UnixMilli()
		}
	case "agent.settings":
		if err := p.configure(q.Personal); err != nil {
			return nil, err
		}
	case "agent.job":
		j := q.Alarm
		if !q.Confirm || len(p.Jobs) >= 40 || strings.TrimSpace(j.Text) == "" || len(j.Text) > 6000 || sensitive.MatchString(j.Text) || len(j.Model) > 256 || j.Model == "" || j.Due < at.Add(-time.Minute).UnixMilli() || j.Due > at.AddDate(2, 0, 0).UnixMilli() {
			return nil, errors.New("请确认任务、时间和模型，最多保存 40 条日程，不要填写凭据")
		}
		j.ID = uid()
		j.Name = clip(j.Name, 64)
		j.Clock = time.UnixMilli(j.Due).Format("15:04")
		j.Run = ""
		j.Last = ""
		j.State = "ready"
		if j.Ask {
			j.State = "approval"
		}
		p.Jobs = append(p.Jobs, j)
	case "agent.review":
		j := p.getJob(q.Task)
		if j == nil || j.State == "running" {
			return nil, errors.New("日程不存在或已在执行")
		}
		switch q.Kind {
		case "allow":
			if !q.Confirm || j.State != "approval" && j.State != "paused" {
				return nil, errors.New("请确认此次运行")
			}
			j.State = "ready"
		case "deny":
			j.State = "paused"
		case "remove":
			if !q.Confirm {
				return nil, errors.New("请确认移除")
			}
			p.Jobs = slices.DeleteFunc(p.Jobs, func(j Alarm) bool { return j.ID == q.Task })
		default:
			return nil, errors.New("无效审批")
		}
	case "agent.claim":
		if err := p.reserve(q, at); err != nil {
			return nil, err
		}
	case "agent.finish":
		p.History = slices.Clone(p.History)
		if err := p.settle(q, at); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("未知代理操作")
	}
	old := s.profile.Personal
	s.profile.Personal = p
	if e := s.saveProfile(); e != nil {
		s.profile.Personal = old
		return nil, e
	}
	return p, nil
}

func (p *Personal) interrupt() {
	for i := range p.History {
		a := &p.History[i]
		if a.State == "running" {
			a.State = "unknown"
		}
	}
	for i := range p.Jobs {
		j := &p.Jobs[i]
		if j.State == "running" {
			j.State = "paused"
			j.Last = "上次执行未收到回执，请核对后再决定是否运行。"
		}
	}
}
