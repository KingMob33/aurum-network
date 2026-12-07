#!/usr/bin/env python3
"""AURUM devnet pilot: opt-in, one signed certificate per allowlisted wallet."""
import argparse, hashlib, http.server, json, os, pathlib, re, ssl, subprocess, tempfile, time, threading
CHAIN='aurum-testnet-2'
GENESIS='cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45'
WALLET=re.compile(r'aur1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}\Z')
LIMIT=8192

def unique(pairs):
    d={}
    for k,v in pairs:
        if k in d: raise ValueError('duplicate key')
        d[k]=v
    return d

def decode(raw,wallet):
    c=json.loads(raw,object_pairs_hook=unique); i=c['identity']; now=int(time.time())
    if set(c)!={'identity','public_key','signature'} or set(i)!={'version','network','genesis','wallet','peer_id','issued_at','expires_at','nonce'}: raise ValueError('schema')
    if i['version']!=1 or i['network']!=CHAIN or i['genesis']!=GENESIS or i['wallet']!=wallet: raise ValueError('identity')
    issued,expiry=i['issued_at'],i['expires_at']
    if type(issued) is not int or type(expiry) is not int or not (issued<=now+60 and now<expiry and 0<expiry-issued<=30*86400): raise ValueError('time')
    if not isinstance(i['peer_id'],str) or not re.fullmatch(r'12D3KooW[1-9A-HJ-NP-Za-km-z]{44}',i['peer_id']): raise ValueError('peer')
    return c

import ipaddress

def client_ip(peer, headers, trust_proxy=False):
    address = ipaddress.ip_address(peer)

    if trust_proxy:
        if not address.is_loopback:
            raise ValueError("Untrusted proxy")

        if len(headers) != 1:
            raise ValueError("Missing or duplicate proxy header")

        value = headers[0].strip()

        if "," in value or "%" in value:
            raise ValueError("Invalid proxy address")

        address = ipaddress.ip_address(value)

    mapped = getattr(address, "ipv4_mapped", None)
    return str(mapped if mapped else address)


class RequestLimiter:
    LIMITS = {"GET": (60, 120), "PUT": (6, 30)}

    def __init__(self):
        self.lock = threading.Lock()
        self.start = None
        self.counts = {}
        self.totals = {}

    def allow(self, method, address, now=None):
        if now is None:
            now = time.monotonic()

        per_ip, global_limit = self.LIMITS[method]

        with self.lock:
            if self.start is None or now - self.start >= 60:
                self.start = now
                self.counts.clear()
                self.totals.clear()

            key = (method, address)

            if self.totals.get(method, 0) >= global_limit:
                return False

            if self.counts.get(key, 0) >= per_ip:
                return False

            self.counts[key] = self.counts.get(key, 0) + 1
            self.totals[method] = self.totals.get(method, 0) + 1
            return True


class Server(http.server.ThreadingHTTPServer):
    daemon_threads = True
    block_on_close = False
    request_queue_size = 16

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.worker_slots = threading.BoundedSemaphore(4)
        self.write_lock = threading.Lock()
        self.limiter = RequestLimiter()

    def get_request(self):
        sock, addr = super().get_request()
        sock.settimeout(5)
        return sock, addr

    def process_request(self, request, address):
        if not self.worker_slots.acquire(blocking=False):
            self.shutdown_request(request)
            return
        try:
            super().process_request(request, address)
        except BaseException:
            self.worker_slots.release()
            raise

    def process_request_thread(self, request, address):
        try:
            try:
                secure = self.tls_context.wrap_socket(
                    request, server_side=True
                )
            except (OSError, ssl.SSLError):
                request.close()
                return
            super().process_request_thread(secure, address)
        finally:
            self.worker_slots.release()

def prune_expired(store, now=None):
    if now is None:
        now = int(time.time())

    removed = 0

    for path in store.glob("*.json"):
        try:
            c = json.loads(
                path.read_bytes(),
                object_pairs_hook=unique
            )
            i = c["identity"]
            expiry = i["expires_at"]

            if i["wallet"] != path.stem:
                continue

            if type(expiry) is int and expiry <= now:
                path.unlink()
                removed += 1

        except (ValueError, TypeError, KeyError):
            continue

    return removed


def merge_legacy(entries, path, now=None):
    if path is None:
        return

    if now is None:
        now = int(time.time())

    legacy = json.loads(
        path.read_bytes(), object_pairs_hook=unique
    )

    if not isinstance(legacy, dict) or len(legacy) > 16:
        raise ValueError("Invalid legacy registry")

    for peer, expiry in legacy.items():
        if not re.fullmatch(
            r"12D3KooW[1-9A-HJ-NP-Za-km-z]{44}", peer
        ):
            raise ValueError("Invalid legacy peer")

        if type(expiry) is not int:
            raise ValueError("Invalid legacy expiry")

        if expiry > now:
            entries.setdefault(peer, expiry)


