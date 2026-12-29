// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-344b28a32e4a0be52a932b3c

package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"
)

// The Windows offline bundle already includes CPython's SQLite driver. Keep
// the helper inside the signed-off Go binary, isolated from user site packages.
// Only deltas cross stdin. Search and ranking never need a child process.
//
//go:embed memory_sqlite.py
var sqliteAdapter string

type memoryPatch struct {
	Op, Source, LastDay string
	History             []Cycle
	Notes               []Note
	Delete, Forget      []string
	Vectors             map[string]string
}
type memoryRead struct {
	OK, Migrated bool
	Note         *struct {
		Note
		Embedding string
	}
	History []Cycle
	LastDay string
}

// Snapshot of the last committed rows. Vector slices are immutable.
type memorySnapshot struct {
	rows        map[string]Note
	notes       []Note
	source, day string
	vectors     map[string][]float32
	history     []Cycle
}

var errMemoryIO = errors.New("本机记忆库读写失败，已保留原数据。请检查磁盘空间和安装目录，修复后重启。")

func memoryPython() string {
	exe, _ := os.Executable()
	if filepath.Base(filepath.Dir(exe)) == "engine" && runtime.GOOS == "windows" {
		return filepath.Join(filepath.Dir(exe), "..", "python", "python.exe")
	}
	if path := os.Getenv("KEEWORK_MEMORY_PYTHON"); filepath.IsAbs(path) {
		return path
	}
	if runtime.GOOS == "windows" {
		return "python.exe"
	}
	return "python3"
}
func (s *server) sqlite(req memoryPatch, p *Profile) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, e := json.Marshal(req)
	if e != nil {
		return errMemoryIO
	}
	cmd := exec.CommandContext(ctx, memoryPython(), "-I", "-S", "-B", "-X", "utf8", "-c", sqliteAdapter, filepath.Join(s.base, "memory.sqlite3"))
	silent(cmd)
	cmd.Stdin = bytes.NewReader(data)
	pipe, e := cmd.StdoutPipe()
	if e != nil || cmd.Start() != nil {
		return errMemoryIO
	}
	decoder := json.NewDecoder(pipe)
	var result memoryRead
	var notes []Note
	vectors := map[string][]float32{}
	for {
		result = memoryRead{}
		if e = decoder.Decode(&result); e != nil || result.Note == nil {
			break
		}
		row := result.Note
		notes = append(notes, row.Note)
		if row.Embedding != "" {
			if vec := unpack(row.Embedding); len(vec) > 0 {
				vectors[row.ID] = vec
			}
		}
	}
	if e != nil || !result.OK {
		cancel()
	}
	if cmd.Wait() != nil || !result.OK || e != nil {
		return errMemoryIO
	}
	if p != nil && !result.Migrated {
		p.Notes, p.History, p.LastDay = notes, result.History, result.LastDay
		p.vectorKey, p.vectors = req.Source, vectors
	}
	return nil
}
func packVector(v []float32) string {
	b := make([]byte, len(v)*4)
	for j, x := range v {
		binary.LittleEndian.PutUint32(b[4*j:], math.Float32bits(x))
	}
	return base64.StdEncoding.EncodeToString(b)
}
func snapshot(p *Profile) *memorySnapshot {
	m := &memorySnapshot{rows: map[string]Note{}, source: p.vectorKey, day: p.LastDay, history: slices.Clone(p.History), vectors: map[string][]float32{}}
	m.notes = slices.Clone(p.Notes)
	for _, n := range p.Notes {
		m.rows[n.ID] = n
		if v := p.vectors[n.ID]; n.Archived == 0 && len(v) > 0 {
			m.vectors[n.ID] = v
		}
	}
	return m
}
func (s *server) openMemory() error {
	p := s.profile
	req := memoryPatch{Op: "load", Source: p.indexSource()}
	if p.MemoryDB == 0 {
		req.Op = "migrate"
		req.Notes, req.History, req.LastDay = p.Notes, p.History, p.LastDay
	} else if p.MemoryDB != 1 {
		return errMemoryIO
	}
	if e := s.sqlite(req, p); e != nil {
		return e
	}
	s.memory = snapshot(p)
	p.MemoryDB = 1
	return nil
}

func (s *server) saveMemory() error {
	if s.memoryErr != nil {
		return s.memoryErr
	}
	p := s.profile
	if s.memory == nil {
		if !p.Policy.Enabled && len(p.Notes) == 0 && len(p.History) == 0 {
			return nil
		}
		if e := s.openMemory(); e != nil {
			return e
		}
	}
	p.maintainIndex()
	prev, next := s.memory, snapshot(p)
	patch := memoryPatch{Op: "save", Source: next.source, LastDay: next.day, History: next.history, Vectors: map[string]string{}}
	for _, n := range p.Notes {
		if prior, ok := prev.rows[n.ID]; !ok || prior != n {
			patch.Notes = append(patch.Notes, n)
		}
	}
	for id := range prev.rows {
		if _, ok := next.rows[id]; !ok {
			patch.Delete = append(patch.Delete, id)
		}
	}
	for id := range prev.vectors {
		if _, ok := next.vectors[id]; !ok {
			patch.Forget = append(patch.Forget, id)
		}
	}
	for id, v := range next.vectors {
		old := prev.vectors[id]
		if prev.source != next.source || len(old) == 0 || &old[0] != &v[0] {
			patch.Vectors[id] = packVector(v)
		}
	}
	if len(patch.Notes)+len(patch.Delete)+len(patch.Forget)+len(patch.Vectors) == 0 && prev.day == next.day && slices.Equal(prev.history, next.history) {
		return nil
	}
	if e := s.sqlite(patch, nil); e != nil {
		return e
	}
	s.memory = next
	return nil
}

func (s *server) commitMemory() error {
	if e := s.saveMemory(); e != nil {
		if m := s.memory; m != nil {
			p := s.profile
			p.Notes, p.History, p.LastDay = slices.Clone(m.notes), slices.Clone(m.history), m.day
			p.vectorKey, p.vectors = m.source, map[string][]float32{}
			for id, v := range m.vectors {
				p.vectors[id] = v
			}
		}
		return e
	}
	return nil
}
