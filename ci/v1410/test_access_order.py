#!/usr/bin/env python3
"""Independent CE v1.4.9 access-first ordering fixture; no platform claim."""
import unittest
from access_order import AccessOrder,voucher
class API:
    def __init__(self):self.items={};self.calls=[];self.err=None
    def __call__(self,method,path,tenant,body=None,query=None):
        self.calls.append((method,path));assert tenant=='fixture-tenant'
        if method=='POST' and path=='/api/v1/service/access':
            aid=str(len(self.calls));self.items[aid]={**body,'id':aid,'tenant_id':'f00d1234'};return {'id':aid}
        if method=='GET' and path=='/api/v1/service/access/list':return {'total':len(self.items),'list':list(self.items.values())}
        if method=='GET' and path=='/api/v1/service/access/device/list':
            assert any(r['voucher']==query['voucher'] for r in self.items.values())
            if self.err:raise RuntimeError(self.err)
            return {'total':1,'list':[{'device_number':'fixture-number'}]}
        if method=='DELETE' and path.startswith('/api/v1/service/access/'):
            del self.items[path.rsplit('/',1)[1]];return None
        raise AssertionError('unexpected API route')
class Tests(unittest.TestCase):
    def setUp(self):self.api=API();self.order=AccessOrder(self.api,'fixture-tenant','fixture-plugin');self.cfg={'source_id':'fixture-classic'}
    def test_create_discover_order(self):
        with self.assertRaises(AssertionError):self.order.discover('unknown',self.cfg)
        self.assertNotIn(('GET','/api/v1/service/access/device/list'),self.api.calls)
        aid=self.order.create('fixture',self.cfg);self.assertEqual(len(self.order.discover(aid,self.cfg)['list']),1)
        self.assertLess(self.api.calls.index(('POST','/api/v1/service/access')),self.api.calls.index(('GET','/api/v1/service/access/device/list')))
    def test_negative_is_present_and_cleaned(self):
        aid=self.order.create('fixture',self.cfg);self.api.err='GET /api/v1/service/access/device/list: returned code 105001'
        self.assertEqual(self.order.denied(aid,self.cfg),'plugin-stage-no-result')
        self.order.delete(aid);self.assertEqual(self.api.items,{})
        with self.assertRaises(AssertionError):self.order.denied(aid,self.cfg)
    def test_database_or_network_failure_not_negative_success(self):
        aid=self.order.create('fixture',self.cfg)
        for reason in ('GET /api/v1/service/access/device/list: returned code 100003','GET /api/v1/service/access/device/list: HTTP 500, code None','network unreachable'):
            self.api.err=reason
            with self.assertRaises(AssertionError):self.order.denied(aid,self.cfg)
    def test_wrong_voucher_scope_and_duplicates(self):
        aid=self.order.create('fixture',self.cfg)
        with self.assertRaises(AssertionError):self.order.discover(aid,{'source_id':'different'})
        self.api.items[aid]['tenant_id']='foreign1'
        with self.assertRaises(AssertionError):self.order.discover(aid,self.cfg)
        self.api.items[aid]['tenant_id']='f00d1234';self.api.items['duplicate']={**self.api.items[aid],'id':'duplicate'}
        with self.assertRaises(AssertionError):self.order.discover(aid,self.cfg)
if __name__=='__main__':unittest.main(verbosity=2)
