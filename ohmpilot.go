package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Classic PowerFlow component mode only. The dedicated DeviceId namespace
// is intentionally not a runtime option until owner commissioning proves it.
const ohmpilotMode = "ohmpilot-classic"
const ohmpilotFlowPath = "/solar_api/v1/GetPowerFlowRealtimeData.fcgi"

type classicConfig struct {
	endpoint   *url.URL
	id, remote string
}

func classicProfile(cfg map[string]any) (classicConfig, bool, error) {
	var p classicConfig
	mode, present := cfg["profile"]
	if !present || mode == "" || mode == "site" {
		if raw, ok := cfg["component_id"]; ok && raw != "" {
			return p, false, errors.New("component_id requires explicit classic profile")
		}
		return p, false, nil
	}
	if mode != ohmpilotMode {
		return p, false, errors.New("unsupported Fronius profile")
	}
	id, ok := cfg["component_id"].(string)
	n, e := strconv.ParseUint(id, 10, 64)
	if !ok || e != nil || strconv.FormatUint(n, 10) != id || value(cfg, "source_id") == "" {
		return p, true, errors.New("explicit canonical ComponentId and stable source_id required")
	}
	// No shared proxy, DNS resolution, arbitrary path, credentials or redirects.
	u, e := endpoint(cfg, "base_url", false)
	if e != nil || u.Path != "" && u.Path != "/" || u.RawPath != "" || u.ForceQuery || u.Opaque != "" {
		return p, true, errors.New("classic profile needs literal IP base URL, no path/query")
	}
	ip, e := netip.ParseAddr(u.Hostname())
	if e != nil || ip.Zone() != "" || ip.Is4In6() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return p, true, errors.New("classic endpoint IP rejected")
	}
	if port := u.Port(); port != "" {
		n, e := strconv.ParseUint(port, 10, 16)
		if e != nil || n == 0 {
			return p, true, errors.New("invalid endpoint port")
		}
	}
	allowed := false
	for _, raw := range strings.Split(getenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS"), ",") {
		prefix, e := netip.ParsePrefix(strings.TrimSpace(raw))
		if e != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() || prefix != prefix.Masked() {
			return p, true, errors.New("operator classic egress CIDRs missing/invalid")
		}
		if prefix.Contains(ip) {
			allowed = true
		}
	}
	if !allowed {
		return p, true, errors.New("classic endpoint outside approved CIDRs")
	}
	return classicConfig{endpoint: u, id: id, remote: "ohmpilot:component:" + id}, true, nil
}

type classicEnvelope struct {
	Head struct {
		Status           struct{ Code *int }
		Timestamp        string
		RequestArguments map[string]json.RawMessage
	}
	Body struct {
		Data struct {
			Version    string
			Smartloads struct {
				Ohmpilots map[string]*struct {
					P_AC_Total, Temperature *float64
					State                   string
				}
			}
		}
	}
}

// Reject ambiguous key aliases as Go's standard typed decoder matches
// struct fields case-insensitively; bound nesting and full payload below.
func strictObjectKeys(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 64 {
			return errors.New("JSON nesting exceeded")
		}
		t, e := d.Token()
		if e != nil {
			return e
		}
		switch t {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return e
				}
				s, ok := k.(string)
				if !ok {
					return errors.New("invalid key")
				}
				f := strings.ToLower(s)
				if seen[f] {
					return errors.New("ambiguous JSON key")
				}
				seen[f] = true
				if e := walk(depth + 1); e != nil {
					return e
				}
			}
			t, e = d.Token()
			if e != nil || t != json.Delim('}') {
				return errors.New("invalid object")
			}
		case json.Delim('['):
			for d.More() {
				if e := walk(depth + 1); e != nil {
					return e
				}
			}
			t, e = d.Token()
			if e != nil || t != json.Delim(']') {
				return errors.New("invalid array")
			}
		}
		return nil
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("extra JSON data")
	}
	return nil
}

func readClassic(ctx context.Context, p classicConfig) (map[string]any, error) {
	u := withPath(p.endpoint, ohmpilotFlowPath)
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return nil, errors.New("invalid classic request")
	}
	req.Header.Set("Accept", "application/json")
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	// A fresh, literal-IP-only connection with standard TLS verification.
	tr.DialContext = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := c.Do(req)
	if e != nil {
		return nil, errors.New("classic request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("classic HTTP %d", resp.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if e != nil || len(b) > 8<<20 {
		return nil, errors.New("classic response unreadable/oversize")
	}
	var f classicEnvelope
	if strictObjectKeys(b) != nil || json.Unmarshal(b, &f) != nil {
		return nil, errors.New("invalid/ambiguous classic JSON")
	}
	if f.Head.Status.Code == nil || *f.Head.Status.Code != 0 || len(f.Head.RequestArguments) != 0 {
		return nil, errors.New("unsuccessful/wrong classic envelope")
	}
	now := time.Now()
	at, e := time.Parse(time.RFC3339, f.Head.Timestamp)
	if e != nil || now.Sub(at) > 5*time.Minute || at.Sub(now) > 30*time.Second {
		return nil, errors.New("invalid/stale classic timestamp")
	}
	v, e := strconv.Atoi(f.Body.Data.Version)
	if e != nil || v < 10 || strconv.Itoa(v) != f.Body.Data.Version {
		return nil, errors.New("unsupported classic PowerFlow version")
	}
	row := f.Body.Data.Smartloads.Ohmpilots[p.id]
	if row == nil {
		return nil, errors.New("selected classic component unavailable")
	}
	switch row.State {
	case "normal", "min-temperature", "legionella-protection", "fault", "warning", "boost":
	default:
		return nil, errors.New("unknown classic state")
	}
	out := map[string]any{"ohmpilot_flow_state": row.State, "source_timestamp": f.Head.Timestamp, "observed_at": now.UTC().Format(time.RFC3339)}
	putNumber(out, "ohmpilot_power_w", row.P_AC_Total)
	putNumber(out, "ohmpilot_temperature_c", row.Temperature)
	return out, nil
}

// A reconciled binding must be exactly the originally discovered component.
// Preserve the site's legacy behavior when this optional profile is absent.
func validateClassicBinding(id, token string, cfg map[string]any) error {
	p, enabled, e := classicProfile(cfg)
	if e != nil {
		return e
	}
	if !enabled {
		return nil
	}
	var scope []string
	external := deviceNumber(value(cfg, "source_id"), p.remote)
	if !nativeUUID(id) || token == "" || value(cfg, "remote_id") != p.remote ||
		value(cfg, "_tp_external_number") != external ||
		json.Unmarshal([]byte(value(cfg, "_tp_scope")), &scope) != nil || len(scope) != 2 ||
		!nativeTenant(scope[0]) || !nativeUUID(scope[1]) ||
		value(cfg, "device_number") != stockDeviceNumber(scope[0], scope[1], external) {
		return errors.New("classic binding does not match discovered identity")
	}
	return nil
}
