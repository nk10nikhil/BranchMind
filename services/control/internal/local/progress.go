package local

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

var errOutput = errors.New("invalid fixture stream")

// cmd.Wait synchronizes final access to the receipt. The ticker sees only a
// single immutable snapshot, even if the database is slower than the worker.
type workerStream struct {
	line    []byte
	frames  int
	latest  atomic.Pointer[scheduler.Progress]
	receipt *wire
}

func (s *workerStream) Write(data []byte) (int, error) {
	n := len(data)
	for len(data) > 0 {
		part, rest, complete := bytes.Cut(data, []byte{'\n'})
		if s.receipt != nil || len(s.line)+len(part) > 16384 {
			return 0, errOutput
		}
		s.line = append(s.line, part...)
		data = rest
		if !complete {
			break
		}
		if !s.parse() {
			return 0, errOutput
		}
		s.line = s.line[:0]
	}
	return n, nil
}

// Use pointers on the wire to distinguish zero/false from omitted or null.
func decodeSnapshot(line []byte) (*scheduler.Progress, bool) {
	var frame struct {
		Transitions *int `json:"transitions"`
		Pruned      *int `json:"pruned"`
		Nodes       []struct {
			From       *int   `json:"from"`
			Action     string `json:"action"`
			Difference *bool  `json:"difference"`
		} `json:"nodes"`
	}
	if json.Unmarshal(line, &frame, json.RejectUnknownMembers(true)) != nil || frame.Transitions == nil || frame.Pruned == nil || frame.Nodes == nil || len(frame.Nodes) > 250 {
		return nil, false
	}
	p := &scheduler.Progress{Transitions: *frame.Transitions, Pruned: *frame.Pruned, Nodes: make([]scheduler.Node, len(frame.Nodes))}
	for i, n := range frame.Nodes {
		if n.From == nil || n.Difference == nil {
			return nil, false
		}
		p.Nodes[i] = scheduler.Node{From: *n.From, Action: n.Action, Difference: *n.Difference}
	}
	return p, p.Valid()
}

func (s *workerStream) parse() bool {
	if p, ok := decodeSnapshot(s.line); ok {
		old := s.latest.Load()
		if old != nil && (p.Transitions <= old.Transitions || p.Pruned < old.Pruned || len(p.Nodes) < len(old.Nodes) ||
			!slices.Equal(p.Nodes[:len(old.Nodes)], old.Nodes)) {
			return false
		}
		s.frames++
		if s.frames > 1204 {
			return false
		}
		s.latest.Store(p)
		return true
	}
	var receipt wire
	if len(s.line) > 1024 || json.Unmarshal(s.line, &receipt, json.RejectUnknownMembers(true)) != nil ||
		receipt.ReportID == "" || receipt.Verdict == "" || receipt.Units == nil {
		return false
	}
	s.receipt = &receipt
	return true
}

func (s *workerStream) finish(budget int) (wire, error) {
	w := s.receipt
	if len(s.line) != 0 || w == nil || *w.Units < 1 || *w.Units > budget || s.latest.Load() == nil {
		return wire{}, errOutput
	}
	return *w, nil
}
