"""Stock v1.4.9 resolves exact persisted voucher in current tenant before discovery."""
import json,re

def voucher(cfg):return json.dumps(cfg,separators=(',',':'))
class AccessOrder:
    def __init__(self,api,tenant,plugin_id):self.api,self.tenant,self.pid=api,tenant,plugin_id;self.scope=None
    def rows(self):
        r=self.api('GET','/api/v1/service/access/list',self.tenant,query={'service_plugin_id':self.pid,'page':1,'page_size':100})
        assert isinstance(r,dict) and isinstance(r.get('list'),list) and r.get('total')==len(r['list'])
        return r['list']
    def verify(self,aid,cfg):
        rows=self.rows();matches=[r for r in rows if r.get('id')==aid]
        assert len(matches)==1 and matches[0].get('service_plugin_id')==self.pid and matches[0].get('voucher')==voucher(cfg)
        scope=matches[0].get('tenant_id');assert isinstance(scope,str) and scope and (self.scope is None or scope==self.scope);self.scope=scope
        # A duplicate identical voucher in this tenant would make stock .First() ambiguous.
        assert sum(r.get('voucher')==voucher(cfg) for r in rows)==1
        return aid
    def create(self,name,cfg):
        aid=self.api('POST','/api/v1/service/access',self.tenant,{'name':name,'service_plugin_id':self.pid,'voucher':voucher(cfg)})['id']
        assert isinstance(aid,str) and aid
        return self.verify(aid,cfg)
    def discover(self,aid,cfg):
        self.verify(aid,cfg)
        return self.api('GET','/api/v1/service/access/device/list',self.tenant,query={'voucher':voucher(cfg),'page':1,'page_size':10})
    def denied(self,aid,cfg):
        # Verify persisted exact access outside exception handling. A DB error
        # from missing access or network failure is NOT a valid negative.
        self.verify(aid,cfg)
        try: result=self.discover(aid,cfg)
        except RuntimeError as exc:
            # CE wraps plugin communication/response failure as 105001. This
            # proves upstream-plugin-stage failure/no device, not exact reason.
            assert re.search(r'(?:returned code |HTTP [0-9]{3}, code )105001$',str(exc))
            return 'plugin-stage-no-result'
        assert isinstance(result,dict) and result.get('list')==[]
        return 'empty-result'
    def delete(self,aid):
        self.api('DELETE','/api/v1/service/access/'+aid,self.tenant)
        assert not any(r.get('id')==aid for r in self.rows())
