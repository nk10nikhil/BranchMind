package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"time"

	"github.com/nk10nikhil/BranchMind/services/control/internal/local"
)

// Keep the public contract independent from filesystem paths, attempt IDs
// and evidence contents. Both routes must verify the same immutable bytes.
type evidenceManifest struct {
	Version      int       `json:"version"`
	Run          string    `json:"runId"`
	Project      string    `json:"projectId"`
	ConfigDigest string    `json:"configDigest"`
	Report       string    `json:"reportId"`
	Bytes        int64     `json:"bytes"`
	SHA256       string    `json:"sha256"`
	ContentType  string    `json:"contentType"`
	Expires      time.Time `json:"expiresAt"`
}

type evidenceRef struct {
	metadata     evidenceManifest
	metadataOnly bool
}

func manifest(ctx context.Context, s scope, r *http.Request) (any, error) {
	return evidence(ctx, s, r.PathValue("id"), true)
}

func report(ctx context.Context, s scope, r *http.Request) (any, error) {
	return evidence(ctx, s, r.PathValue("id"), false)
}

func evidence(ctx context.Context, s scope, id string, metadataOnly bool) (any, error) {
	m := evidenceManifest{Version: 1, ContentType: "application/json"}
	err := s.tx.QueryRow(ctx, `SELECT r.id,r.project_id,r.config_digest,p.report_id,p.bytes,encode(p.sha256,'hex'),p.expires_at
	 FROM runs r JOIN reports p ON (r.org_id,r.id)=(p.org_id,p.run_id)
	 WHERE r.org_id=$1 AND r.id=$2 AND r.status='completed' AND p.expires_at>clock_timestamp()`, s.org, id).
		Scan(&m.Run, &m.Project, &m.ConfigDigest, &m.Report, &m.Bytes, &m.SHA256, &m.Expires)
	if err != nil {
		return nil, err
	}
	m.Expires = m.Expires.UTC()
	action := "report.requested"
	if metadataOnly {
		action = "manifest.requested"
	}
	return evidenceRef{m, metadataOnly}, record(ctx, s, action, id)
}

// Read only after the authorization and audit transaction commits. Preserve
// the original JSON encoding so consumers can reproduce the manifest digest.
func (ref evidenceRef) respond(w http.ResponseWriter, status int) {
	m := ref.metadata
	payload, err := local.ReadReport(m.Report)
	sum := sha256.Sum256(payload)
	if err != nil || !uuid.MatchString(m.Report) || int64(len(payload)) != m.Bytes || hex.EncodeToString(sum[:]) != m.SHA256 || !time.Now().Before(m.Expires) {
		fail(w, problem{410, "evidence_unavailable", "Request a fresh synthetic run."})
		return
	}
	if ref.metadataOnly {
		write(w, status, m)
		return
	}
	w.Header().Set("Content-Type", m.ContentType+"; charset=utf-8")
	w.WriteHeader(status)
	if _, err = w.Write(payload); err != nil {
		slog.Warn("report response interrupted")
	}
}
