package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/derek/faro/internal/coredns"
	"github.com/derek/faro/internal/db"
)

type reviewedRule struct {
	Domain       string `json:"domain"`
	Action       string `json:"action"`
	DeviceID     int64  `json:"device_id"`
	ProtectionID int64  `json:"protection_id"`
	ReplaceID    int64  `json:"replace_id"`
}

type ruleTarget struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"is_default"`
}

func (handler *Handler) ruleReview(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		handler.readRuleReview(w, r)
	case http.MethodPost:
		handler.configMu.Lock()
		defer handler.configMu.Unlock()
		handler.saveReviewedRule(w, r)
	default:
		methodNotAllowed(w)
	}
}

// Never infer the owner of a historical request from a possibly reused IP.
func (handler *Handler) ruleDevice(ctx context.Context, id int64) (int64, string) {
	if id <= 0 {
		return 0, ""
	}
	_, address, err := handler.resolveDeviceReference(ctx, fmt.Sprintf("id:%d", id), "")
	if err != nil || address == "" {
		return 0, ""
	}
	profile, _, _ := protectionForDevice(ctx, handler.store.DB, id, address)
	return profile, address
}

func (handler *Handler) readRuleReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	domain, err := db.NormalizeDomain(q.Get("domain"))
	if err != nil {
		writeBadRequest(w, err)
		return
	}
	deviceID, _ := strconv.ParseInt(q.Get("device_id"), 10, 64)
	assigned, address := handler.ruleDevice(ctx, deviceID)
	target := assigned
	rows, err := handler.store.DB.QueryContext(ctx, `SELECT id,name,is_default FROM protection_profiles ORDER BY is_default DESC,name`)
	if err != nil {
		writeError(w, err)
		return
	}
	var targets []ruleTarget
	for rows.Next() {
		var t ruleTarget
		if err := rows.Scan(&t.ID, &t.Name, &t.Default); err != nil {
			rows.Close()
			writeError(w, err)
			return
		}
		targets = append(targets, t)
		if deviceID == 0 && q.Get("home") == "true" && t.Default {
			target = t.ID
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		writeError(w, err)
		return
	}
	if assigned == 0 && q.Get("protection_id") != "" {
		target, _ = strconv.ParseInt(q.Get("protection_id"), 10, 64)
	}
	var role string
	if err := handler.store.DB.QueryRowContext(ctx, `SELECT role FROM redundancy_state WHERE id=1`).Scan(&role); err != nil {
		writeError(w, err)
		return
	}
	result := map[string]any{
		"targets": targets, "protection_id": target, "client_ip": address, "assigned": assigned > 0,
		"temporary_tests_available": role == "standalone" && assigned > 0, "read_only": role == "replica",
	}
	if target > 0 {
		decision := coredns.ExplainProtection(ctx, handler.store, domain, target)
		if decision.Protection == nil {
			writeBadRequest(w, errors.New("refresh the protection selection"))
			return
		}
		devices, err := handler.affectedDevices(ctx, target)
		if err != nil {
			writeError(w, err)
			return
		}
		result["affected_devices"] = devices
		result["decision"] = decision
		var trial bool
		if err := handler.store.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM troubleshooting_exceptions WHERE protection_id=? AND domain=? AND julianday(expires_at)>julianday('now'))`, target, domain).Scan(&trial); err != nil {
			writeError(w, err)
			return
		}
		result["temporary"] = trial
		if assigned > 0 {
			actual := coredns.ExplainDomainForClient(ctx, handler.store, domain, address)
			if actual.Protection == nil {
				result["device_warning"] = actual.Reason
			}
		}
	}
	writeJSON(w, http.StatusOK, result)
}

