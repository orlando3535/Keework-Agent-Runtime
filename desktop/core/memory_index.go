// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-328a53209f6192557e436e43

package main

import (
	"errors"
	"hash/fnv"
	"math"
	"strings"
	"unicode"
)

// Offline feature hashing, not a neural embedding. Version the feature space:
// changing normalization or dimensions must invalidate persisted vectors.
const localIndex = "local/kw-lexical-v1"
const localDimensions = 512
const indexBatch = 16

func (p *Profile) indexSource() string {
	if p.Policy.Endpoint == "" {
		return localIndex
	}
	return p.Policy.Endpoint + "/" + p.Policy.Embedding
}

func localVector(text string) []float32 {
	v := make([]float32, localDimensions)
	feature := func(key string, weight float32) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(key))
		x := h.Sum32()
		if x>>31 != 0 {
			weight = -weight
		}
		v[x%localDimensions] += weight
	}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		r := []rune(word)
		if len(r) <= 1 {
			feature("w"+word, 1)
			continue
		}
		for i := 1; i < len(r); i++ {
			feature("g"+string(r[i-1:i+1]), 1)
		}
		if !strings.ContainsFunc(word, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			feature("w"+word, 2)
		}
	}
	mask := concepts(text)
	for i := range topics {
		if mask&(1<<i) != 0 {
			feature("c"+topics[i][0], 3)
		}
	}
	var norm float64
	for _, x := range v {
		norm += float64(x) * float64(x)
	}
	if norm == 0 {
		return nil
	}
	norm = math.Sqrt(norm)
	for i := range v {
		v[i] = float32(float64(v[i]) / norm)
	}
	return v
}
func indexable(n Note, scope string) bool {
	return n.Archived == 0 && (n.Scope == "" || n.Scope == scope) && !unsafeNote(n.Text) && (strings.IndexFunc(n.Text, unicode.IsLetter) >= 0 || strings.IndexFunc(n.Text, unicode.IsDigit) >= 0)
}

func (p *Profile) maintainIndex() {
	key := p.indexSource()
	if p.vectorKey != key || p.vectors == nil {
		p.vectorKey, p.vectors = key, map[string][]float32{}
	}
	active := make(map[string]bool, len(p.Notes))
	for _, n := range p.Notes {
		if n.Archived != 0 {
			continue
		}
		active[n.ID] = true
		if p.Policy.Enabled && key == localIndex && len(p.vectors[n.ID]) != localDimensions && !unsafeNote(n.Text) {
			p.vectors[n.ID] = localVector(n.Text)
		}
	}
	for id := range p.vectors {
		if !active[id] {
			delete(p.vectors, id)
		}
	}
}
func (p *Profile) searchScores(scope string, q request) map[string]int {
	if !p.Policy.Enabled || strings.TrimSpace(q.Text) == "" || unsafeNote(q.Text) {
		return nil
	}
	if p.indexSource() != localIndex {
		return p.scoreVectors(scope, q.Packet)
	}
	query := localVector(clip(q.Text, 600))
	scores := map[string]int{}
	if len(query) == 0 || p.vectorKey != localIndex {
		return scores
	}
	for _, n := range p.Notes {
		if n.Archived > 0 || n.Scope != "" && n.Scope != scope {
			continue
		}
		if v := p.vectors[n.ID]; len(v) == len(query) {
			score := cosine(query, v)
			// Single collisions in the hash space must not displace lexical matches.
			if score < 25 {
				score = 0
			}
			scores[n.ID] = score
		}
	}
	return scores
}

func (p *Profile) indexStats(scope string) object {
	total, indexed := 0, 0
	for _, n := range p.Notes {
		if !indexable(n, scope) {
			continue
		}
		total++
		if p.vectorKey == p.indexSource() && len(p.vectors[n.ID]) > 0 {
			indexed++
		}
	}
	return object{"total": total, "indexed": indexed, "local": p.indexSource() == localIndex}
}

// Only the desktop coordinator may submit a packet, never the renderer.
// Snapshot IDs are checked again after each provider request. A failed batch
// leaves the old vectors intact. Nothing in the request can change note text.
func (s *server) indexStep(scope string, q request) (any, error) {
	p := s.profile
	if s.readonly || !p.Policy.Enabled {
		return nil, errors.New("请先启用记忆")
	}
	key := p.indexSource()
	if q.Op == "prefs.index.list" {
		ids := []string{}
		for _, n := range p.Notes {
			if indexable(n, scope) && (q.Kind != "missing" || len(p.vectors[n.ID]) == 0) {
				ids = append(ids, n.ID)
			}
		}
		return object{"ids": ids, "source": key, "local": key == localIndex}, nil
	}
	if q.Source != key || len(q.Watch) > indexBatch {
		return nil, errors.New("索引配置已改变，请重新开始")
	}
	selected := map[string]bool{}
	for _, id := range q.Watch {
		selected[id] = true
	}
	docs := []Note{}
	for _, n := range p.Notes {
		if selected[n.ID] && indexable(n, scope) {
			docs = append(docs, Note{ID: n.ID, Text: n.Text})
		}
	}
	if q.Op == "prefs.index.inputs" {
		return object{"endpoint": p.Policy.Endpoint, "model": p.Policy.Embedding, "source": key, "docs": docs}, nil
	}
	if q.Op != "prefs.index.apply" || q.Packet.Source != key {
		return nil, errors.New("索引任务已失效")
	}
	batch := map[string][]float32{}
	dimension := 0
	for _, n := range docs {
		var v []float32
		if key == localIndex {
			v = localVector(n.Text)
		} else {
			v = unpack(q.Packet.Docs[n.ID])
		}
		if len(v) == 0 || dimension != 0 && len(v) != dimension {
			return nil, errors.New("返回的向量无效，已保留原索引")
		}
		dimension = len(v)
		batch[n.ID] = v
	}
	if p.vectorKey != key || p.vectors == nil {
		p.vectorKey, p.vectors = key, map[string][]float32{}
	}
	for id, v := range batch {
		p.vectors[id] = v
	}
	if err := s.commitMemory(); err != nil {
		return nil, err
	}
	return object{"written": len(batch)}, nil
}
