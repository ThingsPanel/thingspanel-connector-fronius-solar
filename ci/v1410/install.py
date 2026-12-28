#!/usr/bin/env python3
from lab_api import *
import sys
admin,tenant=init()
phase=sys.argv[1];assert phase in ('site','classic')
key='FRONIUS_OHMPILOT_ALLOWED_CIDRS'; cidr='172.31.219.240/32'
entries=[c for c in api('GET','/api/v1/plugin/catalog',admin) if c.get('id')=='fronius-solar']
assert len(entries)==1 and entries[0].get('version')=='1.0.1'
entry=entries[0]; field=entry.get('fields',{}).get(key)
assert isinstance(field,dict) and not field.get('required',False) and not field.get('secret',False) and not field.get('default') and field.get('pattern')
print('PASS optional CIDR no default')
if phase=='site':
    assert not entry.get('installation'),'fresh isolated run required'
    row=api('POST','/api/v1/plugin/installs',admin,{'plugin_id':'fronius-solar','config':{}},headers={'Idempotency-Key':'tp819-lab-v001-install'})
    assert row.get('id') and row.get('state') not in ('pending_config','failed','error')
else:
    row=entry['installation'];assert row['state']=='enabled'
    row=api('GET','/api/v1/plugin/installs/'+row['id'],admin)
    assert row['state']=='enabled' and not row.get('config',{}).get(key)
    oldgen=row['generation'];path='/api/v1/plugin/installs/'+row['id']+'/config'
    # Only invalid strings; test API form rejection, not unapproved actual destination.
    for invalid in ('0.0.0.0/0','::/0','not-cidr','172.31.219.240/32,0.0.0.0/0'):
        try: api('PUT',path,admin,{'config':{key:invalid}})
        except RuntimeError as exc: assert 'HTTP 400' in str(exc) or 'returned code 400' in str(exc)
        else: raise AssertionError('invalid CIDR accepted')
        unchanged=api('GET','/api/v1/plugin/installs/'+row['id'],admin)
        assert unchanged['state']=='enabled' and unchanged['generation']==oldgen and not unchanged.get('config',{}).get(key)
    print('PASS invalid operator CIDRs rejected')
    row=api('PUT',path,admin,{'config':{key:cidr}})
    assert row.get('state') in ('installing','enabled') and row.get('config',{}).get(key)==cidr
for i in range(72):
    row=api('GET','/api/v1/plugin/installs/'+row['id'],admin)
    view={k:row.get(k) for k in ('id','plugin_id','state','desired','health','version','generation','op_step','error_code')}
    print('V001 install',view,flush=True)
    if row.get('state')=='enabled':
        if phase=='site': assert not row.get('config',{}).get(key)
        else: assert row.get('config',{}).get(key)==cidr and row['generation']>oldgen
        save_private('v001-install-evidence.json',view)
        print('PASS enabled site without CIDR' if phase=='site' else 'PASS operator exact classic CIDR via native config')
        break
    if row.get('state') in ('failed','disabled','error','pending_config'):raise RuntimeError('unexpected install state')
    time.sleep(5)
else:raise RuntimeError('install deadline reached')
