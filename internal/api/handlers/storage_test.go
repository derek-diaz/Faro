package handlers

import (
	"bytes"
	"encoding/json"
	"github.com/derek/faro/internal/db"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestStoragePreviewRequiresConfirmationAndFreshPolicy(t *testing.T) {
	s, err := db.Open(filepath.Join(t.TempDir(), "faro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DB.Exec("INSERT INTO events(type,title,timestamp) VALUES('test','old',datetime('now','-12 days'))"); err != nil {
		t.Fatal(err)
	}
	h := &Handler{store: s, startedAt: time.Now()}
	call := func(input pruneInput, status int) string {
		body, _ := json.Marshal(input)
		rec := httptest.NewRecorder()
		h.maintenance(rec, httptest.NewRequest("POST", "/api/maintenance", bytes.NewReader(body)))
		if rec.Code != status {
			t.Fatalf("%s got %d: %s", input.Action, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	p := db.DefaultStoragePolicy()
	var preview struct{ Counts map[string]int }
	if err := json.Unmarshal([]byte(call(pruneInput{Action: "preview", Policy: p}, 200)), &preview); err != nil || preview.Counts["events"] != 1 {
		t.Fatal(err, preview)
	}
	for _, action := range []string{"policy", "prune", "cleanup", "compact", "indexes", "delete"} {
		call(pruneInput{Action: action, Policy: p}, 400)
	}
	updated := p
	updated.Events = 30
	call(pruneInput{Action: "policy", Policy: updated, Confirm: true}, 200)
	call(pruneInput{Action: "cleanup", Policy: p, Confirm: true}, 409)
	call(pruneInput{Action: "cleanup", Policy: updated, Confirm: true}, 200)
	var count int
	if err := s.DB.QueryRow("SELECT count(*) FROM events").Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
}

func TestCompactDecisionPreservesAPIFields(t *testing.T) {
	raw := `{"action":"allowed","reason":"","captured_at":"2026-10-01T00:00:00Z","confidence":"observed"}`
	decision := databaseRow([]string{"decision_metadata", "decision_reason", "rcode", "upstream"}, []any{raw, "saved reason", "NOERROR", "dns.example"})["decision"].(map[string]any)
	if decision["reason"] != "saved reason" || decision["response_code"] != "NOERROR" || decision["upstream"] != "dns.example" {
		t.Fatal(decision)
	}
	if len(fillDecision(metadataMap("{}"), "legacy", "resolver", "NOERROR")) != 0 {
		t.Fatal("invented provenance for legacy query")
	}
}
