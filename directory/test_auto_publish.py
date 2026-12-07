"""Isolated HTTP handler tests. The signer is mocked; no live network or wallet."""
import hashlib
import http.client
import http.server
import json
import pathlib
import tempfile
import threading
import time
import unittest
from unittest.mock import patch
import directory_server as ds

WALLET='aur1'+'q'*38
PEER1='12D3KooW'+'A'*44
PEER2='12D3KooW'+'B'*44
PATH='/v1/identities/'+WALLET

def cert(peer=PEER1, offset=-100, expiry=None, signature='test'):
    now=int(time.time())
    return json.dumps({'identity':{'version':1,'network':ds.CHAIN,'genesis':ds.GENESIS,'wallet':WALLET,'peer_id':peer,'issued_at':now+offset,'expires_at':now+3600 if expiry is None else expiry,'nonce':'test'},'public_key':'test','signature':signature}).encode()

class AutoPublishTest(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.srv=http.server.ThreadingHTTPServer(('127.0.0.1',0),ds.Handler)
        self.srv.store=pathlib.Path(self.temp.name)
        self.srv.trust_local_proxy=False
        self.srv.limiter=ds.RequestLimiter()
        self.srv.write_lock=threading.Lock()
        self.srv.open_registration=True
        self.srv.allowed=set()
        self.srv.access_mode='devnet-free'
        self.srv.window_start=time.monotonic()
        self.srv.window_count=0
        self.srv.last_attempt={}
        self.srv.signer='mock-signer'
        self.srv.registry=None
        self.file=self.srv.store/(WALLET+'.json')
        self.old=cert()
        self.file.write_bytes(self.old)
        self.thread=threading.Thread(target=self.srv.serve_forever,kwargs={'poll_interval':0.01},daemon=True)
        self.thread.start()
        self.addCleanup(self.close)
        self.mock=patch.object(ds.subprocess,'run',side_effect=self.verify)
        self.signer=self.mock.start()
        self.addCleanup(self.mock.stop)
    def close(self):
        self.srv.shutdown(); self.srv.server_close(); self.thread.join(2)
    def verify(self,args,**kwargs):
        c=json.loads(pathlib.Path(args[-1]).read_bytes())
        ok=c['signature']=='test'
        return ds.subprocess.CompletedProcess(args,0 if ok else 1,'SIGNATURE: VALID\nWallet: '+WALLET+'\nPeer: '+c['identity']['peer_id']+'\nNetwork: '+ds.CHAIN if ok else '', '')
    def req(self,body,match=None,path=PATH+'/auto-publish'):
        conn=http.client.HTTPConnection('127.0.0.1',self.srv.server_port,timeout=3)
        try:
            headers={'Content-Type':'application/json'}
            if match is not None: headers['If-Match']=match
            conn.request('PUT',path,body,headers)
            r=conn.getresponse();r.read();return r.status
        finally:conn.close()
    def tag(self,raw=None):
        return '"'+hashlib.sha256(self.old if raw is None else raw).hexdigest()+'"'
    def test_renewal(self):
        new=cert(offset=-50)
        self.assertEqual(self.req(new,self.tag()),201)
        self.assertEqual(self.file.read_bytes(),new)
        self.signer.assert_called_once()
    def test_device_change_rejected(self):
        self.assertEqual(self.req(cert(PEER2,-50),self.tag()),409)
        self.assertEqual(self.file.read_bytes(),self.old)
        self.signer.assert_not_called()
    def test_race_rejected(self):
        newer=cert(PEER2,-70)
        self.file.write_bytes(newer)
        self.assertEqual(self.req(cert(offset=-50),self.tag()),412)
        self.assertEqual(self.file.read_bytes(),newer)
        self.signer.assert_not_called()
    def test_missing_precondition(self):
        self.assertEqual(self.req(cert(offset=-50)),428)
        self.assertEqual(self.file.read_bytes(),self.old)
    def test_absent(self):
        self.file.unlink()
        self.assertEqual(self.req(cert(offset=-50),self.tag()),412)
        self.assertFalse(self.file.exists())
    def test_expired(self):
        old=cert(offset=-100,expiry=int(time.time())-1)
        self.file.write_bytes(old)
        self.assertEqual(self.req(cert(offset=-50),self.tag(old)),412)
        self.assertEqual(self.file.read_bytes(),old)
    def test_bad_signature(self):
        self.assertEqual(self.req(cert(offset=-50,signature='invalid'),self.tag()),403)
        self.assertEqual(self.file.read_bytes(),self.old)
    def test_rollback(self):
        self.assertEqual(self.req(cert(offset=-150),self.tag()),409)
        self.assertEqual(self.file.read_bytes(),self.old)
    def test_explicit_device_change(self):
        new=cert(PEER2,-50)
        self.assertEqual(self.req(new,path=PATH),201)
        self.assertEqual(self.file.read_bytes(),new)
    def test_idempotent(self):
        self.assertEqual(self.req(self.old,self.tag()),200)
        self.assertEqual(self.file.read_bytes(),self.old)
    def test_legacy_route_rejects_suffix(self):
        self.assertEqual(self.req(cert(offset=-50),self.tag(),path=PATH+'/unknown'),404)
        self.assertEqual(self.file.read_bytes(),self.old)

if __name__=='__main__':unittest.main(verbosity=2)
