#!/usr/bin/env python3
from lab_api import *
import hashlib,sys
admin,tenant=init();phase=sys.argv[1];assert phase in ('site','classic','deny','rebind')
installation=next(e['installation'] for e in api('GET','/api/v1/plugin/catalog',admin) if e['id']=='fronius-solar');assert installation['state']=='enabled'
pid=api('GET','/api/v1/service/plugin/info',tenant,query={'service_identifier':'fronius-solar'})['id']
form=api('GET','/api/v1/service/access/voucher/form',tenant,query={'service_plugin_id':pid})
assert all(k in json.dumps(form) for k in ('base_url','source_id','profile','component_id'))
site={'base_url':'http://172.31.219.240:8080','source_id':'V001-lab-site'}
classic={'base_url':site['base_url'],'source_id':'V001-lab-classic','profile':'ohmpilot-classic','component_id':'700001'}
def voucher(cfg):return json.dumps(cfg,separators=(',',':'))
def discover(cfg):return api('GET','/api/v1/service/access/device/list',tenant,query={'voucher':voucher(cfg),'page':1,'page_size':10})
def denied(cfg):
    try: result=discover(cfg)
    except RuntimeError as exc:
        # Genuine server denial only, not connection exception or arbitrary malformed result.
        assert 'returned code ' in str(exc) or 'HTTP 400' in str(exc) or 'HTTP 403' in str(exc) or 'HTTP 500' in str(exc)
        return
    assert isinstance(result,dict) and result.get('list')==[], 'unauthorized discovery produced a device or unexpected envelope'
if phase=='deny':
    denied(classic)
    assert len(discover(site)['list'])==1
    print('PASS classic unauthorized discovery denied and SITE remains discoverable');sys.exit(0)
try: state=read_private('v001-bound.json')
except FileNotFoundError: state={}
if phase in ('classic','rebind'):
    for changes in ({'component_id':'0'},{'component_id':'0700001'},{'component_id':'999999'},{'base_url':'http://192.0.2.1'},{'profile':'ohmpilot-device'}):denied({**classic,**changes})
    print('PASS CLASSIC bad discovery denied')
task='SITE' if phase=='site' else 'CLASSIC';cfg=site if phase=='site' else classic
remote='site' if phase=='site' else 'ohmpilot:component:700001'
number='tp-'+hashlib.sha256(json.dumps(['fronius-solar',cfg['source_id'],remote],separators=(',',':')).encode()).hexdigest()[:28]
records=discover(cfg)['list'];assert len(records)==1
record=records[0];assert record['device_number']==number and json.loads(record['protocol_config'])=={'remote_id':remote} and not record.get('is_bind',False)
name='TP819-LAB-V001-'+task
if phase=='rebind':
    persistent=state[task];old_id=persistent['device_id'];aid=persistent['access_id'];cid=persistent['config_id'];name+='-rebind'
else:
    aid=api('POST','/api/v1/service/access',tenant,{'name':name,'service_plugin_id':pid,'voucher':voucher(cfg)})['id']
    template=api('POST','/api/v1/device/template',tenant,{'name':name,'description':'Synthetic Fronius monitoring fixture only'})
    if isinstance(template,dict) and template.get('id'):tid=template['id']
    else:
        hits=[x for x in api('GET','/api/v1/device/template',tenant,query={'name':name,'page':1,'page_size':10})['list'] if x.get('name')==name];assert len(hits)==1;tid=hits[0]['id']
    fields=([('pv_power_w','W','Number'),('grid_power_w','W','Number'),('load_power_w','W','Number'),('energy_total_wh','Wh','Number'),('battery_power_w','W','Number')] if task=='SITE' else [('ohmpilot_power_w','W','Number'),('ohmpilot_temperature_c','C','Number'),('ohmpilot_flow_state','','String'),('source_timestamp','','String'),('observed_at','','String')])
    for k,u,typ in fields:api('POST','/api/v1/device/model/telemetry',tenant,{'data_identifier':k,'data_name':k,'unit':u,'data_type':typ,'read_write_flag':'R','description':'Synthetic fixture only','device_template_id':tid})
    cid=api('POST','/api/v1/device_config',tenant,{'name':name+'-config','device_type':'1','protocol_type':'MQTT','device_conn_type':'B','device_template_id':tid})['id']
result=api('POST','/api/v1/device/service/access/batch',tenant,{'service_access_id':aid,'device_list':[{'device_name':name,'device_number':number,'device_config_id':cid,'protocol_config':record['protocol_config']}]})
if isinstance(result,list) and len(result)==1:bound=result[0]
else:
    hits=[x for x in api('GET','/api/v1/device/list',tenant,query={'name':name,'page':1,'page_size':10})['list'] if x.get('name')==name];assert len(hits)==1;bound=hits[0]
assert bound.get('id')
if phase=='rebind':assert bound['id']!=old_id
state[task]={'device_id':bound['id'],'device_number':number,'voucher':voucher(cfg),'access_id':aid,'config_id':cid}
if 'SITE' in state and 'CLASSIC' in state:assert state['SITE']['device_id']!=state['CLASSIC']['device_id']
save_private('v001-bound.json',state)
print('PASS '+task+' native bind')
