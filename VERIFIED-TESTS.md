# Verification (2026-12-27)

Go 1.25.5, Linux amd64. Actual local test commands: `go test -p 1 -count=1 -v ./...` (PASS 4/4), `go build -p 1 -buildvcs=false .` (exit 0; binary emitted outside repository).

* TestSiteFixture: local HTTP fixture validates V1 PowerFlow GET route, SDK device list, power/energy fields and omission of missing values, rejects unsuccessful vendor code.
* TestRedirectDenied: rejected HTTP redirect without visiting target.
* TestBindingLifecycle: mock ThingsPanel service access reconciliation, credential update and unbind.
* TestSDKEntryPoints: health, service/device config forms, read-only command unsupported.

No actual inverter, vendor account, live network, MQTT telemetry receiver, signed installer or UI tested. No Docker image built. Initial VCS status error from non-git workspace was resolved using -buildvcs=false and rerun. Apache-2.0 candidate is subject to maintainer verification of copied runtime/SDK license notices.
