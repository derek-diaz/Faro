package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/derek/faro/internal/coredns"
)

func postReview(t *testing.T, h *Handler, rule reviewedRule, want int) {
	t.Helper()
	body, _ := json.Marshal(rule)
	req := httptest.NewRequest(http.MethodPost, "/api/rule-review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	h.ruleReview(res, req)
	if res.Code != want {
		t.Fatalf("got %d, want %d: %s", res.Code, want, res.Body)
	}
}

func TestReviewTargetsCurrentDeviceAndRequiresExplicitReplacement(t *testing.T) {
	h, reloader, device := troubleshootingFixture(t)
	ctx := context.Background()
	res := httptest.NewRecorder()
	h.ruleReview(res, httptest.NewRequest("GET", fmt.Sprintf("/api/rule-review?domain=broken.example&device_id=%d", device.DeviceID), nil))
	var review struct {
		Devices  []string               `json:"affected_devices"`
		Targets  []ruleTarget           `json:"targets"`
		Decision coredns.DomainDecision `json:"decision"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &review); err != nil || len(review.Targets) != 2 || len(review.Devices) != 1 || review.Devices[0] != device.ClientIP || review.Decision.ManualBlock == nil || review.Decision.Protection.ID != device.ProtectionID {
		t.Fatalf("wrong review %s", res.Body)
	}
	rule := reviewedRule{Action: "allow", Domain: "broken.example", DeviceID: device.DeviceID, ProtectionID: device.ProtectionID}
	postReview(t, h, rule, 409)
	if reloader.calls != 0 {
		t.Fatal("review changed DNS")
	}
	rule.ReplaceID = review.Decision.ManualBlock.ID
	reloader.err = errors.New("rejected")
	postReview(t, h, rule, 500)
	if d := coredns.ExplainProtection(ctx, h.store, rule.Domain, rule.ProtectionID); d.ManualBlock == nil || d.Allowlist != nil {
		t.Fatal("failed reload did not restore rules")
	}
	reloader.err = nil
	postReview(t, h, rule, 200)
	d := coredns.ExplainDomainForClient(ctx, h.store, rule.Domain, device.ClientIP)
	if d.Action != "allowed" || d.Allowlist == nil || d.ManualBlock != nil || coredns.ExplainDomain(ctx, h.store, rule.Domain).Allowlist != nil {
		t.Fatalf("unexpected policy %#v", d)
	}
	rule.Action = "block"
	rule.ReplaceID = 0
	postReview(t, h, rule, 409)
	rule.ReplaceID = d.Allowlist.ID
	postReview(t, h, rule, 200)
	if _, err := h.store.DB.Exec("DELETE FROM device_protection_memberships"); err != nil {
		t.Fatal(err)
	}
	rule.ReplaceID = 0
	rule.Domain = "new.example"
	postReview(t, h, rule, 409)
}

func TestActiveTestsInvalidateDashboardCacheAndPreventConflictingBlocks(t *testing.T) {
	h, _, device := troubleshootingFixture(t)
	check := func(want int) {
		req := httptest.NewRequest("GET", "/api/dashboard", nil)

		res := httptest.NewRecorder()
		h.dashboard(res, req)
		var result struct {
			Trials []trialEntry `json:"active_trials"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || len(result.Trials) != want {
			t.Fatalf("bad dashboard %s", res.Body)
		}
	}
	check(0)
	startTrial(t, h, device)
	check(1)
	postReview(t, h, reviewedRule{Action: "block", Domain: "broken.example", DeviceID: device.DeviceID, ProtectionID: device.ProtectionID}, 409)
	if _, err := h.store.DB.Exec("UPDATE troubleshooting_exceptions SET expires_at=datetime('now','-1 minute')"); err != nil {
		t.Fatal(err)
	}
	h.dashboardMu.Lock()
	h.dashboardCache = dashboardCacheEntry{}
	h.dashboardMu.Unlock()
	check(0)
}

func TestUnknownDeviceRequiresExplicitProtection(t *testing.T) {
	h, _, device := troubleshootingFixture(t)
	for _, profile := range []int64{0, device.ProtectionID} {
		res := httptest.NewRecorder()
		h.ruleReview(res, httptest.NewRequest("GET", fmt.Sprintf("/api/rule-review?domain=broken.example&device_id=99999&protection_id=%d", profile), nil))
		var review struct {
			Assigned  bool
			ID        int64 `json:"protection_id"`
			Temporary bool  `json:"temporary_tests_available"`
			Decision  *coredns.DomainDecision
		}
		if err := json.Unmarshal(res.Body.Bytes(), &review); err != nil || review.Assigned || review.Temporary || review.ID != profile || (review.Decision != nil) != (profile != 0) {
			t.Fatalf("unsafe fallback %s", res.Body)
		}
	}
}
