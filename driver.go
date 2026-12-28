package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func Schema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"base_url"}, "properties": map[string]any{"base_url": map[string]any{"type": "string", "title": "Fronius LAN base URL"}, "name": map[string]any{"type": "string", "title": "设备名称"}, "profile": map[string]any{"type": "string", "title": "采集对象", "enum": []string{"site", ohmpilotMode}, "default": "site"}, "component_id": map[string]any{"type": "string", "title": "经典 Ohmpilot ComponentId（仅选此模式时填写）"}}}
}

type powerFlow struct {
	Head struct {
		Status struct {
			Code *int `json:"Code"`
		} `json:"Status"`
		Timestamp string `json:"Timestamp"`
	} `json:"Head"`
	Body struct {
		Data struct {
			Site *struct {
				Mode                                                 string
				Meter_Location                                       string
				P_PV, P_Grid, P_Load, P_Akku, E_Day, E_Year, E_Total *float64
			} `json:"Site"`
		} `json:"Data"`
	} `json:"Body"`
}

func readSite(ctx context.Context, cfg map[string]any) (map[string]any, error) {
	u, e := endpoint(cfg, "base_url", false)
	if e != nil {
		return nil, e
	}
	var p powerFlow
	if e = getJSON(ctx, withPath(u, "/solar_api/v1/GetPowerFlowRealtimeData.fcgi"), "", &p); e != nil {
		return nil, e
	}
	if p.Head.Status.Code == nil || *p.Head.Status.Code != 0 || p.Body.Data.Site == nil {
		return nil, fmt.Errorf("Fronius API status not successful or Site missing")
	}
	x := p.Body.Data.Site
	m := map[string]any{}
	putNumber(m, "pv_power_w", x.P_PV)
	putNumber(m, "grid_power_w", x.P_Grid)
	putNumber(m, "load_power_w", x.P_Load)
	putNumber(m, "battery_power_w", x.P_Akku)
	putNumber(m, "energy_day_wh", x.E_Day)
	putNumber(m, "energy_year_wh", x.E_Year)
	putNumber(m, "energy_total_wh", x.E_Total)
	if len(m) == 0 {
		return nil, fmt.Errorf("no available site measurements")
	}
	if x.Mode != "" {
		m["site_mode"] = x.Mode
	}
	if x.Meter_Location != "" {
		m["meter_location"] = x.Meter_Location
	}
	if p.Head.Timestamp != "" {
		if _, e := time.Parse(time.RFC3339, p.Head.Timestamp); e != nil {
			return nil, fmt.Errorf("invalid Fronius source timestamp")
		}
		m["source_timestamp"] = p.Head.Timestamp
	}
	m["observed_at"] = time.Now().UTC().Format(time.RFC3339)
	return m, nil
}
func Discover(ctx context.Context, cfg map[string]any) ([]Device, error) {
	p, enabled, e := classicProfile(cfg)
	if e != nil {
		return nil, e
	}
	if enabled {
		if _, e := readClassic(ctx, p); e != nil {
			return nil, e
		}
		n := value(cfg, "name")
		if n == "" {
			n = "Fronius Ohmpilot " + p.id
		}
		return []Device{{ID: p.remote, Name: n, Description: "Fronius classic Ohmpilot component monitoring"}}, nil
	}
	if _, e := readSite(ctx, cfg); e != nil {
		return nil, e
	}
	n := strings.TrimSpace(value(cfg, "name"))
	if n == "" {
		n = "Fronius PV site"
	}
	return []Device{{ID: "site", Name: n, Description: "Fronius V1 site power flow (read-only)"}}, nil
}
func Collect(ctx context.Context, cfg map[string]any) (map[string]map[string]any, error) {
	p, enabled, e := classicProfile(cfg)
	if e != nil {
		return nil, e
	}
	if enabled {
		m, e := readClassic(ctx, p)
		if e != nil {
			return nil, e
		}
		return map[string]map[string]any{p.remote: m}, nil
	}
	m, e := readSite(ctx, cfg)
	if e != nil {
		return nil, e
	}
	return map[string]map[string]any{"site": m}, nil
}
