#!/usr/bin/env python3
import json,os,re,subprocess,sys,pathlib
expected,phase=sys.argv[1:];assert re.fullmatch(r'sha256:[0-9a-f]{64}',expected) and phase in ('site','classic')
def run(*args):return subprocess.check_output(args,stderr=subprocess.DEVNULL,text=True,timeout=30)
ledger=json.loads(run('docker','exec','tp-agent-'+os.environ['TP819_PROJECT'],'cat','/run/agent/state/state.json.activation'))
row=ledger['instances']['fronius-solar'];cid=row['container_id']
assert re.fullmatch(r'[0-9a-f]{64}',cid) and re.fullmatch(r'tp-agent-prepared-[0-9a-f]{40}',row['container_name'])
assert row.get('started') is True
x=json.loads(run('docker','inspect','--format','{{json .}}',cid));assert x['Id']==cid and x['State']['Running'] is True and x['Image']==expected
assert x['Config']['User']=='10001:10001' and x['Config']['Entrypoint']==['/app']
# Distroless cannot exec id/wget. Read actual init process UID/GID on hosted Linux.
pid=x['State']['Pid'];assert isinstance(pid,int) and pid>1
status=pathlib.Path('/proc',str(pid),'status').read_text()
for field in ('Uid','Gid'):
    actual=re.search(r'^'+field+r':\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)$',status,re.M);assert actual and actual.groups()==('10001',)*4
hc=x['HostConfig'];assert hc['ReadonlyRootfs'] is True and 'ALL' in hc['CapDrop']
assert any(o in ('no-new-privileges','no-new-privileges:true','no-new-privileges=true') for o in hc['SecurityOpt'])
env={k:v for k,v in (s.split('=',1) for s in x['Config']['Env'] if '=' in s)}
assert env.get('SERVICE_SYNC_INTERVAL')=='60s'
assert env.get('FRONIUS_OHMPILOT_ALLOWED_CIDRS','')==('' if phase=='site' else '172.31.219.240/32')
