#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
# Do not run on a workstation. This job uses a disposable GitHub-hosted runner.
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_OS:-}" == Linux && "${RUNNER_ARCH:-}" == X64 ]]
[[ "$(id -u)" == 0 ]]
[[ "$TP819_PROJECT" =~ ^tp819-ci-[0-9]+-[0-9]+$ ]]
[[ "$TP819_LAB_DIR" == "$RUNNER_TEMP/$TP819_PROJECT/stack" && "$TP819_EVIDENCE" == "$RUNNER_TEMP/$TP819_PROJECT/evidence" ]]
REPO=$(pwd -P)
CI="$REPO/ci/v1410"
BASE=$(dirname "$TP819_LAB_DIR")
mkdir -m 700 -p "$TP819_LAB_DIR" "$TP819_EVIDENCE" "$BASE/private"
# Only fixed stage statements and validated identifiers reach the uploaded artifact.
E="$TP819_EVIDENCE/acceptance.txt"
: > "$E"
STAGE=initialization
note(){ printf '%s\n' "$*" | tee -a "$E"; }
step(){ STAGE="$1"; shift; note "START $STAGE"; "$@" > "$BASE/private/$STAGE.log" 2>&1; note "PASS $STAGE"; }
finish(){
  rc=$?; set +e
  if ((rc)); then note "FAIL $STAGE exit=$rc (private logs withheld; no later acceptance gates claimed)"; fi
  if [[ -f "$TP819_LAB_DIR/docker-compose.yml" && -f "$TP819_LAB_DIR/.env" ]]; then
    if [[ "$STAGE" == start-official-stack ]]; then
      (cd "$TP819_LAB_DIR" && python3 - <<'PYDIAG'
import subprocess,re
# Classify only fixed error categories. Do not echo log lines or payloads.
for service in ('broker-owner','notification-core','notification-smtp','notification-gateway','encore-api','backend','mosquitto','thingsvis-studio'):
 p=subprocess.run(['docker','compose','logs','--no-color','--tail','100',service],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True,timeout=12)
 for category,pattern in [('file-permission-denied',r'permission denied|operation not permitted'),('file-missing',r'no such file or directory'),('db-auth-failure',r'password authentication failed'),('connection-refused',r'connection refused'),('tls-error',r'x509:|tls:')]:
  if re.search(pattern,p.stdout,re.I): print(f'DIAG {service} {category}')
PYDIAG
      ) 2>/dev/null >> "$E" || true
    fi
    (cd "$TP819_LAB_DIR" && docker compose ps --format '{{.Service}} {{.State}} {{.Health}}') 2>/dev/null >> "$E"
  fi
  # Runner is ephemeral; stopping only this uniquely named disposable stack.
  docker rm -f "$TP819_PROJECT-simulator" > /dev/null 2>&1 || true
  docker rm -f "tp-agent-$TP819_PROJECT" > /dev/null 2>&1 || true
  docker image rm "$TP819_PROJECT-v001:source" > /dev/null 2>&1 || true
  if [[ -f "$TP819_LAB_DIR/docker-compose.yml" && -f "$TP819_LAB_DIR/.env" ]]; then
    (cd "$TP819_LAB_DIR" && docker compose down --volumes --remove-orphans) > /dev/null 2>&1 || true
  fi
  rm -rf -- "$BASE/private" "$TP819_LAB_DIR"
  exit "$rc"
}
trap finish EXIT
note "V001 real platform acceptance: Linux x86_64 GitHub-hosted Docker Engine, no registry/market publication, synthetic fixtures only"
note "harness source $(git rev-parse HEAD)"
note "image mode: exact local source f59906e0c07dc72a3c77e9171ee5d5342e452f8c; no registry or market"
note "installer v1.4.10 commit a2c8b50b8caea78b704056494ee2a0445151c03b (frontend 1.4.10; backend/encore/broker 1.4.9)"
# codeload gzip bytes can differ across regions; verify the actual immutable Git
# object and release tag, then archive just the verified tree.
STAGE=release-source
git init -q "$BASE/private/installer-source"
git -C "$BASE/private/installer-source" remote add origin https://github.com/ThingsPanel/thingspanel-installer.git
step fetch-official-release git -C "$BASE/private/installer-source" fetch --depth=1 origin refs/tags/v1.4.10
STAGE=release-commit
actual=$(git -C "$BASE/private/installer-source" rev-parse 'FETCH_HEAD^{commit}')
[[ "$actual" == 'a2c8b50b8caea78b704056494ee2a0445151c03b' ]]
git -C "$BASE/private/installer-source" archive --format=tar "$actual" | tar -xf - -C "$TP819_LAB_DIR"
note "PASS pinned release tag/commit $actual"
cd "$TP819_LAB_DIR"
step prepare-isolated-stack python3 "$CI/prepare_stack.py" "$PWD"
step native-prepare python3 config/native/prepare.py
# Rendered Compose includes credentials, never write it into evidence.
STAGE=compose-isolation
python3 - <<'PY' > "$BASE/private/compose-isolation.log" 2>&1
import json,subprocess
x=json.loads(subprocess.check_output(['docker','compose','config','--format','json']))
assert not x['services']['postgres'].get('ports') and not x['services']['redis'].get('ports')
for service in x['services'].values():
 for p in service.get('ports',[]): assert p.get('host_ip')=='127.0.0.1'
