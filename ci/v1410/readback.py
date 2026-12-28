#!/usr/bin/env python3
"""Only actual tenant API readback; independent synthetic fixture changes."""
from lab_api import ROOT, api, init, login, read_private
import json, math, pathlib, secrets, subprocess, sys, time, urllib.error
from readback_timestamp import current_stamp,history_stamp,rfc3339_ms,explicit_read_denial
phase=sys.argv[1];assert phase in ('site','all')
STAGE='GLOBAL fixture tenant and state'
def mark(label):
    global STAGE
    STAGE=label
    print('START_READBACK '+label,flush=True)
def fail(typ,exc,tb):
    # Fixed labels and known error category only, never echo raw responses.
    kind='assertion' if issubclass(typ,AssertionError) else 'type' if issubclass(typ,(TypeError,ValueError,KeyError)) else 'api-or-timeout' if issubclass(typ,(RuntimeError,TimeoutError,urllib.error.URLError)) else 'other'
    print('FAIL_READBACK '+STAGE+' '+kind,flush=True)
    sys.__excepthook__(typ,exc,tb)
sys.excepthook=fail
mark('GLOBAL fixture tenant and state');admin,tenant=init();state=read_private('v001-bound.json');site=state['SITE']
def wait_for(label,fn,seconds=240):
    mark(label)
    end=time.monotonic()+seconds
    while time.monotonic()<end:
        try:
            if fn():print('PASS '+label,flush=True);return
        except (RuntimeError,TimeoutError,urllib.error.URLError):pass
        time.sleep(5)
    raise RuntimeError('timed out '+label)
def equal(v,w):
    if isinstance(w,str):return isinstance(v,str) and v==w
    return not isinstance(v,bool) and isinstance(v,(float,int)) and math.isclose(v,w,rel_tol=0,abs_tol=1e-8)
def discover(info,bound):
    rows=api('GET','/api/v1/service/access/device/list',tenant,query={'voucher':info['voucher'],'page':1,'page_size':10})['list']
    return len(rows)==1 and rows[0].get('device_number')==info['device_number'] and rows[0].get('is_bind',False)==bound
def rows(info):
    got=api('GET','/api/v1/telemetry/datas/current/'+info['device_id'],tenant)
    assert isinstance(got,list)
    return {r['key']:r for r in got if r.get('device_id')==info['device_id'] and r.get('ts') is not None}
def history(info,key,start=None):
    now=int(time.time());start=start if start is not None else now-600
    found=api('GET','/api/v1/telemetry/datas/history',tenant,query={'device_id':info['device_id'],'key':key,'start_time':start,'end_time':now+2})
    assert isinstance(found,list)
    return [r for r in found if r.get('device_id')==info['device_id'] and r.get('key')==key and r.get('ts') is not None]
def newer(info,expected,minimum=0):
    data=rows(info)
    return all(k in data and equal(data[k].get('value'),v) and current_stamp(data[k])>minimum for k,v in expected.items())
def historic(info,expected,minimum=0):
    return all(any(equal(r.get('value'),v) and history_stamp(r)>minimum for r in history(info,k)) for k,v in expected.items())
def online(info):
    s=api('GET','/api/v1/device/online/status/'+info['device_id'],tenant);return s.get('is_online')==1 and s.get('device_status')==1
def gate(task,info,expected,minimum=0):
    wait_for(task+' bound device discovery',lambda:discover(info,True))
    wait_for(task+' exact current values through tenant API',lambda:newer(info,expected,minimum))
    wait_for(task+' exact history data through tenant API',lambda:historic(info,expected,minimum))
    wait_for(task+' online through tenant API',lambda:online(info))
def phase_change(name):
    f=ROOT.parent/'private'/'fixture-state'/'state.json';tmp=f.with_suffix('.tmp');tmp.write_text(json.dumps({'phase':name}));tmp.chmod(0o644);tmp.replace(f)
    return int(time.time()*1000)
def recent_source(info):
    d=rows(info)
    for key in ('source_timestamp','observed_at'):
        if key not in d or not isinstance(d[key].get('value'),str):return False
        try: at=rfc3339_ms(d[key]['value'])/1000
        except (ValueError,TypeError,AssertionError):return False
        if not (-30<=time.time()-at<=300):return False
    return True
site0={'pv_power_w':800,'grid_power_w':-100,'load_power_w':-500,'energy_total_wh':30000}
site1={**site0,'pv_power_w':1200,'load_power_w':-600}
classic0={'ohmpilot_power_w':412.5,'ohmpilot_temperature_c':28.25,'ohmpilot_flow_state':'normal'}
gate('SITE',site,site0)
mark('SITE no classic or fabricated battery fields')
assert not any(k.startswith('ohmpilot_') or k=='battery_power_w' for k in rows(site))
print('PASS SITE no classic or fabricated battery fields')
if phase=='site':sys.exit(0)
classic=state['CLASSIC'];gate('CLASSIC',classic,classic0);wait_for('CLASSIC valid separate source and observed timestamp',lambda:recent_source(classic))
mark('CLASSIC no site telemetry')
assert not any(k in rows(classic) for k in site0)
print('PASS CLASSIC no site telemetry')
# Foreign user is a distinct lab tenant, using existing stock admin route. It must
# not get target records through the actual product API. A generic network failure
# is not accepted as a denial.
mark('GLOBAL foreign tenant received no target telemetry')
foreign={'email':'tp819-v001-foreign@example.invalid','password':'Aa9!'+secrets.token_hex(9)}
api('POST','/api/v1/user',admin,{**foreign,'name':'V001 foreign fixture tenant','phone_number':'2025550199','remark':'isolated cross tenant check'})
foreign_token=login(foreign)
for endpoint,query in [('/api/v1/telemetry/datas/current/'+classic['device_id'],None),('/api/v1/telemetry/datas/history',{'device_id':classic['device_id'],'key':'ohmpilot_power_w','start_time':int(time.time())-600,'end_time':int(time.time())+1})]:
    try: found=api('GET',endpoint,foreign_token,query=query)
    except RuntimeError as exc:assert explicit_read_denial(exc)
    else:raise AssertionError('foreign tenant did not return exact stock no-permission code')
