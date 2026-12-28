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

## Optional classic Ohmpilot monitoring (unreleased candidate)

The default site configuration and its stable device number are unchanged. To discover exactly one separately bound **classic Ohmpilot** component, set:
* `profile=ohmpilot-classic`, a distinct stable `source_id`, and `component_id` as the exact owner-confirmed decimal **string** from the classic PowerFlow `Smartloads.Ohmpilots` object. Do not use a DeviceId, the Eco object, or a guessed ID. A configuration without a profile (or with `profile=site` and no component ID) retains the original site behavior.
* The operator must set service environment `FRONIUS_OHMPILOT_ALLOWED_CIDRS` to approved literal-IP destination network prefix(es), preferably one device address (/32 or /128), before enabling this profile. Empty/invalid policy fails closed. Use the owner-enabled local Solar API, an isolated authorized LAN, and no public forwarding. This route accepts only a literal IP and HTTP(S) root URL, no proxy, redirect, userinfo or custom path. HTTPS uses ordinary certificate verification. Vendor local HTTP does not provide transport confidentiality or server authentication; the operator must provide a trusted private connection and perform commissioning. This opt-in route guard is not a retrofit of the original site mode's transport.
* Discovery returns only the explicitly selected component. Bind that device number through the existing ThingsPanel SDK; changes to its source/endpoint/component require unbind and rediscovery. The normal platform-managed runtime token and device MQTT credentials are used, not an upstream password or guessed authorization.

Output: `ohmpilot_power_w` = measured P_AC_Total (W); `ohmpilot_temperature_c` = Temperature (°C); `ohmpilot_flow_state` = classic diagnostic state; `source_timestamp` and `observed_at`. Missing/null numbers are absent rather than inferred zero; literal zero remains zero; a state-only diagnostic does not imply physical energy flow. Require a successful PowerFlowVersion >=10 envelope and source time within five minutes (max 30s future clock skew). The separately documented dedicated DeviceId endpoint is NOT enabled: no proven real commissioning relationship, no automatic fallback. Eco and control are not supported by this increment.

See `docs/TP819-V001-Ohmpilot-source-proof.md` for manufacturer's source and firmware availability; actual hardware/model/firmware coverage remains unverified. The production-version manifest/image/catalog entry is not bumped by this local proof. Run `go test -race ./...` with a local Mosquitto and mosquitto_passwd installed for the authenticated loopback SDK/reconciliation/MQTT fixture. Before publishing a new version, independently confirm source rights and packaging notices, normal stock v1.4.10 install and access-point discovery, exact tenant binding/device MQTT credentials, history/current and online, stale/wrong/no-data failure and recovery, unbind/rebind, original site regression, both architectures and actual catalog image digest. Test only against independent synthetic endpoint; real OEM hardware commissioning is separate.
