// Package local connects the trusted, bundled synthetic worker only. The
// process boundary is not a sandbox and cannot be enabled for hosted jobs.
package local

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

type wire struct {
	Verdict  string `json:"verdict"`
	Units    *int   `json:"units"`
	ReportID string `json:"reportId"`
}
type limited struct{ Buffer bytes.Buffer }

func (w *limited) Write(b []byte) (int, error) {
	if w.Buffer.Len()+len(b) > 1024 {
		return 0, errors.New("oversize worker response")
	}
	return w.Buffer.Write(b)
}

// Limit inherited environment to the runtime and browser cache.
func command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "node", append([]string{"apps/cli/worker.ts"}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	if p := os.Getenv("PLAYWRIGHT_BROWSERS_PATH"); p != "" {
		cmd.Env = append(cmd.Env, "PLAYWRIGHT_BROWSERS_PATH="+p)
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
func Revisions(ctx context.Context) (string, string, error) {
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	cmd := command(ctx, "--revisions")
	var out limited
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", "", err
	}
	var pair struct {
		Base string `json:"baseSha"`
		Head string `json:"headSha"`
	}
	if json.Unmarshal(out.Buffer.Bytes(), &pair) != nil || len(pair.Base) != 40 || len(pair.Head) != 40 {
		return "", "", errors.New("fixture identity missing")
	}
	return pair.Base, pair.Head, nil
}

var reportID = regexp.MustCompile(`^[a-f0-9-]{36}$`)

func ReadReport(id string) ([]byte, error) {
	if !reportID.MatchString(id) {
		return nil, errors.New("malformed report identity")
	}
	root, err := os.OpenRoot(".branchmind")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.Join(id, "run.json")
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	const limit = 2 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid evidence")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !json.Valid(data) {
		return nil, errors.New("invalid evidence payload")
	}
	return data, nil
}

func Execute(parent context.Context, q scheduler.Queue, l scheduler.Lease) error {
	ctx, cancel := context.WithDeadline(parent, l.Deadline)
	defer cancel()
	job, _ := json.Marshal(map[string]any{"runId": l.RunID, "baseSha": l.Base, "headSha": l.Head, "seed": l.Seed, "budget": l.Budget})
	cmd := command(ctx)
	cmd.Stdin = bytes.NewReader(append(job, '\n'))
	var out limited
	cmd.Stdout = &out
	finished := make(chan error, 1)
	go func() { finished <- cmd.Run() }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := q.Heartbeat(ctx, l); err != nil {
				cancel()
				<-finished
				return err
			}
		case err := <-finished:
			if err != nil {
				return err
			}
			var result wire
			dec := json.NewDecoder(&out.Buffer)
			dec.DisallowUnknownFields()
			if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || result.Units == nil || *result.Units < 1 || *result.Units > l.Budget {
				return errors.New("invalid worker response")
			}
			data, err := ReadReport(result.ReportID)
			if err != nil {
				return err
			}
			var r struct {
				Version        int
				Engine         string
				Dataset        string
				Revisions      []string
				Seed           *int
				Classification string
			}
			if json.Unmarshal(data, &r) != nil || r.Version != 1 || r.Engine != "0.1.0" || r.Dataset != "address-v1" || r.Seed == nil || *r.Seed != l.Seed ||
				len(r.Revisions) != 2 || !strings.HasPrefix(r.Revisions[0], l.Base) || !strings.HasPrefix(r.Revisions[1], l.Head) {
				return errors.New("evidence identity mismatch")
			}
			verdict := "incomplete"
			expected := "incomplete"
			switch r.Classification {
			case "confirmed":
				verdict = "blocking"
				expected = "regression"
			case "passed":
				verdict = "pass"
				expected = "passed"
			}
			if result.Verdict != expected {
				return errors.New("inconsistent verdict")
			}
			return q.Publish(ctx, l, verdict, *result.Units, scheduler.Report{ID: result.ReportID, Sum: sha256.Sum256(data), Size: len(data)})
		}
	}
}
