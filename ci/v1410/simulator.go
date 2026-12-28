// Independent synthetic fixture only, not connector runtime.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

func main() {
	bind := flag.String("bind", "127.0.0.1", "isolated fixture address")
	port := flag.Int("port", 0, "fixture port")
	state := flag.String("state", "", "synthetic phase file")
	ready := flag.String("ready", "", "optional local test marker")
	flag.Parse()
	if (*bind != "127.0.0.1" && *bind != "172.31.219.240") || *port < 0 || *port > 65535 || *state == "" {
		panic("isolated fixture arguments required")
	}
	l, err := net.Listen("tcp", net.JoinHostPort(*bind, strconv.Itoa(*port)))
	if err != nil {
		panic("fixture listen failed")
	}
	if *ready != "" {
		if err = os.WriteFile(*ready, []byte(strconv.Itoa(l.Addr().(*net.TCPAddr).Port)), 0600); err != nil {
			panic("fixture marker failed")
		}
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", 405)
			return
		}
		if r.URL.RequestURI() != "/solar_api/v1/GetPowerFlowRealtimeData.fcgi" {
			http.NotFound(w, r)
			return
		}
		data, e := os.ReadFile(*state)
		if e != nil || len(data) > 1000 {
			http.Error(w, "fixture unavailable", 503)
			return
		}
		var st struct{ Phase string }
		if json.Unmarshal(data, &st) != nil {
			http.Error(w, "fixture unavailable", 503)
			return
		}
		var power, temp any
		status := "normal"
		component := "700001"
		pv, load := 800, -500
		switch st.Phase {
		case "baseline":
			power, temp = 412.5, 28.25
		case "wrong-component":
			power, temp = 998, 99
			component = "700003"
		case "recovery":
			power, temp = 0, 0
			status = "warning"
			pv, load = 1200, -600
		case "null-temperature":
			power, temp = 77.25, nil
			status = "fault"
			pv, load = 1200, -600
		case "post-unbind":
			power, temp = 1111.25, 67.5
			pv, load = 1200, -600
		default:
			http.Error(w, "fixture unavailable", 503)
			return
		}
		row := map[string]any{"Head": map[string]any{"Status": map[string]any{"Code": 0}, "Timestamp": time.Now().UTC().Format(time.RFC3339), "RequestArguments": map[string]any{}}, "Body": map[string]any{"Data": map[string]any{"Version": "12", "Site": map[string]any{"P_PV": pv, "P_Grid": -100, "P_Load": load, "P_Akku": nil, "E_Total": 30000}, "Smartloads": map[string]any{"Ohmpilots": map[string]any{component: map[string]any{"P_AC_Total": power, "Temperature": temp, "State": status}, "700002": map[string]any{"P_AC_Total": 999, "Temperature": 99, "State": "normal"}}, "OhmpilotEcos": map[string]any{"0": map[string]any{"P_AC_Total": 444, "Temperature_1": 60, "State_HR1": "normal"}}}}}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(row)
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	if e := srv.Serve(l); e != nil {
		fmt.Fprintln(os.Stderr, "fixture stopped")
		os.Exit(1)
	}
}
