#!/usr/bin/env python3
"""Independent mock of stock Agent create policy and proc status; no Docker/remote."""
import copy,unittest
from verify_running_policy import PolicyFailure,verify_ledger,verify_runtime
CID='a'*64;IMAGE='sha256:'+'b'*64
# Stock Agent deliberately overrides the source image user to 65534:65534.
LEDGER={'container_id':CID,'container_name':'tp-agent-prepared-'+'c'*40,'started':True,'revoked':False}
INSPECT={'Id':CID,'Image':IMAGE,'State':{'Running':True,'Pid':42},'Config':{'User':'65534:65534','Entrypoint':['/app'],'Env':['SERVICE_SYNC_INTERVAL=60s','TP_PLUGIN_RUNTIME_TOKEN=synthetic-redacted']},'HostConfig':{'ReadonlyRootfs':True,'CapDrop':['ALL'],'SecurityOpt':['no-new-privileges:true'],'Privileged':False,'CapAdd':None}}
PROC='Name:\tapp\nUid:\t65534\t65534\t65534\t65534\nGid:\t65534\t65534\t65534\t65534\n'
class TestPolicy(unittest.TestCase):
    def check(self,data=None,phase='site',proc=PROC):verify_runtime(data or INSPECT,verify_ledger(LEDGER),IMAGE,phase,lambda pid:proc)
    def change(self,section,key,val,gate,phase='site',proc=PROC):
        x=copy.deepcopy(INSPECT);x[section][key]=val
        with self.assertRaisesRegex(PolicyFailure,'^'+gate+'$'):self.check(x,phase,proc)
    def test_actual_stock_uid(self):
        self.check()
        self.change('Config','User','10001:10001','runtime-user-entrypoint')
        self.change('Config','User','0:0','runtime-user-entrypoint')
        for old,new,gate in [('Uid','0','proc-uid'),('Gid','10001','proc-gid')]:
            proc=PROC.replace(old+':\t65534',old+':\t'+new,1)
            with self.assertRaisesRegex(PolicyFailure,'^'+gate+'$'):self.check(proc=proc)
    def test_exact_security_and_identity(self):
        self.change('State','Running',False,'container-image-running')
        self.change('State','Pid',True,'runtime-pid')
        self.change('HostConfig','ReadonlyRootfs',False,'readonly-rootfs')
        self.change('HostConfig','CapDrop',[],'cap-drop-all')
        self.change('HostConfig','SecurityOpt',[],'no-new-privileges')
        self.change('HostConfig','Privileged',True,'unprivileged-no-cap-add')
        self.change('HostConfig','CapAdd',['SYS_ADMIN'],'unprivileged-no-cap-add')
        x=copy.deepcopy(LEDGER);x['revoked']=True
        with self.assertRaisesRegex(PolicyFailure,'^ledger-started$'):verify_ledger(x)
    def test_operator_environment(self):
        self.change('Config','Env',['SERVICE_SYNC_INTERVAL=5s'],'runtime-interval')
        self.change('Config','Env',['SERVICE_SYNC_INTERVAL=60s','FRONIUS_OHMPILOT_ALLOWED_CIDRS=0.0.0.0/0'],'operator-cidr')
        with self.assertRaisesRegex(PolicyFailure,'^operator-cidr$'):self.check(phase='classic')
        x=copy.deepcopy(INSPECT);x['Config']['Env'].append('FRONIUS_OHMPILOT_ALLOWED_CIDRS=172.31.219.240/32');self.check(x,'classic')
if __name__=='__main__':unittest.main(verbosity=2)