// Use the current address for legacy assignments, counting each stable device once.
func (handler *Handler) affectedDevices(ctx context.Context, profileID int64) ([]string, error) {
	rows, err := handler.store.DB.QueryContext(ctx, `
  SELECT COALESCE(NULLIF(TRIM(d.name),''),NULLIF(TRIM(n.name),''),''),COALESCE(a.address,'')
  FROM devices d
  LEFT JOIN device_names n ON n.device_id=d.id AND n.source='unifi'
  LEFT JOIN device_addresses a ON a.id=(
    SELECT id FROM device_addresses WHERE device_id=d.id ORDER BY last_seen_at DESC,id DESC LIMIT 1
  )
  LEFT JOIN device_protection_memberships m ON m.device_id=d.id
  LEFT JOIN device_protection_assignments l ON l.client_ip=a.address
  WHERE COALESCE(m.protection_id,l.protection_id,(SELECT id FROM protection_profiles WHERE is_default=1))=?
  ORDER BY 1,2`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []string{}
	for rows.Next() {
		var name, ip string
		if err := rows.Scan(&name, &ip); err != nil {
			return nil, err
		}
		switch {
		case name == "" && ip == "":
			name = "Unnamed device"
		case name == "":
			name = ip
		case ip != "":
			name += " · " + ip
		}
		devices = append(devices, name)
	}
	return devices, rows.Err()
}

func (handler *Handler) saveReviewedRule(w http.ResponseWriter, r *http.Request) {
	var input reviewedRule
	if !decode(w, r, &input) {
		return
	}
	domain, err := db.NormalizeDomain(input.Domain)
	if err != nil {
		writeBadRequest(w, err)
		return
	}
	id := input.ProtectionID
	if id <= 0 || input.DeviceID < 0 || (input.Action != "allow" && input.Action != "block") {
		writeBadRequest(w, errors.New("choose a protection and an action"))
		return
	}
	ctx := r.Context()
	conflict := func() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "The protection or its rules changed. Review the current settings before saving."})
	}
	if input.DeviceID != 0 {
		if assigned, _ := handler.ruleDevice(ctx, input.DeviceID); assigned != id {
			conflict()
			return
		}
	}
	add, _ := domainQueriesFor("protection_allow_entries")
	remove, _ := domainQueriesFor("protection_block_entries")
	if input.Action == "block" {
		add, remove = remove, add
	}
	tx, err := handler.store.DB.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, err)
		return
	}
	defer tx.Rollback()
	var allowID, blockID int64
	var trial bool
	err = tx.QueryRowContext(ctx, `SELECT
 COALESCE((SELECT id FROM protection_allow_entries WHERE protection_id=p.id AND domain=?),0),
 COALESCE((SELECT id FROM protection_block_entries WHERE protection_id=p.id AND domain=?),0),
 EXISTS(SELECT 1 FROM troubleshooting_exceptions WHERE protection_id=p.id AND domain=? AND julianday(expires_at)>julianday('now'))
 FROM protection_profiles p WHERE p.id=?`, domain, domain, domain, id).Scan(&allowID, &blockID, &trial)
	if err != nil {
		conflict()
		return
	}
	opposite := blockID
	if input.Action == "block" {
		opposite = allowID
	}
	if opposite != input.ReplaceID || (trial && input.Action == "block") {
		conflict()
		return
	}
	var previous, created string
	if opposite != 0 {
		if err := tx.QueryRowContext(ctx, remove.find, opposite, id).Scan(&previous, &created); err != nil {
			writeError(w, err)
			return
		}
		if _, err := tx.ExecContext(ctx, remove.delete, opposite, id); err != nil {
			writeError(w, err)
			return
		}
	}
	result, err := tx.ExecContext(ctx, add.insert, id, domain)
	if err != nil {
		writeError(w, err)
		return
	}
	inserted, _ := result.RowsAffected()
	newID, _ := result.LastInsertId()
	if err := tx.Commit(); err != nil {
		writeError(w, err)
		return
	}
	if err := handler.reloader.Apply(ctx); err != nil {
		restoreCtx := context.WithoutCancel(ctx)
		rollback := func() error {
			undo, err := handler.store.DB.BeginTx(restoreCtx, nil)
			if err != nil {
				return err
			}
			defer undo.Rollback()
			if inserted > 0 {
				if _, err := undo.ExecContext(restoreCtx, add.delete, newID, id); err != nil {
					return err
				}
			}
			if opposite != 0 {
				if _, err := undo.ExecContext(restoreCtx, remove.restore, opposite, id, previous, created); err != nil {
					return err
				}
			}
			return undo.Commit()
		}()
		if rollback == nil {
			rollback = handler.reloader.Apply(restoreCtx)
		}
		writeError(w, fmt.Errorf("could not apply rule: %w", errors.Join(err, rollback)))
		return
	}
	writeJSON(w, http.StatusOK, coredns.ExplainProtection(ctx, handler.store, domain, id))
}
