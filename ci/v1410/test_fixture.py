#!/usr/bin/env python3
"""Loopback-only self-test of the *proposal fixture*, never stock platform."""
import json,pathlib,subprocess,sys,tempfile,time,urllib.request,urllib.error
root=pathlib.Path(__file__).resolve().parent
with tempfile.TemporaryDirectory() as d:
 p=pathlib.Path(d);state=p/'state';ready=p/'ready'
 def phase(s): tmp=state.with_suffix('.tmp');tmp.write_text(json.dumps({'phase':s}));tmp.replace(state)
 phase('baseline')
 binary=p/'simulator'
 subprocess.run(['go','build','-trimpath','-o',str(binary),str(root/'simulator.go')],check=True)
 proc=subprocess.Popen([str(binary),'--state',str(state),'--ready',str(ready)])
 try:
  for i in range(100):
   if ready.exists(): break
   time.sleep(.02)
  port=int(ready.read_text());base=f'http://127.0.0.1:{port}'
  opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
  def data():
   with opener.open(base+'/solar_api/v1/GetPowerFlowRealtimeData.fcgi',timeout=2) as r:
    return json.load(r)['Body']['Data']
  x=data();assert x['Site']['P_PV']==800 and x['Smartloads']['Ohmpilots']['700001']['P_AC_Total']==412.5
  phase('wrong-component');x=data();assert '700001' not in x['Smartloads']['Ohmpilots'] and x['Site']['P_PV']==800
  phase('recovery');x=data();assert x['Site']['P_PV']==1200 and x['Smartloads']['Ohmpilots']['700001']['P_AC_Total']==0 and x['Smartloads']['Ohmpilots']['700001']['Temperature']==0
  phase('null-temperature');assert data()['Smartloads']['Ohmpilots']['700001']['Temperature'] is None
  phase('post-unbind');assert data()['Smartloads']['Ohmpilots']['700001']['P_AC_Total']==1111.25
  for path in ('/solar_api/v1/GetOhmPilotRealtimeData.cgi?Scope=Device&DeviceId=1','/solar_api/v1/GetPowerFlowRealtimeData.fcgi?junk=1'):
   try: opener.open(base+path,timeout=2)
   except urllib.error.HTTPError as e: assert e.code==404
   else: raise AssertionError('unexpected alternate path')
  try: opener.open(urllib.request.Request(base+'/solar_api/v1/GetPowerFlowRealtimeData.fcgi',data=b'{}',method='POST'),timeout=2)
  except urllib.error.HTTPError as e: assert e.code==405
  else: raise AssertionError('write accepted')
  print('PASS independent synthetic fixture phases and denied wrong/control route; no platform run')
 finally:
  proc.terminate();proc.wait(timeout=3)
