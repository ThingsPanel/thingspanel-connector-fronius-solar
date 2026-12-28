package main

import (
	"context"
	"encoding/json"
	"fmt"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const sourceScopeExternal = "tp-979322754d7a00815e75eb8e49e0" // independent Python SHA256 of canonical discovery tuple
const sourceScopeRemote = "ohmpilot:component:700001"
const tenantA = "a1b2c3d4"
const tenantB = "e5f60718"
const accessA = "33333333-3333-4333-8333-333333333333"
const accessB = "44444444-4444-4444-8444-444444444444"
const deviceA = "55555555-5555-4555-8555-555555555555"
const deviceB = "66666666-6666-4666-8666-666666666666"
const scopedA = "svc-48e9c4a8539139a948001040f428c748"
const scopedB = "svc-5c7e43e340477ed9420554e7522e7666"
const scopedCrossAccess = "svc-e037ad1d2f032748b670e1ea7ebc0b66"

func authorityFixture(tenant, aid, id, platform string) (map[string]any, map[string]any, map[string]any) {
	cfg := map[string]any{"profile": ohmpilotMode, "component_id": "700001", "source_id": "scope-source", "base_url": "http://127.0.0.1:18080"}
	d := map[string]any{"id": id, "tenant_id": tenant, "service_access_id": aid, "device_number": platform, "is_enabled": "enabled", "activate_flag": "active", "protocol_config": marshal(map[string]any{"remote_id": sourceScopeRemote, "device_number": sourceScopeExternal}), "voucher": marshal(map[string]any{"username": "synthetic-token"})}
	a := map[string]any{"id": aid, "tenant_id": tenant, "voucher": marshal(cfg), "devices": []any{d}}
	return a, d, cfg
}
func TestStockScopedIdentityExactVectors(t *testing.T) {
	t.Setenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS", "127.0.0.1/32")
	if deviceNumber("scope-source", sourceScopeRemote) != sourceScopeExternal || stockDeviceNumber(tenantA, accessA, sourceScopeExternal) != scopedA || stockDeviceNumber(tenantB, accessB, sourceScopeExternal) != scopedB || stockDeviceNumber(tenantA, accessB, sourceScopeExternal) != scopedCrossAccess {
		t.Fatal("stock source identity vector mismatch")
	}
	for _, v := range []struct{ tenant, aid, id, number string }{{tenantA, accessA, deviceA, scopedA}, {tenantB, accessB, deviceB, scopedB}, {tenantA, accessB, deviceB, scopedCrossAccess}} {
		a, d, cfg := authorityFixture(v.tenant, v.aid, v.id, v.number)
		// Conflicting tenant-supplied internal aliases are never trusted.
		cfg["_tp_scope"] = "wrong"
		cfg["_tp_external_number"] = "wrong"
		cfg["device_number"] = "wrong"
		cfg["remote_id"] = "wrong"
		if e := classicAuthority(a, d, cfg); e != nil {
			t.Fatal(e)
		}
		if e := validateClassicBinding(v.id, "synthetic-token", cfg); e != nil {
			t.Fatal(e)
		}
	}
}
func TestStockAuthenticatedScopeReconciliation(t *testing.T) {
	t.Setenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS", "127.0.0.1/32")
	var body atomic.Value
	body.Store("[]")
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]string
		if r.Method != "POST" || r.URL.Path != "/api/v1/plugin/service/access/list" || r.Header.Get("Authorization") != "Bearer fixture-managed" || json.NewDecoder(r.Body).Decode(&q) != nil || q["service_identifier"] != "fronius-solar" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, "{\"data\":%s}", body.Load().(string))
	}))
	defer fixture.Close()
	info := sdk.ConnectorInfo{ServiceIdentifier: "fronius-solar", RuntimeToken: "fixture-managed", BackendURL: fixture.URL}
	h := newHandler(info)
	client := sdk.NewPlatformClient(info, nil)
	sync := func(rows ...map[string]any) {
		body.Store(marshal(rows))
		if e := reconcileOnce(context.Background(), client, h); e != nil {
			t.Fatal(e)
		}
	}
	keys := func() map[string]map[string]any { v, _ := h.snapshot(); return v }
	a, _, _ := authorityFixture(tenantA, accessA, deviceA, scopedA)
	b, _, _ := authorityFixture(tenantB, accessB, deviceB, scopedB)
	sync(a, b)
	if len(keys()) != 2 || value(keys()[deviceA], "_tp_scope") == value(keys()[deviceB], "_tp_scope") {
		t.Fatal("distinct authentic tenant/access bindings not retained")
	}
	cases := []struct {
		name string
		mut  func(map[string]any, map[string]any, map[string]any)
	}{
		{"foreign-device-tenant", func(a, d, cfg map[string]any) { d["tenant_id"] = tenantB }},
		{"foreign-device-access", func(a, d, cfg map[string]any) { d["service_access_id"] = accessB }},
		{"wrong-platform-scoped-number", func(a, d, cfg map[string]any) { d["device_number"] = scopedB }},
		{"external-in-platform-slot", func(a, d, cfg map[string]any) { d["device_number"] = sourceScopeExternal }},
		{"missing-external", func(a, d, cfg map[string]any) {
			d["protocol_config"] = marshal(map[string]any{"remote_id": sourceScopeRemote})
		}},
		{"wrong-external", func(a, d, cfg map[string]any) {
			d["protocol_config"] = marshal(map[string]any{"remote_id": sourceScopeRemote, "device_number": scopedA})
		}},
		{"wrong-remote", func(a, d, cfg map[string]any) {
			d["protocol_config"] = marshal(map[string]any{"remote_id": "ohmpilot:component:700002", "device_number": sourceScopeExternal})
		}},
		{"disabled-device", func(a, d, cfg map[string]any) { d["is_enabled"] = "disabled" }},
		{"inactive-device", func(a, d, cfg map[string]any) { d["activate_flag"] = "inactive" }},
		{"parent-tenant-missing", func(a, d, cfg map[string]any) { delete(a, "tenant_id") }},
		{"parent-access-missing", func(a, d, cfg map[string]any) { delete(a, "id") }},
		{"tenant-voucher-spoof", func(a, d, cfg map[string]any) {
			d["device_number"] = scopedB
			cfg["_tp_scope"] = marshal([]string{tenantB, accessB})
			cfg["_tp_external_number"] = sourceScopeExternal
			cfg["device_number"] = scopedA
			a["voucher"] = marshal(cfg)
		}},
		{"duplicate-protocol-field", func(a, d, cfg map[string]any) {
			d["protocol_config"] = fmt.Sprintf(`{"remote_id":%q,"device_number":"wrong","device_number":%q}`, sourceScopeRemote, sourceScopeExternal)
		}},
		{"duplicate-voucher-field", func(a, d, cfg map[string]any) {
			a["voucher"] = strings.Replace(marshal(cfg), `"source_id":"scope-source"`, `"source_id":"wrong","source_id":"scope-source"`, 1)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sync(a, b)
			aa, d, cfg := authorityFixture(tenantA, accessA, deviceA, scopedA)
			tc.mut(aa, d, cfg)
			sync(aa, b)
			k := keys()
			if len(k) != 1 || k[deviceB] == nil {
				t.Fatal("bad binding retained or unrelated tenant lost")
			}
		})
	}
	sync(a, b)
	// Duplicate ID across independent accesses must reject both copies, not let
	// later list order overwrite an existing classic scope.
	copyB, _, _ := authorityFixture(tenantB, accessB, deviceA, scopedB)
	sync(a, copyB, b)
	if len(keys()) != 0 {
		t.Fatal("duplicate access or device identity admitted")
	}
	sync(a, b)
	// Same tenant, different access and correctly recomputed platform number
	// cannot silently retarget an existing immutable platform device ID.
	moved, _, _ := authorityFixture(tenantA, accessB, deviceA, scopedCrossAccess)
	sync(moved)
	if len(keys()) != 0 {
		t.Fatal("changed native access did not require unbind")
	}
	// Current authoritative removal clears both classic entries.
	sync(a, b)
	sync()
	if len(keys()) != 0 {
		t.Fatal("removed bindings retained")
	}
}
