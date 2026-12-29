// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-ac1501ceb352f68a4ba45342

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Core owns this process. Only a job path travels on the command line.
// Never recover an agent by cwd, title, "resume --last" or the newest transcript.
type job struct{ Exe, Dir, Prompt, Session, Model string }
type result struct {
	Session, Text, Reason, Usage string
	Complete, Stopped            bool
}

var threadID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

func codex() string {
	s, err := exec.LookPath("codex")
	if err == nil && filepath.IsAbs(s) && (runtime.GOOS != "windows" || strings.EqualFold(filepath.Ext(s), ".exe")) {
		return s
	}
	// Explorer may not inherit the CLI's environment. Mirror the desktop
	// lookup, using only a regular binary below a versioned installation.
	base := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || !filepath.IsAbs(base) {
		return ""
	}
	root := filepath.Join(base, "OpenAI", "Codex", "bin")
	entries, _ := os.ReadDir(root)
	var newest time.Time
	var found string
	version := regexp.MustCompile("^[a-fA-F0-9]{16}$")
	for _, d := range entries {
		if !d.IsDir() || !version.MatchString(d.Name()) {
			continue
		}
		file := filepath.Join(root, d.Name(), "codex.exe")
		if info, e := os.Lstat(file); e == nil && info.Mode().IsRegular() && info.ModTime().After(newest) {
			found = file
			newest = info.ModTime()
		}
	}
	return found
}
func args(session string) []string {
	a := []string{"exec", "--json", "--sandbox", "read-only", "--skip-git-repo-check"}
	if session != "" {
		a = append(a, "resume", session)
	}
	return append(a, "-")
}
func parseStream(r io.Reader, previous string, out io.Writer) result {
	var x result
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 65536), 4<<20)
	for sc.Scan() {
		var v struct {
			Type    string
			Thread  string `json:"thread_id"`
			Item    struct{ Type, Text string }
			Error   struct{ Message string }
			Message string
			Usage   struct {
				In  int `json:"input_tokens"`
				Out int `json:"output_tokens"`
			}
		}
		if json.Unmarshal(sc.Bytes(), &v) != nil {
			continue
		}
		switch v.Type {
		case "thread.started":
			if !threadID.MatchString(v.Thread) || (previous != "" && previous != v.Thread) || (x.Session != "" && x.Session != v.Thread) {
				x.Reason = "原生会话编号不符，未合并回答"
			} else {
				x.Session = v.Thread
			}
		case "item.completed":
			if v.Item.Type == "agent_message" {
				x.Text = clip(v.Item.Text, 16000)
				fmt.Fprintln(out, x.Text)
			} else if v.Item.Type != "" {
				fmt.Fprintln(out, "操作 ·", clip(v.Item.Type, 50))
			}
		case "turn.completed":
			x.Complete = true
			x.Usage = fmt.Sprintf("输入 %d · 输出 %d", v.Usage.In, v.Usage.Out)
		case "turn.failed":
			x.Reason = clip(v.Error.Message, 400)
			if x.Reason == "" {
				x.Reason = "助手报告本轮失败"
			}
		}
	}
	if sc.Err() != nil {
		x.Reason = "助手输出不完整"
		io.Copy(io.Discard, r)
	}
	if x.Reason == "" && (!x.Complete || strings.TrimSpace(x.Text) == "" || x.Session == "") {
		x.Reason = "缺少结束事件、原生会话编号或有效回答"
	}
	return x
}
func work(ctx context.Context, j job) result {
	if j.Session != "" && !threadID.MatchString(j.Session) {
		return result{Reason: "会话编号无效"}
	}
	argv := args(j.Session)
	if j.Model != "" && modelName.MatchString(j.Model) {
		argv = append([]string{"-m", j.Model}, argv...)
	}
	cmd := exec.CommandContext(ctx, j.Exe, argv...)
	silent(cmd)
	cmd.Stdin = strings.NewReader(j.Prompt)
	cmd.Dir = j.Dir
	r, err := cmd.StdoutPipe()
	if err != nil {
		return result{Reason: "无法连接助手"}
	}
	if err = cmd.Start(); err != nil {
		return result{Reason: "Codex CLI 无法启动"}
	}
	// Closing the pipe also releases a blocked scanner if a grandchild inherited stdout.
	done := make(chan struct{})
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			r.Close()
		}
	}()
	x := parseStream(r, j.Session, os.Stdout)
	err = cmd.Wait()
	close(done)
	if err != nil && x.Reason == "" {
		x.Reason = "助手异常退出"
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		x.Stopped = true
		x.Reason = "已停止这一项"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		x.Reason = "任务超时，请先核对本轮结果"
	}
	return x
}
func worker(base string) int {
	var j job
	// Atomic claim prevents two Core launches from reusing one paid request.
	if !filepath.IsAbs(base) || !validID.MatchString(filepath.Base(base)) || os.Rename(base+".pending", base+".claimed") != nil {
		return 1
	}
	if readJSON(base+".claimed", &j) != nil {
		return 1
	}
	os.Remove(base + ".claimed")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, e := os.Stat(base + ".stop"); e == nil {
					cancel()
					return
				}
			}
		}
	}()
	fmt.Println("Keework · Codex")
	x := work(ctx, j)
	if writeJSON(base+".result", x) != nil {
		return 1
	}
	if x.Reason != "" {
		fmt.Println(x.Reason)
		return 1
	}
	return 0
}
