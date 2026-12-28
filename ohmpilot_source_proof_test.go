package main

// Synthetic source-contract proof only. No runtime/SDK route or real device
// call; test helpers explicitly accept only loopback fixture HTTP URLs.
import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const flowPath = "/solar_api/v1/GetPowerFlowRealtimeData.fcgi"
const devicePath = "/solar_api/v1/GetOhmPilotRealtimeData.cgi"

type ohmHead struct {
	Status           struct{ Code *int }
	Timestamp        string
	RequestArguments struct{ DeviceClass, Scope, DeviceId string }
}
type ohmFlowFields struct {
	P_AC_Total, Temperature *float64
	State                   string
}
type ohmFlowEnvelope struct {
	Head ohmHead
	Body struct {
		Data struct {
			Version    string
			Smartloads struct{ Ohmpilots map[string]*ohmFlowFields }
		}
	}
}
type ohmDetailEnvelope struct {
	Head ohmHead
	Body struct {
		Data *struct {
			Details                                  struct{ Model, Manufacturer, Serial, Software, Hardware string }
			CodeOfState                              *int
			PowerReal_PAC_Sum, Temperature_Channel_1 *float64
		}
	}
}
type ohmFixtureIdentity struct {
	deviceID, serial, hardware, software string
}

func numericID(s string, max uint64) bool {
	n, e := strconv.ParseUint(s, 10, 64)
	return e == nil && n <= max && strconv.FormatUint(n, 10) == s
}
func validOhmHead(h ohmHead) bool {
	if h.Status.Code == nil || *h.Status.Code != 0 {
		return false
	}
	_, e := time.Parse(time.RFC3339, h.Timestamp)
	return e == nil
}
func ohmMeasured(power, temp *float64, stateKey string, state any) (map[string]any, error) {
	out := map[string]any{stateKey: state}
	for _, v := range []struct {
		key   string
		value *float64
	}{{"ohmpilot_power_w", power}, {"ohmpilot_temperature_c", temp}} {
		if v.value == nil {
			continue
		}
		if math.IsNaN(*v.value) || math.IsInf(*v.value, 0) {
			return nil, errors.New("nonfinite measurement")
		}
		out[v.key] = *v.value
	}
	// A state alone is valid diagnostic observation, not measured zero.
	return out, nil
}
func fixtureReadFlow(ctx context.Context, base, component string) (map[string]any, error) {
	if !numericID(component, math.MaxUint64) {
		return nil, errors.New("explicit numeric component ID required")
	}
	u, e := endpoint(map[string]any{"base_url": base}, "base_url", false)
	if e != nil || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Scheme != "http" || u.Path != "" {
		return nil, errors.New("isolated fixture URL required")
	}
	var f ohmFlowEnvelope
	if e = getJSON(ctx, withPath(u, flowPath), "", &f); e != nil {
		return nil, e
	}
	if !validOhmHead(f.Head) || f.Head.RequestArguments.Scope != "" || f.Head.RequestArguments.DeviceClass != "" || f.Head.RequestArguments.DeviceId != "" {
		return nil, errors.New("wrong PowerFlow envelope")
	}
	v, e := strconv.Atoi(f.Body.Data.Version)
	if e != nil || v < 10 || strconv.Itoa(v) != f.Body.Data.Version {
		return nil, errors.New("unsupported flow version")
	}
	row := f.Body.Data.Smartloads.Ohmpilots[component]
	if row == nil {
		return nil, errors.New("configured classic component missing")
	}
	switch row.State {
	case "normal", "min-temperature", "legionella-protection", "fault", "warning", "boost":
	default:
		return nil, errors.New("unknown state")
	}
	return ohmMeasured(row.P_AC_Total, row.Temperature, "ohmpilot_flow_state", row.State)
}
func fixtureReadDetail(ctx context.Context, base string, id ohmFixtureIdentity) (map[string]any, error) {
	if !numericID(id.deviceID, 65535) || id.serial == "" || id.hardware == "" || id.software == "" {
		return nil, errors.New("explicit device ID and commissioned identity required")
	}
	u, e := endpoint(map[string]any{"base_url": base}, "base_url", false)
	if e != nil || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Scheme != "http" || u.Path != "" {
		return nil, errors.New("isolated fixture URL required")
	}
	u = withPath(u, devicePath)
	q := u.Query()
	q.Set("Scope", "Device")
	q.Set("DeviceId", id.deviceID)
	u.RawQuery = q.Encode()
	var f ohmDetailEnvelope
	if e = getJSON(ctx, u, "", &f); e != nil {
		return nil, e
	}
	a := f.Head.RequestArguments
	if !validOhmHead(f.Head) || a.DeviceClass != "OhmPilot" || a.Scope != "Device" || a.DeviceId != id.deviceID || f.Body.Data == nil {
		return nil, errors.New("wrong dedicated envelope or device")
	}
	row := f.Body.Data
	if row.Details.Model != "Ohmpilot" || row.Details.Manufacturer != "Fronius" || row.Details.Serial != id.serial || row.Details.Hardware != id.hardware || row.Details.Software != id.software {
		return nil, errors.New("wrong commissioned device identity/revision")
	}
	if row.CodeOfState == nil || *row.CodeOfState < 0 || *row.CodeOfState > 5 {
		return nil, errors.New("unknown operating state")
	}
	return ohmMeasured(row.PowerReal_PAC_Sum, row.Temperature_Channel_1, "ohmpilot_device_state_code", *row.CodeOfState)
}

