# Fronius Solar API V1 (LAN)

Apache-2.0 growth connector candidate: local read-only site power and energy via Fronius's documented V1 API. One configured installation = one ThingsPanel device; this is not discovery of all inverter hardware.

## Configuration and mapping

* `base_url`: actual inverter/Datamanager HTTP(S) base URL, e.g. `http://192.0.2.10` (documentation address). No userinfo/query/fragment. Local authenticated network/approved route only; enable the vendor's Solar API feature.
* `source_id`: a unique stable site identifier in ThingsPanel. Do not recycle across sites.
* `name`: optional display label.
* GET `/solar_api/v1/GetPowerFlowRealtimeData.fcgi`; success requires Head.Status.Code=0 and Body.Data.Site. Poll every 30s.
* `pv_power_w` = P_PV, `grid_power_w` = P_Grid (+ import/- export), `load_power_w` = P_Load (Fronius sign: negative consumption), `battery_power_w` = P_Akku (+ charge/- discharge). No absent/null field is replaced with zero.
* `energy_day_wh`, `energy_year_wh`, `energy_total_wh` from E_Day/E_Year/E_Total. These vendor fields may be null on some equipment; optional mode, meter location and source timestamp are preserved. `observed_at` is the poll time, not proof of source freshness.
* No command interface, history, external cloud or device-specific ratings.

Source: [Fronius official API V1 documentation](https://www.fronius.com/en/help-center/solar-energy/products/monitoring-control/solutions/open-interfaces/fronius-solar-api-json-); [Powerflow reference manual](https://www.fronius.com/de-de/germany/solarenergie/installateure-partner/technische-daten/alle-produkte/anlagen-monitoring/hardware/fronius-datamanager-2-0/undefined/~/downloads/Solar%20Energy/Operating%20Instructions/42%2C0410%2C2152.pdf#page=46).

## Test and deployment

`go test ./...` exercises synthetic local HTTP responses, failure status and redirect rejection. `go build .` builds the SDK executable. Configure the platform environment (`CONNECTOR_SERVICE_IDENTIFIER=fronius-solar`, `CONNECTOR_INSTANCE_ID`, backend, MQTT, managed identity) per Connector Kit's publishing guide. Build the provided Dockerfile; replace image reference and sign the catalog with the real image digest; zero digest is a placeholder. Register device template mapping the above telemetry names and bind the discovered site. No real hardware, installation or MQTT/full UI acceptance asserted.
