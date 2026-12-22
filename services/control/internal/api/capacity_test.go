//go:build capacity

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nk10nikhil/BranchMind/services/control/internal/scheduler"
)

// Run only in a fresh socket-only cluster. Exercise HTTP handlers and actual
// PostgreSQL contention, but use synthetic settlement to isolate queue costs.
func TestAdmissionCapacity(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Fatal("use make capacity")
	}
	ctx := t.Context()
	db := pool(t, "bm_api")
	admin := pool(t, "bm_migrate")
	q := scheduler.Queue{Pool: pool(t, "bm_scheduler")}
	var fresh bool
	if err := admin.QueryRow(ctx, "SELECT current_setting('listen_addresses')='' AND NOT EXISTS(SELECT FROM runs)").Scan(&fresh); err != nil || !fresh {
		t.Fatal("requires empty synthetic database", err)
	}
	app, err := New(db, origin, revisions)
	if err != nil {
		t.Fatal(err)
	}
	users := make([]client, 6)
	for i := range users {
		users[i] = login(t, app, "alice")
	}
	bob := login(t, app, "bob")
	for i := 1; i < 3; i++ {
		project := check(t, users[0].request("POST", "projects", fmt.Sprintf(`{"name":"Worker %d","slug":"p-%d"}`, i, i), ""), 201)["id"].(string)
		users[i].project = project
		users[i+3].project = project
	}
	type sample struct {
		response *httptest.ResponseRecorder
		micros   int64
	}
	burst := func(total int, fn func(int) *httptest.ResponseRecorder) []sample {
		ready := make(chan struct{})
		results := make(chan sample, total)
		for i := range total {
			go func() {
				<-ready
				start := time.Now()
				r := fn(i)
				results <- sample{r, time.Since(start).Microseconds()}
			}()
		}
		close(ready)
		out := make([]sample, total)
		for i := range out {
			out[i] = <-results
		}
		return out
	}
	start := time.Now()
	requests := burst(60, func(i int) *httptest.ResponseRecorder {
		c := users[i%len(users)]
		return c.request("POST", "projects/"+c.project+"/runs", fmt.Sprintf(`{"baseSha":"%s","headSha":"%s","seed":%d,"budget":60}`, revisions.Base, revisions.Head, i), fmt.Sprintf("capacity-%d", i))
	})
	var admitted, limited, reads []int64
	ids := make([]string, 0, 40)
	for _, r := range requests {
		switch r.response.Code {
		case 202:
			ids = append(ids, check(t, r.response, 202)["id"].(string))
			admitted = append(admitted, r.micros)
		case 429:
			if r.response.Header().Get("Retry-After") == "" {
				t.Fatal("missing backpressure signal")
			}
			limited = append(limited, r.micros)
		default:
			t.Fatalf("unexpected admission response %d", r.response.Code)
		}
	}
	if len(admitted) != 40 || len(limited) != 20 {
		t.Fatal("incorrect admission quota", len(admitted), len(limited))
	}
	initial := make([]scheduler.Lease, 0, 2)
	for range 2 {
		l, err := q.Claim(ctx)
		if err != nil || l.OrgID != users[0].org {
			t.Fatal("failed to fill noisy slots", err)
		}
		initial = append(initial, l)
	}
	if _, err = q.Claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("tenant exceeded slots", err)
	}
	quietStart := time.Now()
	quietID := check(t, bob.intake("quiet", 42), 202)["id"].(string)
	quiet, err := q.Claim(ctx)
	if err != nil || quiet.RunID != quietID || quiet.OrgID != bob.org {
		t.Fatal("quiet tenant starved", err)
	}
	wait := time.Since(quietStart).Microseconds()
	if err = q.Complete(ctx, quiet, "incomplete", 1); err != nil {
		t.Fatal(err)
	}
	for _, l := range initial {
		if err = q.Complete(ctx, l, "incomplete", 1); err != nil {
			t.Fatal(err)
		}
	}
	for range len(ids) - len(initial) {
		l, err := q.Claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = q.Complete(ctx, l, "incomplete", 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range burst(80, func(i int) *httptest.ResponseRecorder {
		return users[i%len(users)].request("GET", "runs/"+ids[i%len(ids)], "", "")
	}) {
		got := check(t, r.response, 200)
		if got["status"] != "completed" || got["verdict"] != "incomplete" {
			t.Fatal("lost result", got)
		}
		reads = append(reads, r.micros)
	}
	var settled bool
	if err = admin.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM runs)=41 AND (SELECT count(*) FROM usage_ledger)=41
 AND (SELECT count(*) FROM usage_reservations WHERE settled_at IS NULL)=0
 AND (SELECT sum(used)=41 AND sum(reserved)=0 FROM quotas)
 AND NOT EXISTS(SELECT FROM jobs WHERE NOT done)`).Scan(&settled); err != nil || !settled {
		t.Fatal("settlement mismatch", err)
	}
	percentile := func(v []int64) int64 { slices.Sort(v); return v[int(math.Ceil(float64(len(v))*.95))-1] }
	stats := db.Stat()
	evidence, err := json.Marshal(map[string]any{
		"scope": "local-handler-queue", "durationMs": time.Since(start).Milliseconds(), "quietAdmissionToClaimUs": wait,
		"poolMax": stats.MaxConns(), "poolWaitCount": stats.EmptyAcquireCount(), "settled": 41,
		"admissionP95Us": percentile(admitted), "rejectionP95Us": percentile(limited), "readP95Us": percentile(reads),
		"acceptedUs": admitted, "throttledUs": limited, "readsUs": reads,
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(string(evidence))
}
