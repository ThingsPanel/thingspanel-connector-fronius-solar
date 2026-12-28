#!/usr/bin/env python3
"""Assert exact stock Agent runtime policy without echoing private inspect data."""
import json,os,re,subprocess,sys,pathlib

# The source image declares 10001:10001 and run.sh still verifies that image
# metadata. The official stock Agent's preparationCreateBase, pinned source
# 1f2f5a96cf5617b468460634e0616d25e8fecafc, deliberately sets Docker
# runtime User=65534:65534. These are independent checks, not alternatives.
RUNTIME_ID='65534'
GATES=('ledger-identity','ledger-started','container-image-running','runtime-user-entrypoint','runtime-pid','proc-uid','proc-gid','readonly-rootfs','cap-drop-all','no-new-privileges','unprivileged-no-cap-add','runtime-interval','operator-cidr')
class PolicyFailure(Exception):pass

def require(ok,gate):
    assert gate in GATES
    if not ok:raise PolicyFailure(gate)

def verify_ledger(row):
    cid=row.get('container_id','')
    require(isinstance(cid,str) and re.fullmatch(r'[0-9a-f]{64}',cid) and re.fullmatch(r'tp-agent-prepared-[0-9a-f]{40}',row.get('container_name','')),'ledger-identity')
    require(row.get('started') is True and row.get('revoked') is False,'ledger-started')
    return cid

def verify_runtime(x,cid,expected,phase,read_status):
    require(x['Id']==cid and x['State']['Running'] is True and x['Image']==expected,'container-image-running')
    require(x['Config']['User']==RUNTIME_ID+':'+RUNTIME_ID and x['Config']['Entrypoint']==['/app'],'runtime-user-entrypoint')
    # Distroless cannot exec id/wget. Read actual init process UID/GID on hosted Linux.
    pid=x['State']['Pid'];require(type(pid) is int and pid>1,'runtime-pid')
    status=read_status(pid)
    for field in ('Uid','Gid'):
        actual=re.search(r'^'+field+r':[ \t]+(\d+)[ \t]+(\d+)[ \t]+(\d+)[ \t]+(\d+)[ \t]*$',status,re.M)
        require(actual is not None and actual.groups()==(RUNTIME_ID,)*4,'proc-'+field.lower())
    hc=x['HostConfig'];require(hc['ReadonlyRootfs'] is True,'readonly-rootfs')
    require('ALL' in hc['CapDrop'],'cap-drop-all')
    require(any(o in ('no-new-privileges','no-new-privileges:true','no-new-privileges=true') for o in hc['SecurityOpt']),'no-new-privileges')
    require(hc.get('Privileged') is False and not hc.get('CapAdd'),'unprivileged-no-cap-add')
    env={k:v for k,v in (s.split('=',1) for s in x['Config']['Env'] if '=' in s)}
    require(env.get('SERVICE_SYNC_INTERVAL')=='60s','runtime-interval')
    require(env.get('FRONIUS_OHMPILOT_ALLOWED_CIDRS','')==('' if phase=='site' else '172.31.219.240/32'),'operator-cidr')

def run(*args):return subprocess.check_output(args,stderr=subprocess.DEVNULL,text=True,timeout=30)
def main():
    expected,phase=sys.argv[1:];assert re.fullmatch(r'sha256:[0-9a-f]{64}',expected) and phase in ('site','classic')
    try:
        ledger=json.loads(run('docker','exec','tp-agent-'+os.environ['TP819_PROJECT'],'cat','/run/agent/state/state.json.activation'))
        cid=verify_ledger(ledger['instances']['fronius-solar'])
        x=json.loads(run('docker','inspect','--format','{{json .}}',cid))
        verify_runtime(x,cid,expected,phase,lambda pid:pathlib.Path('/proc',str(pid),'status').read_text())
    except PolicyFailure as exc:
        print('FAIL_RUNTIME '+phase+' '+str(exc),flush=True);return 1
    except (KeyError,TypeError,ValueError,OSError,subprocess.SubprocessError):
        print('FAIL_RUNTIME '+phase+' inspection-unavailable',flush=True);return 1
    print('PASS_RUNTIME '+phase+' exact-agent-nonroot-policy-and-operator-cidr',flush=True)
    return 0
if __name__=='__main__':sys.exit(main())
