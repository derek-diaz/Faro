package handlers

import (
	"errors"
	"net/http"
	"runtime"
	"time"

	"github.com/derek/faro/internal/db"
	"github.com/derek/faro/internal/retention"
)

type pruneInput struct {
	Action        string           `json:"action"`
	Confirm       bool             `json:"confirm"`
	Backup        string           `json:"backup"`
	Policy        db.StoragePolicy `json:"policy"`
	RetentionDays int              `json:"retention_days"`
	Compact       bool             `json:"compact"`
}

func (handler *Handler) maintenance(responseWriter http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet:
		stats, err := retention.Snapshot(request.Context(), handler.store)
		if err != nil {
			writeError(responseWriter, err)
			return
		}
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		writeJSON(responseWriter, http.StatusOK, map[string]any{
			"status":               "healthy",
			"process_memory_bytes": memory.Alloc,
			"uptime_seconds":       int64(time.Since(handler.startedAt).Seconds()),
			"storage":              stats,
		})
	case http.MethodPost:
		var input pruneInput
		if !decode(responseWriter, request, &input) {
			return
		}
		handler.storageAction(responseWriter, request, input)
	default:
		methodNotAllowed(responseWriter)
	}
}

func (h *Handler) storageAction(w http.ResponseWriter, r *http.Request, in pruneInput) {
	ctx := r.Context()
	s := h.store
	if in.Action != "preview" && !in.Confirm {
		writeBadRequest(w, errors.New("explicit confirmation required"))
		return
	}
	var result retention.Result
	var err error
	switch in.Action {
	case "preview":
		if err := in.Policy.Validate(); err != nil {
			writeBadRequest(w, err)
			return
		}
		counts, e := retention.Preview(ctx, s, in.Policy)
		if e != nil {
			writeError(w, e)
			return
		}
		backups, archiveErr := s.MigrationBackups(ctx, in.Policy)
		var eligible int64
		for _, b := range backups {
			if b.Eligible {
				eligible += b.Bytes
			}
		}
		writeJSON(w, 200, map[string]any{"counts": counts, "eligible": eligible, "archive_unavailable": archiveErr != nil})
		return
	case "policy":
		if err := in.Policy.Validate(); err != nil {
			writeBadRequest(w, err)
			return
		}
		h.configMu.Lock()
		defer h.configMu.Unlock()
		if !s.Maintenance.TryLock() {
			writeJSON(w, 409, map[string]string{"error": retention.ErrBusy.Error()})
			return
		}
		defer s.Maintenance.Unlock()
		err = s.SaveStoragePolicy(ctx, in.Policy)
	case "delete":
		if !s.Maintenance.TryLock() {
			writeBadRequest(w, retention.ErrBusy)
			return
		}
		defer s.Maintenance.Unlock()
		if in.Backup == "" {
			writeBadRequest(w, errors.New("select a backup"))
			return
		}
		var p db.StoragePolicy
		p, err = s.StoragePolicy(ctx)
		if err == nil {
			result.BackupsRemoved, err = s.CleanupBackups(ctx, p, in.Backup)
		}
	case "compact", "indexes":
		result, err = retention.Optimize(ctx, s, in.Action == "compact")
	case "cleanup":
		result, err = retention.CleanupPolicy(ctx, s, in.Policy)
	case "prune", "":
		if in.RetentionDays < retention.MinDays || in.RetentionDays > retention.MaxDays {
			writeBadRequest(w, errors.New("retention_days must be between 1 and 3650"))
			return
		}
		result, err = retention.Prune(ctx, s, in.RetentionDays, in.Compact)
	default:
		writeBadRequest(w, errors.New("unknown maintenance action"))
		return
	}
	if err != nil {
		writeJSON(w, 409, map[string]string{"error": err.Error() + ". Refresh storage to check any completed work."})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