def refresh_registry(srv, verify=False):
    entries = {}
    for path in srv.store.glob("*.json"):
        raw = path.read_bytes()
        c = json.loads(raw, object_pairs_hook=unique)
        i = c["identity"]
        if i["expires_at"] <= int(time.time()):
            continue
        c = decode(raw, path.stem)
        peer = i["peer_id"]
        if verify:
            r = subprocess.run(
                [srv.signer, "-verify", str(path)],
                capture_output=True, text=True, timeout=15
            )
            lines = set(r.stdout.splitlines())
            needed = {
                "SIGNATURE: VALID",
                "Wallet: " + path.stem,
                "Peer: " + peer,
                "Network: " + CHAIN
            }
            if r.returncode or not needed.issubset(lines):
                raise ValueError("Invalid stored identity")
        entries[peer] = max(
            entries.get(peer, 0), i["expires_at"]
        )

    merge_legacy(entries, getattr(srv, "legacy_peers", None))
    raw = json.dumps(entries).encode()
    if len(raw) > 65536:
        raise ValueError("Registry too large")

    with tempfile.NamedTemporaryFile(
        dir=srv.registry.parent, delete=False
    ) as f:
        tmp = pathlib.Path(f.name)
        f.write(raw)
    try:
        os.chmod(tmp, 0o640)
        os.replace(tmp, srv.registry)
    finally:
        tmp.unlink(missing_ok=True)

    print("REGISTRY UPDATED:", len(entries), flush=True)

def refresh_registry_or_close(srv):
    try:
        refresh_registry(srv)
    except Exception as exc:
        srv.registry.unlink(missing_ok=True)
        raise OSError("Registry update failed") from exc


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self,*args): pass  # Do not log lookup addresses.
    def reply(self,status,raw=b''):
        self.send_response(status); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(raw))); self.send_header('Cache-Control','no-store'); self.end_headers()
        if raw:self.wfile.write(raw)
    def wallet(self, automatic=False):
        prefix='/v1/identities/'
        w=self.path[len(prefix):] if self.path.startswith(prefix) else ''
        if automatic:
            suffix='/auto-publish'
            w=w[:-len(suffix)] if w.endswith(suffix) else ''
        return w if WALLET.fullmatch(w) and (self.server.open_registration or w in self.server.allowed) else None
    def do_GET(self):
        try:
            address = client_ip(
                self.client_address[0],
                self.headers.get_all("X-Aurum-Client-IP", []),
                self.server.trust_local_proxy
            )
        except ValueError:
            self.close_connection = True
            return self.reply(400)
        if not self.server.limiter.allow("GET", address):
            self.close_connection = True
            return self.reply(429)
        w=self.wallet()
        if not w: return self.reply(404)
        try:
            raw=(self.server.store/(w+'.json')).read_bytes(); decode(raw,w)
        except (OSError,ValueError,TypeError,KeyError):return self.reply(404)
        self.reply(200,raw)
    def do_PUT(self):
        try:
            address = client_ip(
                self.client_address[0],
                self.headers.get_all("X-Aurum-Client-IP", []),
                self.server.trust_local_proxy
            )
        except ValueError:
            self.close_connection = True
            return self.reply(400)
        if not self.server.limiter.allow("PUT", address):
            self.close_connection = True
            return self.reply(429)
        if not self.server.write_lock.acquire(blocking=False):
            return self.reply(503)
        try:
            self.register_identity()
        finally:
            self.server.write_lock.release()

    def register_identity(self):
        if self.server.access_mode != 'devnet-free':
            return self.reply(503)
        # Dedicated route: legacy servers reject this path instead of silently
        # ignoring a conditional header. Normal explicit PUT remains unchanged.
        automatic=self.path.endswith('/auto-publish')
        w=self.wallet(automatic)
        if not w:return self.reply(404)
        try:
            if self.headers.get('Transfer-Encoding') or self.headers.get('Content-Type')!='application/json':return self.reply(400)
            n=int(self.headers.get('Content-Length','0'))
            if not 0<n<=LIMIT:return self.reply(413)
            raw=self.rfile.read(n)
            if len(raw)!=n:return self.reply(400)
            c=decode(raw,w)
            dest=self.server.store/(w+'.json')
            if automatic:
                # do_PUT holds write_lock across the precondition and commit.
                # No creation, expired-record resurrection or device change.
                match=self.headers.get_all('If-Match', [])
                if len(match)!=1 or not re.fullmatch(r'"[0-9a-f]{64}"',match[0]):
                    return self.reply(428)
                try:
                    with dest.open('rb') as f:
                        current=f.read(LIMIT+1)
                except FileNotFoundError:
                    return self.reply(412)
                if len(current)>LIMIT or match[0]!='"'+hashlib.sha256(current).hexdigest()+'"':
                    return self.reply(412)
                try:
                    existing=decode(current,w)
                except (ValueError,TypeError,KeyError,UnicodeError):
                    return self.reply(412)
                if existing['identity']['peer_id']!=c['identity']['peer_id']:
                    return self.reply(409)
            if self.server.open_registration:
                now = time.monotonic()
                if now-self.server.window_start >= 60:
                    self.server.window_start = now
                    self.server.window_count = 0
                if self.server.window_count >= 30:
                    return self.reply(429)
                self.server.window_count += 1
                if not dest.exists():
                    prune_expired(self.server.store)
                    if sum(1 for _ in self.server.store.glob('*.json')) >= 256:
                        return self.reply(503)
            if dest.exists():
                old=json.loads(dest.read_bytes(),object_pairs_hook=unique)
                if c==old:
                    if self.server.registry:
                        refresh_registry_or_close(self.server)
                    return self.reply(200,b'{}')
                if c['identity']['issued_at']<=old['identity']['issued_at']:return self.reply(409)
            # Bound repeated expensive verification even for invalid registrations.
            now=time.monotonic()
            self.server.last_attempt = {
                k:v for k,v in self.server.last_attempt.items()
                if now-v < 3
            }
            if now-self.server.last_attempt.get(w,-1e9)<3:return self.reply(429)
            self.server.last_attempt[w]=now
            with tempfile.NamedTemporaryFile(dir=self.server.store,suffix='.tmp',delete=False) as f:
                tmp=pathlib.Path(f.name); f.write(raw)
            try:
                result=subprocess.run([self.server.signer,'-verify',str(tmp)],capture_output=True,text=True,timeout=15)
                lines=set(line.strip() for line in (result.stdout+'\n'+result.stderr).splitlines())
                needed={'SIGNATURE: VALID','Wallet: '+w,'Peer: '+c['identity']['peer_id'],'Network: '+CHAIN}
                if result.returncode or not needed.issubset(lines):return self.reply(403)
                os.chmod(tmp,0o600)
                os.replace(tmp,dest)
                if self.server.registry:
                    refresh_registry_or_close(self.server)
            finally:tmp.unlink(missing_ok=True)
            self.reply(201,b'{}')
        except (ValueError,TypeError,KeyError,UnicodeError):self.reply(400)
        except (OSError,subprocess.TimeoutExpired):self.reply(503)