print('PASS GLOBAL foreign tenant received no target telemetry')
# Negative response: only distinct wrong classic component. Allow any preceding
# in-flight valid sample to finish, then verify the following two poll periods quiet.
edge=phase_change('wrong-component');time.sleep(12)
last={k:current_stamp(v) for k,v in rows(classic).items()};assert set(classic0)<=set(last)
wait_for('SITE fresh history while classic component missing',lambda:historic(site,site0,edge))
time.sleep(70)
mark('CLASSIC wrong component no new telemetry');after=rows(classic);assert all(current_stamp(after[k])==v for k,v in last.items() if k in after)
for k in classic0:assert not any(history_stamp(v)>last[k] for v in history(classic,k,int(edge/1000)-2))
print('PASS CLASSIC wrong component no new telemetry')
edge=phase_change('recovery');gate('SITE',site,site1,edge);gate('CLASSIC',classic,{'ohmpilot_power_w':0,'ohmpilot_temperature_c':0,'ohmpilot_flow_state':'warning'},edge)
edge=phase_change('null-temperature');wait_for('CLASSIC new power and state with null temperature',lambda:newer(classic,{'ohmpilot_power_w':77.25,'ohmpilot_flow_state':'fault'},edge))
wait_for('CLASSIC new power and state history',lambda:historic(classic,{'ohmpilot_power_w':77.25,'ohmpilot_flow_state':'fault'},edge))
# An in-flight preceding recovery sample may update temperature as zero; once
# in null-temperature phase with actual new power, no subsequent temp sample.
mark('CLASSIC null temperature not new sample');null_rows=rows(classic);last_temp=null_rows.get('ohmpilot_temperature_c');null_power_stamp=current_stamp(null_rows['ohmpilot_power_w'])
assert null_power_stamp>edge and (last_temp is None or (equal(last_temp.get('value'),0) and current_stamp(last_temp)<null_power_stamp))
time.sleep(40)
assert not any(history_stamp(v)>=null_power_stamp for v in history(classic,'ohmpilot_temperature_c',int(edge/1000)-2))
print('PASS CLASSIC null temperature not new sample')
# Normal device detail yields only the two synthetic device credentials. Probe
# connects only, never sends data, subscribes or touches external network.
def credentials(info):
    v=api('GET','/api/v1/device/detail/'+info['device_id'],tenant).get('voucher')
    if isinstance(v,str):v=json.loads(v)
    assert isinstance(v,dict) and isinstance(v.get('username'),str) and v['username']
    return {'username':v['username'],'password':v.get('password') or ''}
def probe(creds,mode):
    subprocess.run([str(ROOT.parent/'private'/'v001-probe')],input=json.dumps({**creds,'mode':mode}),text=True,check=True)
mark('GLOBAL current synthetic broker credentials');site_cred=credentials(site);classic_cred=credentials(classic);probe(site_cred,'valid');probe(classic_cred,'valid')
mark('CLASSIC native unbind');api('DELETE','/api/v1/device/'+classic['device_id'],tenant)
wait_for('CLASSIC unbound device discovery',lambda:discover(classic,False),100)
subprocess.run(['python3','tools/scope_sync.py','once','--stack-dir',str(ROOT)],cwd=ROOT,check=True)
time.sleep(75) # normal reconcile and scoped broker refresh
mark('GLOBAL old classic broker credential explicitly denied while site valid');probe(site_cred,'valid');probe(classic_cred,'revoked');probe(site_cred,'valid')
print('PASS GLOBAL old classic broker credential explicitly denied while site valid')
edge=phase_change('post-unbind');wait_for('SITE fresh data after classic unbind',lambda:newer(site,site1,edge));time.sleep(70)
mark('CLASSIC unbound old device no new telemetry')
try: old=history(classic,'ohmpilot_power_w',int(edge/1000)-1)
except RuntimeError as exc:assert explicit_read_denial(exc)
else:assert not any(history_stamp(r)>edge for r in old)
print('PASS CLASSIC unbound old device no new telemetry')
mark('CLASSIC native rebind');subprocess.run(['python3',str(pathlib.Path(__file__).with_name('bind.py')),'rebind'],check=True)
subprocess.run(['python3','tools/scope_sync.py','once','--stack-dir',str(ROOT)],cwd=ROOT,check=True)
new=read_private('v001-bound.json')['CLASSIC'];assert new['device_id']!=classic['device_id']
gate('CLASSIC',new,{'ohmpilot_power_w':1111.25,'ohmpilot_temperature_c':67.5,'ohmpilot_flow_state':'normal'},edge)
for task,info in (('CLASSIC',new),('SITE',site)):
    api('DELETE','/api/v1/device/'+info['device_id'],tenant);wait_for(task+' final unbound device discovery',lambda:discover(info,False),100)
print('PASS GLOBAL all native monitoring gates')
