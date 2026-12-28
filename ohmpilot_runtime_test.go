package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func freshFlow(fields string) string {
	return strings.Replace(flowJSON(fields), "2026-12-28T12:00:00Z", time.Now().UTC().Format(time.RFC3339), 1)
}
func TestClassicRuntimeDiscoveryReadAndReject(t *testing.T) {
	t.Setenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS", "127.0.0.1/32")
	var body atomic.Value
	body.Store(freshFlow(`"P_AC_Total":0,"Temperature":0,"State":"normal"`))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != ohmpilotFlowPath || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected method/path/auth")
			http.Error(w, "unexpected", 400)
			return
		}
		fmt.Fprint(w, body.Load().(string))
	}))
	defer srv.Close()
	cfg := map[string]any{"base_url": srv.URL, "source_id": "classic-1", "profile": ohmpilotMode, "component_id": "700001"}
	remote := "ohmpilot:component:700001"
	assertDiscoveryEntry(t, cfg, remote)
	d, e := Discover(context.Background(), cfg)
	if e != nil || len(d) != 1 || d[0].ID != remote {
		t.Fatalf("%v %v", d, e)
	}
	read := func() (map[string]any, error) { m, e := Collect(context.Background(), cfg); return m[remote], e }
	m, e := read()
	if e != nil || m["ohmpilot_power_w"] != float64(0) || m["ohmpilot_temperature_c"] != float64(0) || m["ohmpilot_flow_state"] != "normal" {
		t.Fatalf("%v %v", m, e)
	}
	body.Store(freshFlow(`"P_AC_Total":0,"Temperature":null,"State":"warning"`))
	m, e = read()
	if e != nil || m["ohmpilot_power_w"] != float64(0) || m["ohmpilot_temperature_c"] != nil || m["ohmpilot_flow_state"] != "warning" {
		t.Fatalf("%v %v", m, e)
	}
	body.Store(freshFlow(`"State":"fault"`))
	m, e = read()
	if e != nil || m["ohmpilot_power_w"] != nil || m["ohmpilot_temperature_c"] != nil || m["ohmpilot_flow_state"] != "fault" {
		t.Fatalf("%v %v", m, e)
	}
	good := freshFlow(`"P_AC_Total":12,"Temperature":23.5,"State":"normal"`)
	stale := strings.Replace(flowJSON(`"P_AC_Total":12,"State":"normal"`), "2026-12-28T12:00:00Z", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), 1)
	for _, bad := range []string{
		strings.Replace(good, `"700001":`, `"700003":`, 1),
		strings.Replace(good, `"Version":"12"`, `"Version":"9"`, 1),
		strings.Replace(good, `"Code":0`, `"Code":1`, 1),
		strings.Replace(good, `"P_AC_Total":12`, `"P_AC_Total":12,"p_ac_total":99`, 1),
		strings.Replace(good, `"P_AC_Total":12`, `"P_AC_Total":12,"P_AC_Total":99`, 1),
		strings.Replace(good, `"State":"normal"`, `"State":"unknown"`, 1),
		stale,
		good + " {}",
	} {
		body.Store(bad)
		if m, e = read(); e == nil || m != nil {
			t.Fatalf("accepted bad data %v", m)
		}
	}
	body.Store(good)
	for _, mut := range []map[string]any{
		{"component_id": "0"}, // only Eco 0
		{"component_id": "0700001"}, {"component_id": "7&Scope=System"}, {"profile": "ohmpilot-device"}, {"source_id": ""},
		{"base_url": "http://localhost:80"}, {"base_url": "http://192.0.2.1"}, {"base_url": srv.URL + "/arbitrary"}, {"base_url": srv.URL + "?"},
	} {
		bad := clone(cfg)
		for k, v := range mut {
			bad[k] = v
		}
		if m, e := Collect(context.Background(), bad); e == nil || m != nil {
			t.Fatalf("accepted invalid config %v", mut)
		}
	}
	before := calls.Load()
	t.Setenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS", "")
	if _, e := Collect(context.Background(), cfg); e == nil || calls.Load() != before {
		t.Fatal("missing allowlist made request")
	}
	t.Setenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS", "127.0.0.1/32,broken")
	if _, e := Collect(context.Background(), cfg); e == nil || calls.Load() != before {
		t.Fatal("invalid allowlist made request")
	}
	// The exact prior default does not need the new allowlist.
	site, e := Collect(context.Background(), map[string]any{"base_url": srv.URL, "source_id": "legacy"})
	if e != nil || site["site"]["pv_power_w"] != float64(100) || site["site"]["ohmpilot_power_w"] != nil {
		t.Fatalf("site changed %v %v", site, e)
	}
}

