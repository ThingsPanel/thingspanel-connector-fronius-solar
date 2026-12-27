package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSiteFixture(t *testing.T) {
	body := `{"Head":{"Status":{"Code":0},"Timestamp":"2026-12-27T12:00:00Z"},"Body":{"Data":{"Site":{"Mode":"bidirectional","P_PV":800,"P_Grid":-200,"P_Load":-600,"P_Akku":null,"E_Total":30000}}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/solar_api/v1/GetPowerFlowRealtimeData.fcgi" {
			t.Error("wrong route")
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	cfg := map[string]any{"base_url": srv.URL, "source_id": "lan-site"}
	assertDiscoveryEntry(t, cfg, "site")
	d, e := Discover(context.Background(), cfg)
	if e != nil || len(d) != 1 || d[0].ID != "site" {
		t.Fatalf("discover %v %v", d, e)
	}
	m, e := Collect(context.Background(), cfg)
	if e != nil || m["site"]["pv_power_w"] != float64(800) || m["site"]["grid_power_w"] != float64(-200) || m["site"]["energy_total_wh"] != float64(30000) {
		t.Fatalf("%v %v", m, e)
	}
	if _, ok := m["site"]["battery_power_w"]; ok {
		t.Fatal("null became a reading")
	}
	body = `{"Head":{"Status":{"Code":9}},"Body":{"Data":{"Site":{"P_PV":800}}}}`
	if _, e := Collect(context.Background(), cfg); e == nil {
		t.Fatal("API status ignored")
	}
}
func TestRedirectDenied(t *testing.T) {
	called := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 302) }))
	defer srv.Close()
	_, e := Collect(context.Background(), map[string]any{"base_url": srv.URL})
	if e == nil || called {
		t.Fatal("redirect unexpectedly followed")
	}
}