def main():
    p=argparse.ArgumentParser();p.add_argument('--listen',default='0.0.0.0');p.add_argument('--port',type=int,default=18086);p.add_argument('--cert',required=True);p.add_argument('--key',required=True);p.add_argument('--signer',required=True);p.add_argument('--store',required=True);p.add_argument('--allow-wallet',action='append',default=[]);p.add_argument('--access-mode',choices=['devnet-free','onchain-license'],required=True);p.add_argument('--open-registration',action='store_true');p.add_argument('--registry');p.add_argument('--trust-local-proxy',action='store_true');p.add_argument('--legacy-peers');a=p.parse_args()
    if a.trust_local_proxy and a.listen != "127.0.0.1":
        p.error("Trusted proxy requires localhost")

    if a.open_registration:
        if a.access_mode != 'devnet-free' or a.listen != '127.0.0.1':
            p.error('Open registration restricted to local devnet')
    elif not a.allow_wallet:
        p.error('Allowlist required')

    if not all(WALLET.fullmatch(w) for w in a.allow_wallet):p.error('invalid wallet allowlist')
    if not os.path.isabs(a.signer) or not os.access(a.signer,os.X_OK):p.error('invalid signer path')
    store=pathlib.Path(a.store);store.mkdir(mode=0o700,parents=True,exist_ok=True)
    srv=Server((a.listen,a.port),Handler);srv.access_mode=a.access_mode;srv.allowed=set(a.allow_wallet);srv.open_registration=a.open_registration;srv.window_start=time.monotonic();srv.window_count=0;srv.store=store;srv.signer=a.signer;srv.last_attempt={}
    srv.trust_local_proxy = a.trust_local_proxy
    srv.legacy_peers = pathlib.Path(a.legacy_peers) if a.legacy_peers else None
    srv.registry = pathlib.Path(a.registry) if a.registry else None
    if srv.registry:
        if not a.open_registration:
            p.error('Registry requires local open registration')
        srv.registry.unlink(missing_ok=True)
        prune_expired(srv.store)
        refresh_registry(srv, verify=True)
    ctx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);ctx.minimum_version=ssl.TLSVersion.TLSv1_2;ctx.load_cert_chain(a.cert,a.key)
    srv.tls_context = ctx
    print(f'AURUM directory pilot TLS port {a.port}',flush=True);srv.serve_forever()
if __name__=='__main__':main()