assert x['networks']['thingspanel_network']['ipam']['config'][0]['subnet']=='172.31.219.0/24'
PY
note 'PASS Compose isolation (loopback only; private DB/Redis/network)'
STAGE=native-private-file-ownership
python3 - <<'PYOWN' > "$BASE/private/native-private-file-ownership.log" 2>&1
import pathlib, stat
root=pathlib.Path('config/native')
b=root/'broker'
s=b.stat()
assert s.st_uid==0 and s.st_gid==1883 and stat.S_IMODE(s.st_mode)==0o750
for name in ('owner.pem','plugin-token','services.json','owner-tokens.json'):
 s=(b/name).stat()
 assert (s.st_uid,s.st_gid,stat.S_IMODE(s.st_mode))==(1883,1883,0o440), name
for p in [*root.glob('notification-*.pem'),root/'internal.key']:
 s=p.stat()
 assert s.st_uid==0 and stat.S_IMODE(s.st_mode)==0o600,p.name
PYOWN
note 'PASS native Linux private file ownership (broker 1883:1883; root-only notification identities)'
step pull-official-images docker compose pull
step native-bootstrap python3 config/native/prepare.py --bootstrap
step start-official-stack docker compose up -d --pull never --wait --wait-timeout 360
step verify-official-platform python3 config/native/prepare.py --verify
STAGE=platform-version
python3 - <<'PY' > "$BASE/private/platform-version.log" 2>&1
import json,urllib.request
p='http://127.0.0.1:58140'
op=urllib.request.build_opener(urllib.request.ProxyHandler({}))
with op.open(p+'/api/v1/sys_version',timeout=15) as r: v=json.load(r)
assert v.get('data',v).get('version')=='v1.4.9'
with op.open(p+'/automation-core/v1/health',timeout=15) as r: h=json.load(r)
assert h['status']=='ok' and h['database']=='ok'
PY
note 'PASS actual platform Web/native APIs, scheduler, notification authentication, backend API v1.4.9'
# Validate the exact official AMD64 Agent binary against the signed release catalog, not a patched candidate.
mkdir -m 700 "$BASE/private/trust" "$BASE/private/catalog"
STAGE=official-agent-verification
python3 - <<'PY' > "$BASE/private/trust-material.log" 2>&1
import pathlib,sys
sys.path.insert(0,str(pathlib.Path('config/native').resolve()))
import update
p=pathlib.Path('../private/trust/official.pem').resolve(); p.write_bytes(update.PLUGIN_TRUST_PEM)
PY
OFFICIAL_CATALOG="$PWD/plugins/connectors/catalog-linux-amd64.json"
step official-signed-catalog python3 tools/plugin_catalog.py verify --trust-root "$BASE/private/trust/official.pem" --catalog "$OFFICIAL_CATALOG"
STAGE=official-catalog-pin
python3 - "$OFFICIAL_CATALOG" <<'PY' > "$BASE/private/catalog-pin.log" 2>&1
import json,sys
c=json.load(open(sys.argv[1])); assert c['release_tag']=='plugin-connectors-v1.0.2' and c['target_platform']=='linux/amd64'
assert c['agent_sha256']=='baf9c6f92c012e97fe4797d029ffd16b3484ccbbcb097ff580699ccd08473656'
PY
step official-agent-download curl --proto '=https' --tlsv1.2 -fLsS --retry 3 --max-time 180 'https://github.com/ThingsPanel/thingspanel-installer/releases/download/plugin-connectors-v1.0.2/tp-agent-linux-amd64' -o "$BASE/private/tp-agent-linux-amd64"
STAGE=official-agent-checksum
printf '%s  %s\n' 'baf9c6f92c012e97fe4797d029ffd16b3484ccbbcb097ff580699ccd08473656' "$BASE/private/tp-agent-linux-amd64" | sha256sum -c --status
chmod 700 "$BASE/private/tp-agent-linux-amd64"
note 'PASS official unmodified linux/amd64 Agent SHA256 baf9c6f92c012e97fe4797d029ffd16b3484ccbbcb097ff580699ccd08473656 (release plugin-connectors-v1.0.2; architecture-specific binary, no embedded VCS revision)'
# Build only the exact source tree. Harness changes are excluded.
SOURCE=f59906e0c07dc72a3c77e9171ee5d5342e452f8c
STAGE=exact-source
[[ "$(git -C "$REPO" rev-parse "$SOURCE^{tree}")" == ec421723b9fc432aa14fabc33cb60f567887f978 ]]
git -C "$REPO" merge-base --is-ancestor "$SOURCE" HEAD
# Only harness or its documentation may differ from exact runtime source.
if git -C "$REPO" diff --name-only "$SOURCE"..HEAD | grep -Ev '^(\.github/workflows/acceptance-v1410\.yml|ci/v1410/[^/]+|ci/v1410/aclprobe/main(_test)?\.go)$'; then exit 1; fi
mkdir -m700 "$BASE/private/connector-source"
git -C "$REPO" archive --format=tar "$SOURCE" | tar -xf - -C "$BASE/private/connector-source"
step build-local-source-image docker build --platform linux/amd64 -t "$TP819_PROJECT-v001:source" "$BASE/private/connector-source"
STAGE=image-policy
IMAGE=$(docker image inspect "$TP819_PROJECT-v001:source" --format '{{.Id}}')
[[ "$IMAGE" =~ ^sha256:[0-9a-f]{64}$ ]]
python3 - "$IMAGE" <<'PYIMAGE' > "$BASE/private/image-policy.log" 2>&1
import json,subprocess,sys
x=json.loads(subprocess.check_output(['docker','image','inspect',sys.argv[1]]))[0]
assert x['Os']=='linux' and x['Architecture']=='amd64'
c=x['Config']; assert c.get('User')=='10001:10001' and c.get('Entrypoint')==['/app'] and not any(c.get(k) for k in ('Labels','Volumes','OnBuild','Cmd'))
PYIMAGE
note "PASS exact local source image $IMAGE Linux AMD64; UID/GID 10001:10001; no labels/volumes/onbuild/cmd"
# Signed operator catalog with a unique key for this disposable runner only.
step lab-signing-key openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$BASE/private/trust/lab-only-key.pem"
step lab-public-root openssl pkey -in "$BASE/private/trust/lab-only-key.pem" -pubout -out "$BASE/private/trust/lab-only-root.pem"
python3 - "$CI/catalog-entry.json" "$BASE/private/catalog-entry.json" "$IMAGE" <<'PY'
import json,sys
p=json.load(open(sys.argv[1])); p['image_id']=sys.argv[3]; json.dump(p,open(sys.argv[2],'w'))
PY
step lab-sign-catalog python3 tools/plugin_catalog.py publish --key "$BASE/private/trust/lab-only-key.pem" --out "$BASE/private/catalog" --version "$TP819_PROJECT" --plugin-file "$BASE/private/catalog-entry.json"
step lab-verify-catalog python3 tools/plugin_catalog.py verify --trust-root "$BASE/private/trust/lab-only-root.pem" --catalog "$BASE/private/catalog/plugin-catalog.json"
# Simulator has no exposed port; classic egress allowlist is operator input later.
step build-simulator env CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$BASE/private/simulator" "$CI/simulator.go"
step harness-access-order-fixture python3 "$CI/test_access_order.py"
step harness-runtime-policy-fixture python3 "$CI/test_running_policy.py"
step harness-readback-timestamp-fixture python3 "$CI/test_readback_timestamp.py"
step build-credential-probe env CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C "$REPO" build -trimpath -o "$BASE/private/v001-probe" ./ci/v1410/aclprobe
chmod 755 "$BASE/private/simulator"
mkdir -m755 "$BASE/private/fixture-state"
printf '%s\n' '{"phase":"baseline"}' > "$BASE/private/fixture-state/state.json"
chmod 644 "$BASE/private/fixture-state/state.json"
step start-simulator docker run -d --name "$TP819_PROJECT-simulator" --network "${TP819_PROJECT}_thingspanel_network" --ip 172.31.219.240 --user 65534:65534 --read-only --cap-drop ALL --security-opt no-new-privileges --mount "type=bind,source=$BASE/private/simulator,target=/app,readonly" --mount "type=bind,source=$BASE/private/fixture-state,target=/fixture,readonly" --entrypoint /app alpine@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab --bind 172.31.219.240 --port 8080 --state /fixture/state.json
step start-official-agent python3 tools/agent_host.py up --stack-dir "$PWD" --agent-dir "$PWD/.tp-agent" --agent-bin "$BASE/private/tp-agent-linux-amd64" --catalog "$BASE/private/catalog/plugin-catalog.json" --trust-root "$BASE/private/trust/lab-only-root.pem" --agent-image 'registry.cn-hangzhou.aliyuncs.com/thingspanel/thingspanel-go@sha256:eb1409e8804845420f634a74c314ffc6debd580e52c19d4e6ce8cb8d8e7b0281' --network "${TP819_PROJECT}_thingspanel_network" --defer-scope-watcher
STAGE=actual-install-site
set +e
python3 "$CI/install.py" site > "$BASE/private/install-site.log" 2>&1
install_rc=$?
set -e
python3 "$CI/install_evidence.py" "$BASE/private/install-site.log" >> "$E"
python3 "$CI/activation_evidence.py" >> "$E"
if ((install_rc)); then exit "$install_rc"; fi
verify_runtime(){
  local phase="$1" policy_rc=0
  STAGE="verify-$phase-runtime"; note "START $STAGE"
  python3 "$CI/verify_running_policy.py" "$IMAGE" "$phase" > "$BASE/private/$STAGE.log" 2>&1 || policy_rc=$?
  # Fixed labels only; never copy raw Docker inspect values or credentials.
  grep -E '^(PASS_RUNTIME (site|classic) exact-agent-nonroot-policy-and-operator-cidr|FAIL_RUNTIME (site|classic) (ledger-identity|ledger-started|container-image-running|runtime-user-entrypoint|runtime-pid|proc-uid|proc-gid|readonly-rootfs|cap-drop-all|no-new-privileges|unprivileged-no-cap-add|runtime-interval|operator-cidr|inspection-unavailable))$' "$BASE/private/$STAGE.log" >> "$E" || true
  if ((policy_rc)); then return "$policy_rc"; fi
  note "PASS $STAGE"
}
verify_runtime site
bind_phase(){
  local phase="$1" bind_rc=0
  STAGE="actual-$phase-bind"; note "START $STAGE"
  python3 "$CI/bind.py" "$phase" > "$BASE/private/$STAGE.log" 2>&1 || bind_rc=$?
  grep -E '^(START_BIND|PASS_BIND|FAIL_BIND) (site|classic|deny|rebind) (tenant-auth|installed-service-form|classic-access-create|classic-no-cidr-no-result|site-positive-witness|persisted-access-verify|site-access-create|positive-device-discovery|negative-persisted-access-no-result|native-template|native-device-config|native-device-batch-bind|native-scoped-device-detail)( api-code-[0-9]{1,8})?$' "$BASE/private/$STAGE.log" >> "$E" || true
  if ((bind_rc)); then return "$bind_rc"; fi
  note "PASS $STAGE"
}
bind_phase site
step refresh-site-broker-scope python3 tools/scope_sync.py once --stack-dir "$PWD"
readback_phase(){
  local phase="$1" readback_rc=0
  STAGE="actual-$phase-readback"; note "START $STAGE"
  python3 "$CI/readback.py" "$phase" > "$BASE/private/$STAGE.log" 2>&1 || readback_rc=$?
  # Labels are explicit fixed harness strings; never forward traceback or API values.
  grep -E '^(PASS|START_READBACK|FAIL_READBACK) (SITE|CLASSIC|GLOBAL) [a-zA-Z0-9 _-]+$' "$BASE/private/$STAGE.log" >> "$E" || true
  if ((readback_rc)); then return "$readback_rc"; fi
  note "PASS $STAGE"
}
readback_phase site
bind_phase deny
STAGE=operator-config-classic
set +e
python3 "$CI/install.py" classic > "$BASE/private/install-classic.log" 2>&1
install_rc=$?
set -e
python3 "$CI/install_evidence.py" "$BASE/private/install-classic.log" >> "$E"
python3 "$CI/activation_evidence.py" >> "$E"
if ((install_rc)); then exit "$install_rc"; fi
verify_runtime classic
bind_phase classic
step refresh-classic-broker-scope python3 tools/scope_sync.py once --stack-dir "$PWD"
readback_phase all
note 'PASS PLATFORM ACCEPTANCE (synthetic-device test); hardware, packaged image and formal release NOT tested'
