// Package local connects the trusted, bundled synthetic worker only. The
// process boundary is not a sandbox and cannot be enabled for hosted jobs.
package local

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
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

type Revisions struct {
	Base string `json:"baseSha"`
	Head string `json:"headSha"`
}
type Environments struct {
	Revisions
	Fixed string `json:"fixedSha"`
}

func (e Environments) Allows(pair Revisions) bool {
	return pair.Base == e.Base && (pair.Head == e.Head || pair.Head == e.Fixed)
}

var revisionID = regexp.MustCompile(`^[a-f0-9]{40}$`)

func (e Environments) Valid() bool {
	return revisionID.MatchString(e.Base) && revisionID.MatchString(e.Head) && revisionID.MatchString(e.Fixed) && e.Base != e.Head && e.Base != e.Fixed && e.Head != e.Fixed
}

func Catalog(ctx context.Context) (Environments, error) {
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	cmd := command(ctx, "--revisions")
	var out limited
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return Environments{}, err
	}
	var builds Environments
	if json.Unmarshal(out.Buffer.Bytes(), &builds) != nil || !builds.Valid() {
		return Environments{}, errors.New("fixture identity missing")
	}
	return builds, nil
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

type replayPlan struct {
	Browser   string            `json:"browser"`
	Signature string            `json:"signature"`
	Steps     []json.RawMessage `json:"steps"`
}

type reportIdentity struct {
	Version                                         int
	Engine, Dataset, Browser, Classification, Scope string
	Revisions                                       []string
	Seed                                            *int
	Transitions                                     int
	Stats                                           struct {
		Reason         string
		States, Pruned int
	}
}

func (r reportIdentity) matches(l scheduler.Lease) bool {
	return r.Scope == l.Scope && r.Version == 1 && r.Engine == "0.1.0" && r.Dataset == "address-v1" && r.Seed != nil && *r.Seed == l.Seed &&
		len(r.Revisions) == 2 && len(r.Revisions[0]) == 64 && len(r.Revisions[1]) == 64 &&
		strings.HasPrefix(r.Revisions[0], l.Base) && strings.HasPrefix(r.Revisions[1], l.Head)
}

// Recheck source integrity after queueing and prior to worker launch. Send
// only the narrow action contract, never a customer-controlled path.
func replayFrom(l scheduler.Lease) (replayPlan, error) {
	invalid := errors.New("replay source unavailable or invalid")
	if l.Source == nil || !time.Now().Before(l.Source.Expires) {
		return replayPlan{}, invalid
	}
	raw, err := ReadReport(l.Source.ID)
	sum := sha256.Sum256(raw)
	if err != nil || !bytes.Equal(sum[:], l.Source.Sum) {
		return replayPlan{}, invalid
	}
	var report struct {
		reportIdentity
		Finding struct {
			Minimal struct {
				Base []struct{ Action json.RawMessage }
			}
		}
	}
	if json.Unmarshal(raw, &report) != nil || !report.matches(l) || report.Classification != "confirmed" || report.Browser == "" {
		return replayPlan{}, invalid
	}
	f, err := confirmedFinding(raw)
	if err != nil {
		return replayPlan{}, err
	}
	plan := replayPlan{Browser: report.Browser, Signature: f.Signature}
	for _, frame := range report.Finding.Minimal.Base[1:] {
		if len(frame.Action) == 0 {
			return replayPlan{}, invalid
		}
		plan.Steps = append(plan.Steps, frame.Action)
	}
	return plan, nil
}

// Chromium can recreate its Default profile after the Playwright process
// has exited, while it handles the closed control pipe. On abnormal exit
// allow for these late writes and check again with a bounded backoff.
func removeScratch(path string, interrupted bool) error {
	err := os.RemoveAll(path)
	if !interrupted && err == nil {
		return nil
	}
	for _, delay := range []time.Duration{50, 150, 350, 700} {
		time.Sleep(delay * time.Millisecond)
		err = os.RemoveAll(path)
	}
	return err
}