func TestClassicRuntimeMQTT(t *testing.T) {
	t.Setenv("FRONIUS_OHMPILOT_ALLOWED_CIDRS", "127.0.0.1/32")
	mosq, e := exec.LookPath("mosquitto")
	if e != nil {
		t.Skip("real loopback Mosquitto fixture requires executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	dir := t.TempDir()
	conf := filepath.Join(dir, "mosquitto.conf")
	passwdTool, e := exec.LookPath("mosquitto_passwd")
	if e != nil {
		t.Fatal("mosquitto_passwd required")
	}
	passwd := filepath.Join(dir, "passwd")
	for i, a := range [][]string{{"fixture-token", "synthetic-password"}, {"observer", "synthetic-observer"}} {
		flags := []string{"-b"}
		if i == 0 {
			flags = append(flags, "-c")
		}
		args := append(flags, passwd, a[0], a[1])
		if e := exec.Command(passwdTool, args...).Run(); e != nil {
			t.Fatal("fixture password file creation failed")
		}
	}
	acl := filepath.Join(dir, "acl")
	if e := os.WriteFile(acl, []byte("user fixture-token\ntopic write devices/telemetry\ntopic write devices/status/11223344-1111-4111-8111-112233445566\nuser observer\ntopic read devices/#\n"), 0600); e != nil {
		t.Fatal(e)
	}

	if e = os.WriteFile(conf, []byte(fmt.Sprintf("listener %d 127.0.0.1\nallow_anonymous false\npersistence false\npassword_file %s\nacl_file %s\n", port, passwd, acl)), 0600); e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, mosq, "-c", conf)
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	address := fmt.Sprintf("tcp://127.0.0.1:%d", port)
	for i := 0; i < 100; i++ {
		c, e := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 50*time.Millisecond)
		if e == nil {
			c.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	type msg struct {
		topic string
		data  []byte
	}
	events := make(chan msg, 20)
	sub := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(address).SetClientID("ohmpilot-test-observer").SetUsername("observer").SetPassword("synthetic-observer").SetAutoReconnect(false))
	tok := sub.Connect()
	if !tok.WaitTimeout(3*time.Second) || tok.Error() != nil {
		t.Fatal("fixture broker not available")
	}
	defer sub.Disconnect(100)
	tok = sub.Subscribe("devices/#", 0, func(_ mqtt.Client, m mqtt.Message) { events <- msg{m.Topic(), append([]byte(nil), m.Payload()...)} })
	if !tok.WaitTimeout(time.Second) || tok.Error() != nil {
		t.Fatal("subscribe failed")
	}
	var body atomic.Value
	body.Store(freshFlow(`"P_AC_Total":0,"Temperature":21.5,"State":"normal"`))
	oem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body.Load().(string)) }))
	defer oem.Close()
	voucher := map[string]any{"base_url": oem.URL, "source_id": "classic-1", "profile": ohmpilotMode, "component_id": "700001"}
	remote := "ohmpilot:component:700001"
	device := map[string]any{"id": "11223344-1111-4111-8111-112233445566", "device_number": stockDeviceNumber("1234abcd", "22334455-2222-4222-8222-223344556677", deviceNumber("classic-1", remote)), "tenant_id": "1234abcd", "service_access_id": "22334455-2222-4222-8222-223344556677", "is_enabled": "enabled", "activate_flag": "active", "protocol_config": marshal(map[string]any{"remote_id": remote, "device_number": deviceNumber("classic-1", remote)}), "voucher": marshal(map[string]any{"username": "fixture-token", "password": "synthetic-password"})}
	var access atomic.Value
	access.Store(marshal([]any{map[string]any{"id": "22334455-2222-4222-8222-223344556677", "tenant_id": "1234abcd", "voucher": marshal(voucher), "devices": []any{device}}}))
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/plugin/service/access/list" || r.Header.Get("Authorization") != "Bearer fixture-managed-token" {
			http.Error(w, "denied", 401)
			return
		}
		fmt.Fprintf(w, `{"data":%s}`, access.Load().(string))
	}))
	defer backend.Close()
	info := sdk.ConnectorInfo{ServiceIdentifier: "fronius-solar", RuntimeToken: "fixture-managed-token", BackendURL: backend.URL, MQTTBroker: address}
	h := newHandler(info)
	platform := sdk.NewPlatformClient(info, nil)
	sync := func() {
		if e := reconcileOnce(ctx, platform, h); e != nil {
			t.Fatal(e)
		}
	}
	sync()
	cfg, tokens := h.snapshot()
	if tokens["11223344-1111-4111-8111-112233445566"] != "fixture-token" || value(cfg["11223344-1111-4111-8111-112233445566"], "remote_id") != remote {
		t.Fatal("binding missing")
	}
	h.publishTelemetry(ctx)
	got := map[string][]byte{}
	for len(got) < 2 {
		select {
		case event := <-events:
			got[event.topic] = event.data
		case <-time.After(3 * time.Second):
			t.Fatal("telemetry/status missing")
		}
	}
	var telemetry map[string]any
	if e := json.Unmarshal(got["devices/telemetry"], &telemetry); e != nil || telemetry["ohmpilot_power_w"] != float64(0) || telemetry["ohmpilot_temperature_c"] != 21.5 || string(got["devices/status/11223344-1111-4111-8111-112233445566"]) != "1" {
		t.Fatalf("bad runtime output %v", telemetry)
	}
	noEvents := func() {
		h.publishTelemetry(ctx)
		select {
		case event := <-events:
			t.Fatalf("unexpected output %s", event.topic)
		case <-time.After(250 * time.Millisecond):
		}
	}
	body.Store(freshFlow(`"State":"invalid"`))
	noEvents()
	body.Store(freshFlow(`"P_AC_Total":33,"Temperature":null,"State":"normal"`))
	// Authenticated backend returns a mismatched device number; binding must be cleared.
	device["device_number"] = "wrong-number"
	access.Store(marshal([]any{map[string]any{"id": "22334455-2222-4222-8222-223344556677", "tenant_id": "1234abcd", "voucher": marshal(voucher), "devices": []any{device}}}))
	sync()
	noEvents()
	cfg, _ = h.snapshot()
	if len(cfg) != 0 {
		t.Fatal("wrong binding retained")
	}
	device["device_number"] = stockDeviceNumber("1234abcd", "22334455-2222-4222-8222-223344556677", deviceNumber("classic-1", remote))
	access.Store(marshal([]any{map[string]any{"id": "22334455-2222-4222-8222-223344556677", "tenant_id": "1234abcd", "voucher": marshal(voucher), "devices": []any{device}}}))
	sync()
	h.publishTelemetry(ctx)
	got = map[string][]byte{}
	for len(got) < 2 {
		select {
		case event := <-events:
			got[event.topic] = event.data
		case <-time.After(3 * time.Second):
			t.Fatal("recovered output missing")
		}
	}
	telemetry = map[string]any{}
	if e := json.Unmarshal(got["devices/telemetry"], &telemetry); e != nil || telemetry["ohmpilot_power_w"] != float64(33) || telemetry["ohmpilot_temperature_c"] != nil {
		t.Fatalf("recovery/null wrong %v", telemetry)
	}
	// Rotated wrong broker credentials must be rejected; no invented success.
	device["voucher"] = marshal(map[string]any{"username": "fixture-token", "password": "wrong-synthetic"})
	access.Store(marshal([]any{map[string]any{"id": "22334455-2222-4222-8222-223344556677", "tenant_id": "1234abcd", "voucher": marshal(voucher), "devices": []any{device}}}))
	sync()
	noEvents()
	access.Store("[]")
	sync()
	noEvents()
	cfg, tokens = h.snapshot()
	if len(cfg) != 0 || len(tokens) != 0 || len(h.clients) != 0 {
		t.Fatal("unbind incomplete")
	}
}
