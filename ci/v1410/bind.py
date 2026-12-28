#!/usr/bin/env python3
from lab_api import *
import hashlib,sys
from access_order import AccessOrder,voucher
import re
phase=sys.argv[1];assert phase in ('site','classic','deny','rebind')
STAGE='tenant-auth'
def mark(stage):
    global STAGE
    STAGE=stage
    print('START_BIND '+phase+' '+stage,flush=True)
def done():print('PASS_BIND '+phase+' '+STAGE,flush=True)
def fail(typ,exc,tb):
    match=re.search(r'(?:returned code |HTTP [0-9]{3}, code )([0-9]{1,8})$',str(exc))
    print('FAIL_BIND '+phase+' '+STAGE+(' api-code-'+match.group(1) if match else ''),flush=True)
    # Raw traceback stays in private runner log, never copied to artifact.
    sys.__excepthook__(typ,exc,tb)
sys.excepthook=fail
mark('tenant-auth');admin,tenant=init();done()
mark('installed-service-form')
installation=next(e['installation'] for e in api('GET','/api/v1/plugin/catalog',admin) if e['id']=='fronius-solar');assert installation['state']=='enabled'
pid=api('GET','/api/v1/service/plugin/info',tenant,query={'service_identifier':'fronius-solar'})['id']
form=api('GET','/api/v1/service/access/voucher/form',tenant,query={'service_plugin_id':pid})
assert all(k in json.dumps(form) for k in ('base_url','source_id','profile','component_id'));done()
order=AccessOrder(api,tenant,pid)
site={'base_url':'http://172.31.219.240:8080','source_id':'V001-lab-site'}
classic={'base_url':site['base_url'],'source_id':'V001-lab-classic','profile':'ohmpilot-classic','component_id':'700001'}
if phase=='deny':
    mark('classic-access-create');aid=order.create('TP819-LAB-V001-CLASSIC',classic);save_private('v001-classic-access.json',{'access_id':aid,'voucher':voucher(classic)});done()
    mark('classic-no-cidr-no-result');result=order.denied(aid,classic);done()
    mark('site-positive-witness');saved=read_private('v001-bound.json')['SITE'];assert len(order.discover(saved['access_id'],site)['list'])==1;done()
    sys.exit(0)
try: state=read_private('v001-bound.json')
except FileNotFoundError: state={}
task='SITE' if phase=='site' else 'CLASSIC';cfg=site if phase=='site' else classic
remote='site' if phase=='site' else 'ohmpilot:component:700001'
number='tp-'+hashlib.sha256(json.dumps(['fronius-solar',cfg['source_id'],remote],separators=(',',':')).encode()).hexdigest()[:28]
name='TP819-LAB-V001-'+task
if phase=='rebind':
    persistent=state[task];old_id=persistent['device_id'];aid=persistent['access_id'];cid=persistent['config_id'];name+='-rebind'
    mark('persisted-access-verify');order.verify(aid,cfg);done()
elif phase=='site':
    mark('site-access-create');aid=order.create(name,cfg);done()
else:
    mark('persisted-access-verify');saved=read_private('v001-classic-access.json');assert saved['voucher']==voucher(cfg);aid=order.verify(saved['access_id'],cfg);done()
mark('positive-device-discovery');records=order.discover(aid,cfg)['list'];assert len(records)==1
record=records[0];assert record['device_number']==number and json.loads(record['protocol_config'])=={'remote_id':remote,'device_number':number} and not record.get('is_bind',False);done()
if phase=='classic':
    mark('negative-persisted-access-no-result')
    for i,changes in enumerate(({'component_id':'0'},{'component_id':'0700001'},{'component_id':'999999'},{'base_url':'http://192.0.2.1'},{'profile':'ohmpilot-device'})):
        bad={**classic,**changes};temp=order.create('TP819-LAB-V001-NEG-'+str(i),bad)
        try:order.denied(temp,bad)
        finally:order.delete(temp)
        assert len(order.discover(aid,cfg)['list'])==1
    done()
if phase!='rebind':
    mark('native-template')
    template=api('POST','/api/v1/device/template',tenant,{'name':name,'description':'Synthetic Fronius monitoring fixture only'})
    if isinstance(template,dict) and template.get('id'):tid=template['id']
    else:
        hits=[x for x in api('GET','/api/v1/device/template',tenant,query={'name':name,'page':1,'page_size':10})['list'] if x.get('name')==name];assert len(hits)==1;tid=hits[0]['id']
    fields=([('pv_power_w','W','Number'),('grid_power_w','W','Number'),('load_power_w','W','Number'),('energy_total_wh','Wh','Number'),('battery_power_w','W','Number')] if task=='SITE' else [('ohmpilot_power_w','W','Number'),('ohmpilot_temperature_c','C','Number'),('ohmpilot_flow_state','','String'),('source_timestamp','','String'),('observed_at','','String')])
    for k,u,typ in fields:api('POST','/api/v1/device/model/telemetry',tenant,{'data_identifier':k,'data_name':k,'unit':u,'data_type':typ,'read_write_flag':'R','description':'Synthetic fixture only','device_template_id':tid})
    done();mark('native-device-config')
    cid=api('POST','/api/v1/device_config',tenant,{'name':name+'-config','device_type':'1','protocol_type':'MQTT','device_conn_type':'B','device_template_id':tid})['id'];done()
mark('native-device-batch-bind');result=api('POST','/api/v1/device/service/access/batch',tenant,{'service_access_id':aid,'device_list':[{'device_name':name,'device_number':number,'device_config_id':cid,'protocol_config':record['protocol_config']}]})
if isinstance(result,list) and len(result)==1:bound=result[0]
else:
    hits=[x for x in api('GET','/api/v1/device/list',tenant,query={'name':name,'page':1,'page_size':10})['list'] if x.get('name')==name];assert len(hits)==1;bound=hits[0]
assert bound.get('id');done()
mark('native-scoped-device-detail')
detail=api('GET','/api/v1/device/detail/'+bound['id'],tenant)
# Independent check of the exact CE stored number, not the external discovery number.
scoped='svc-'+hashlib.sha256((order.scope+':'+aid+':'+number).encode()).hexdigest()[:32]
assert detail['id']==bound['id'] and detail.get('tenant_id')==order.scope and detail.get('service_access_id')==aid
assert detail.get('device_number')==scoped and scoped!=number and json.loads(detail['protocol_config'])=={'remote_id':remote,'device_number':number}
assert detail.get('is_enabled')=='enabled' and detail.get('activate_flag')=='active'
if phase=='rebind':assert bound['id']!=old_id
state[task]={'device_id':bound['id'],'device_number':number,'voucher':voucher(cfg),'access_id':aid,'config_id':cid}
if 'SITE' in state and 'CLASSIC' in state:assert state['SITE']['device_id']!=state['CLASSIC']['device_id']
save_private('v001-bound.json',state);done()
print('PASS '+task+' native bind')