func flowJSON(fields string) string {
	return fmt.Sprintf(`{"Head":{"Status":{"Code":0},"Timestamp":"2026-12-28T12:00:00Z","RequestArguments":{}},"Body":{"Data":{"Version":"12","Site":{"P_PV":100,"P_Load":-50},"Smartloads":{"Ohmpilots":{"700001":{%s},"700002":{"P_AC_Total":999,"Temperature":99,"State":"normal"}},"OhmpilotEcos":{"0":{"P_AC_Total":444,"State_HR1":"normal","Temperature_1":60}}}}}}`, fields)
}
func detailJSON(fields string) string {
	return fmt.Sprintf(`{"Head":{"Status":{"Code":0},"Timestamp":"2026-12-28T12:00:00Z","RequestArguments":{"Scope":"Device","DeviceId":"7","DeviceClass":"OhmPilot"}},"Body":{"Data":{"Details":{"Model":"Ohmpilot","Manufacturer":"Fronius","Serial":"synthetic-serial","Hardware":"3","Software":"1.0.19-1"},%s}}}`, fields)
}
func TestOhmpilotOriginalPowerFlowSourceContract(t *testing.T) {
	body := flowJSON(`"P_AC_Total":0,"Temperature":0,"State":"normal"`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != flowPath || r.URL.RawQuery != "" {
			t.Error("unexpected route")
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	read := func() (map[string]any, error) { return fixtureReadFlow(context.Background(), srv.URL, "700001") }
	m, e := read()
	if e != nil || m["ohmpilot_power_w"] != float64(0) || m["ohmpilot_temperature_c"] != float64(0) {
		t.Fatalf("literal zeros lost %v %v", m, e)
	}
	// Real original site reader keeps its original site fields, not Ohmpilot.
	site, e := Collect(context.Background(), map[string]any{"base_url": srv.URL})
	if e != nil || site["site"]["pv_power_w"] != float64(100) || site["site"]["load_power_w"] != float64(-50) || site["site"]["ohmpilot_power_w"] != nil {
		t.Fatal("original site behavior changed")
	}
	body = flowJSON(`"P_AC_Total":0,"Temperature":null,"State":"warning"`)
	m, e = read()
	if e != nil || m["ohmpilot_power_w"] != float64(0) || m["ohmpilot_flow_state"] != "warning" || len(m) != 2 {
		t.Fatalf("null/diagnostic %v %v", m, e)
	}
	body = flowJSON(`"Temperature":23.5,"State":"fault"`)
	m, e = read()
	if e != nil || m["ohmpilot_temperature_c"] != 23.5 || m["ohmpilot_flow_state"] != "fault" || len(m) != 2 {
		t.Fatalf("missing field or fault hidden %v %v", m, e)
	}
	body = flowJSON(`"State":"normal"`)
	m, e = read()
	if e != nil || len(m) != 1 {
		t.Fatal("missing channels fabricated")
	}
	good := flowJSON(`"P_AC_Total":125,"Temperature":23.5,"State":"normal"`)
	for _, bad := range []string{
		strings.Replace(good, `"700001":`, `"700003":`, 1),
		strings.Replace(good, `"Version":"12"`, `"Version":"9"`, 1),
		strings.Replace(good, `"Code":0`, `"Code":5`, 1),
		strings.Replace(good, `"State":"normal"`, `"State":"unexpected"`, 1),
		strings.Replace(good, `"Temperature":23.5`, `"Temperature":"23.5"`, 1),
		strings.Replace(good, `"Timestamp":"2026-12-28T12:00:00Z"`, `"Timestamp":"invalid"`, 1),
	} {
		body = bad
		if m, e = read(); e == nil || m != nil {
			t.Fatalf("unsupported flow accepted %v", m)
		}
	}
	body = good
	if m, e = fixtureReadFlow(context.Background(), srv.URL, "0"); e == nil || m != nil {
		t.Fatal("mistook Eco or device-id for classic component")
	}
	if m, e = fixtureReadFlow(context.Background(), "http://192.0.2.1", "700001"); e == nil || m != nil {
		t.Fatal("non-fixture host allowed")
	}
}

func TestOhmpilotDedicatedDeviceScopeSourceContract(t *testing.T) {
	body := detailJSON(`"PowerReal_PAC_Sum":0,"Temperature_Channel_1":24.5,"CodeOfState":0`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != devicePath || q.Get("Scope") != "Device" || q.Get("DeviceId") != "7" || len(q) != 2 {
			t.Error("unexpected route")
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	id := ohmFixtureIdentity{"7", "synthetic-serial", "3", "1.0.19-1"}
	read := func() (map[string]any, error) { return fixtureReadDetail(context.Background(), srv.URL, id) }
	m, e := read()
	if e != nil || m["ohmpilot_power_w"] != float64(0) || m["ohmpilot_temperature_c"] != 24.5 {
		t.Fatalf("measurements %v %v", m, e)
	}
	body = detailJSON(`"PowerReal_PAC_Sum":0,"Temperature_Channel_1":null,"CodeOfState":3`)
	m, e = read()
	if e != nil || len(m) != 2 || m["ohmpilot_device_state_code"] != 3 || m["ohmpilot_power_w"] != float64(0) {
		t.Fatalf("fault/omitted temperature %v %v", m, e)
	}
	body = detailJSON(`"Temperature_Channel_1":0,"CodeOfState":4`)
	m, e = read()
	if e != nil || len(m) != 2 || m["ohmpilot_temperature_c"] != float64(0) || m["ohmpilot_device_state_code"] != 4 {
		t.Fatalf("no fabricated power %v %v", m, e)
	}
	good := detailJSON(`"PowerReal_PAC_Sum":125,"Temperature_Channel_1":24.5,"CodeOfState":0`)
	for _, bad := range []string{
		strings.Replace(good, `"DeviceId":"7"`, `"DeviceId":"8"`, 1),
		strings.Replace(good, `"Scope":"Device"`, `"Scope":"System"`, 1),
		strings.Replace(good, `"DeviceClass":"OhmPilot"`, `"DeviceClass":"Inverter"`, 1),
		strings.Replace(good, `"Model":"Ohmpilot"`, `"Model":"OhmpilotEco"`, 1),
		strings.Replace(good, `"Serial":"synthetic-serial"`, `"Serial":"other"`, 1),
		strings.Replace(good, `"Hardware":"3"`, `"Hardware":"other"`, 1),
		strings.Replace(good, `"Software":"1.0.19-1"`, `"Software":"other"`, 1),
		strings.Replace(good, `"CodeOfState":0`, `"CodeOfState":6`, 1),
		strings.Replace(good, `"CodeOfState":0`, `"CodeOfState":null`, 1),
		strings.Replace(good, `"Code":0`, `"Code":7`, 1),
	} {
		body = bad
		if m, e = read(); e == nil || m != nil {
			t.Fatalf("invalid identity/state admitted %v", m)
		}
	}
	for _, v := range []string{"", "-1", "65536", "007", "7&Scope=System", "700001"} {
		bad := id
		bad.deviceID = v
		if m, e = fixtureReadDetail(context.Background(), srv.URL, bad); e == nil || m != nil {
			t.Fatal("invalid dedicated ID admitted")
		}
	}
}
