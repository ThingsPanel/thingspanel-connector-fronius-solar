package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
)

// Stock CE v1.4.9 serviceDeviceNumber (333504939eac3723af937ed5e5171f3ecc3a0dc1,
// internal/service/device.go): scoped persisted identity is not the external
// number returned by discovery. This is a consistency check on the
// authenticated managed service-access response, not a substitute for auth.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var tenantPattern = regexp.MustCompile(`^[0-9a-f]{8}$`)

func nativeUUID(s string) bool   { return uuidPattern.MatchString(s) }
func nativeTenant(s string) bool { return tenantPattern.MatchString(s) || nativeUUID(s) }
func stockDeviceNumber(tenant, access, external string) string {
	digest := sha256.Sum256([]byte(tenant + ":" + access + ":" + external))
	return fmt.Sprintf("svc-%x", digest[:16])
}
func exactString(m map[string]any, k string) string { v, _ := m[k].(string); return v }

// These values are copied only from the authenticated SDK response; they
// cannot be supplied by a tenant voucher. Device scope must agree with its
// parent access, and the persisted external number must match discovery.
func classicAuthority(access, dev, cfg map[string]any) error {
	tenant := exactString(access, "tenant_id")
	aid := exactString(access, "id")
	id := exactString(dev, "id")
	if !nativeTenant(tenant) || !nativeUUID(aid) || !nativeUUID(id) ||
		exactString(dev, "tenant_id") != tenant || exactString(dev, "service_access_id") != aid ||
		exactString(dev, "is_enabled") != "enabled" || exactString(dev, "activate_flag") != "active" {
		return errors.New("classic native scope or active binding mismatch")
	}
	// The JSON strings are stored by stock. Reject duplicate keys in tenant
	// supplied voucher/protocol config before deriving their identity.
	for _, raw := range []any{access["voucher"], dev["protocol_config"]} {
		s, ok := raw.(string)
		if !ok || strictObjectKeys([]byte(s)) != nil {
			return errors.New("ambiguous classic native binding JSON")
		}
	}
	pc := parseMap(dev["protocol_config"])
	cfg["_tp_scope"] = marshal([]string{tenant, aid})
	cfg["_tp_external_number"] = exactString(pc, "device_number")
	cfg["remote_id"] = exactString(pc, "remote_id")
	cfg["device_number"] = exactString(dev, "device_number")
	// Exact fields used by runtime validation must not be whitespace aliases.
	if exactString(cfg, "_tp_external_number") != value(cfg, "_tp_external_number") ||
		exactString(cfg, "device_number") != value(cfg, "device_number") ||
		exactString(cfg, "remote_id") != value(cfg, "remote_id") {
		return errors.New("ambiguous classic native identity")
	}
	return nil
}

// Only reject duplicate identity rows if at least one copy is classic (or
// already held a classic binding); the original site's behavior stays intact.
func ambiguousClassic(accesses []map[string]any, current map[string]map[string]any) (map[string]bool, map[string]bool) {
	deviceCount, accessCount := map[string]int{}, map[string]int{}
	classicDevice, classicAccess := map[string]bool{}, map[string]bool{}
	for _, a := range accesses {
		aid := exactString(a, "id")
		accessCount[aid]++
		v := parseMap(a["voucher"])
		enabled := value(v, "profile") == ohmpilotMode
		if enabled {
			classicAccess[aid] = true
		}
		ds, _ := a["devices"].([]any)
		for _, item := range ds {
			dev, _ := item.(map[string]any)
			id := exactString(dev, "id")
			if id == "" {
				continue
			}
			deviceCount[id]++
			if enabled || value(current[id], "profile") == ohmpilotMode {
				classicDevice[id] = true
			}
		}
	}
	badDev, badAccess := map[string]bool{}, map[string]bool{}
	for id, n := range deviceCount {
		if n > 1 && classicDevice[id] {
			badDev[id] = true
		}
	}
	for id, n := range accessCount {
		if n > 1 && classicAccess[id] {
			badAccess[id] = true
		}
	}
	return badDev, badAccess
}