func Execute(parent context.Context, q scheduler.Queue, l scheduler.Lease) error {
	ctx, cancel := context.WithDeadline(parent, l.Deadline)
	defer cancel()
	input := map[string]any{"runId": l.RunID, "baseSha": l.Base, "headSha": l.Head, "seed": l.Seed, "budget": l.Budget}
	if l.Scope != "" {
		input["scope"] = l.Scope
	}
	var plan replayPlan
	var err error
	if l.Source != nil {
		plan, err = replayFrom(l)
		if err != nil {
			return err
		}
		input["replay"] = plan
	}
	job, err := json.Marshal(input)
	if err != nil || len(job) > 4095 {
		return errors.New("invalid local worker input")
	}
	// A killed worker cannot run Playwright teardown. The coordinator owns
	// the private scratch directory until the worker has been reaped.
	scratch, err := os.MkdirTemp("", "bm-browser-")
	if err != nil {
		return errors.New("browser scratch unavailable")
	}
	interrupted := true
	defer func() {
		if err := removeScratch(scratch, interrupted); err != nil {
			slog.Error("browser scratch cleanup failed")
		}
	}()
	cmd := command(ctx)
	cmd.Env = append(cmd.Env, "TMPDIR="+scratch, "BM_PROGRESS=1")
	cmd.Stdin = bytes.NewReader(append(job, '\n'))
	var out workerStream
	cmd.Stdout = &out
	var last *scheduler.Progress
	finished := make(chan error, 1)
	go func() { finished <- cmd.Run() }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			snapshot := out.latest.Load()
			if last == snapshot {
				snapshot = nil
			} else {
				last = snapshot
			}
			if err := q.HeartbeatProgress(ctx, l, snapshot); err != nil {
				cancel()
				<-finished
				return err
			}
		case err := <-finished:
			if err != nil {
				return err
			}
			interrupted = false
			result, err := out.finish(l.Budget)
			if err != nil {
				return err
			}
			snapshot := out.latest.Load()
			data, err := ReadReport(result.ReportID)
			if err != nil {
				return err
			}
			var r reportIdentity
			if json.Unmarshal(data, &r) != nil || !r.matches(l) {
				return errors.New("evidence identity mismatch")
			}
			if r.Stats.States != len(snapshot.Nodes) || r.Transitions != snapshot.Transitions || r.Stats.Pruned != snapshot.Pruned {
				return errOutput
			}
			if l.Source != nil && (r.Browser != plan.Browser || (r.Stats.Reason != "replayed" && r.Stats.Reason != "signature-changed")) {
				return errors.New("wrong reproduction context")
			}
			verdict := "incomplete"
			expected := "incomplete"
			report := scheduler.Report{Progress: snapshot, ManagedJSON: true, ID: result.ReportID, Sum: sha256.Sum256(data), Size: len(data)}
			switch r.Classification {
			case "confirmed":
				report.Finding, err = confirmedFinding(data)
				if err != nil {
					return err
				}
				if l.Source != nil && (report.Finding.Signature != plan.Signature || r.Stats.Reason != "replayed") {
					return errors.New("wrong reproduction signature")
				}
				verdict = "blocking"
				expected = "regression"
			case "review":
				verdict = "review"
			case "passed":
				if r.Stats.Reason != "exhausted" {
					return errors.New("incomplete exploration reported a pass")
				}
				verdict = "pass"
				expected = "passed"
			case "incomplete", "flaky":
				// The synthetic wire format groups non-final outcomes.
			default:
				return errors.New("unsupported classification")
			}
			if result.Verdict != expected {
				return errors.New("inconsistent verdict")
			}
			return q.Publish(ctx, l, verdict, *result.Units, report)
		}
	}
}

// A reviewable observation is derived exclusively from validated worker
// evidence. Never trust a supplied label, rule or signature in a review.
type selection struct {
	ID, Label string
	Status    int
}
type pair struct{ Base, Candidate json.RawMessage }

var entityID = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
var cityLabel = regexp.MustCompile(`^[A-Za-z][A-Za-z .'-]{0,79}$`)

func (s selection) valid() bool {
	return s.Status == 200 && entityID.MatchString(s.ID) && cityLabel.MatchString(s.Label)
}
func (p pair) matches(expected, actual selection) bool {
	var frames []struct{ State struct{ Selection selection } }
	if json.Unmarshal(p.Base, &frames) != nil || len(frames) < 2 || len(frames) > 9 || frames[len(frames)-1].State.Selection != expected {
		return false
	}
	length := len(frames)
	frames = nil
	return json.Unmarshal(p.Candidate, &frames) == nil && len(frames) == length && frames[length-1].State.Selection == actual
}

func confirmedFinding(data []byte) (*scheduler.Finding, error) {
	var report struct {
		Rule    struct{ ID, Kind, Sink string }
		Finding struct {
			Classification string
			Diff           struct {
				Expected, Actual selection
				Signature        string
			}
			Original, Minimal pair
			Attempts          []pair
		}
	}
	invalid := errors.New("unverifiable synthetic finding")
	if json.Unmarshal(data, &report) != nil || report.Rule.ID != "selected-city" || report.Rule.Kind != "selectedEntityMatchesBaseline" || report.Rule.Sink != "city-selection" {
		return nil, invalid
	}
	f := report.Finding
	base, head := f.Diff.Expected, f.Diff.Actual
	if f.Classification != "confirmed" || !base.valid() || !head.valid() || base.ID == head.ID || len(f.Attempts) != 3 ||
		!f.Original.matches(base, head) || !f.Minimal.matches(base, head) {
		return nil, invalid
	}
	raw, err := json.Marshal([]string{"selection-v1", base.ID, head.ID})
	sum := sha256.Sum256(raw)
	if err != nil || hex.EncodeToString(sum[:]) != f.Diff.Signature {
		return nil, invalid
	}
	for _, replay := range f.Attempts {
		if !bytes.Equal(f.Original.Base, replay.Base) || !replay.matches(base, head) {
			return nil, invalid
		}
	}
	return &scheduler.Finding{
		Rule: report.Rule.ID, Signature: f.Diff.Signature, Confirmations: len(f.Attempts),
		ExpectedID: base.ID, ExpectedLabel: base.Label, ActualID: head.ID, ActualLabel: head.Label,
	}, nil
}
