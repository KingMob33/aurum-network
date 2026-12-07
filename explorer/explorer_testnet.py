import base64
import json
import re
from decimal import Decimal
from html import escape
from urllib.parse import parse_qs, urlencode
from urllib.request import build_opener, ProxyHandler

import os
RPC = os.environ["AURUM_EXPLORER_RPC"]
CHAIN = "aurum-testnet-1"
CAP = 10**14
MAX_BYTES = 2 * 1024 * 1024
OPENER = build_opener(ProxyHandler({}))

def rpc(endpoint, **params):
    url = RPC + endpoint
    if params:
        url += "?" + urlencode(params)
    with OPENER.open(url, timeout=5) as response:
        raw = response.read(MAX_BYTES + 1)
    if len(raw) > MAX_BYTES:
        raise ValueError("Response too large")
    obj = json.loads(raw)
    if "error" in obj:
        raise ValueError("RPC query failed")
    return obj["result"]

def varint(data, pos):
    value = 0
    for shift in range(0, 70, 7):
        b = data[pos]
        pos += 1
        value |= (b & 127) << shift
        if not b & 128:
            return value, pos
    raise ValueError("Invalid varint")

def fields(data):
    out = {}
    pos = 0
    while pos < len(data):
        tag, pos = varint(data, pos)
        if tag & 7 != 2:
            raise ValueError("Invalid field")
        size, pos = varint(data, pos)
        key = tag >> 3
        if key in out or pos + size > len(data):
            raise ValueError("Invalid protobuf")
        out[key] = data[pos:pos+size]
        pos += size
    return out

def supply_at(height):
    r = rpc(
        "/abci_query",
        path=json.dumps("/cosmos.bank.v1beta1.Query/SupplyOf"),
        data="0x0a0475617572",
        height=height,
        prove="false"
    )["response"]

    if int(r.get("code", 0)) != 0 or int(r["height"]) != height:
        raise ValueError("Supply query failed")

    raw = base64.b64decode(r["value"], validate=True)
    coin = fields(fields(raw)[1])

    if coin[1] != b"uaur":
        raise ValueError("Invalid denomination")

    n = int(coin[2].decode("ascii"))

    if not 0 <= n <= CAP:
        raise ValueError("Invalid supply")

    return n

def e(x):
    return escape(str(x), quote=True)

def aur(n):
    return format(Decimal(n) / Decimal(10**8), ".8f")

def card(k, v):
    return f"<section><small>{e(k)}</small><h2>{e(v)}</h2></section>"

def chain_status():
    s = rpc("/status")
    if s["node_info"]["network"] != CHAIN:
        raise ValueError("Wrong network")
    if s["sync_info"]["catching_up"]:
        raise ValueError("Gateway syncing")
    return s

def dashboard(s):
    height = int(s["sync_info"]["latest_block_height"])
    supply = supply_at(height)

    validators = rpc(
        "/validators", height=height, per_page=100
    )

    blocks = rpc(
        "/blockchain",
        minHeight=max(1, height-9),
        maxHeight=height
    )["block_metas"]

    metrics = [
        ("Latest block", height),
        ("Active validators", validators["total"]),
        ("Maximum supply", "1,000,000 AUR"),
        ("Total supply", aur(supply)+" AUR"),
        ("Supply reduction", aur(CAP-supply)+" AUR"),
        ("Gateway", "TG-001 / SYNCED")
    ]

    out = '<div class="grid">'
    out += "".join(card(k,v) for k,v in metrics)
    out += "</div>"

    out += "<h2>Active validators</h2>"
    out += "<table><tr><th>Consensus address</th><th>Voting power</th></tr>"

    for v in validators["validators"]:
        out += (
            "<tr><td>"+e(v["address"])+"</td><td>"+
            e(v["voting_power"])+"</td></tr>"
        )

    out += "</table><h2>Recent blocks</h2>"
    out += "<table><tr><th>Height</th><th>Time UTC</th><th>Transactions</th></tr>"

    for b in blocks:
        h = int(b["header"]["height"])
        out += (
            f'<tr><td><a href="?q={h}">{h}</a></td>'+
            "<td>"+e(b["header"]["time"])+"</td>"+
            "<td>"+e(b.get("num_txs",0))+"</td></tr>"
        )

    return out+"</table>"

def block_view(height, latest):
    if not 1 <= height <= latest:
        raise ValueError("Invalid block height")

    r = rpc("/block", height=height)
    b = r["block"]

    if b["header"]["chain_id"] != CHAIN:
        raise ValueError("Wrong chain")

    import hashlib

    out = "<h2>Block "+e(height)+"</h2>"
    out += card("Block hash",r["block_id"]["hash"])
    out += card("Time UTC",b["header"]["time"])
    out += "<h2>Transactions</h2>"

    txs = b["data"].get("txs") or []

    if not txs:
        return out+"<p>No transactions.</p>"

    for tx in txs:
        h = hashlib.sha256(
            base64.b64decode(tx,validate=True)
        ).hexdigest().upper()
        out += f'<p><a href="?q={h}">{h}</a></p>'

    return out

def tx_view(txid):
    r = rpc("/tx",hash="0x"+txid,prove="false")
    result = r["tx_result"]

    out = "<h2>Transaction</h2>"
    out += card("TXID",r["hash"])
    out += card("Block",r["height"])
    out += card("Execution code",result.get("code",0))
    out += card("Gas used",result.get("gas_used",""))

    out += "<h2>Transaction events</h2><pre>"
    out += e(json.dumps(result.get("events",[]),indent=2))
    out += "</pre>"

    return out

def page(content):
    return """<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>AURUM Testnet 1 Explorer</title>
<style>
body{background:#101214;color:#e6e6e6;font:15px Arial;
margin:auto;max-width:1100px;padding:24px}
h1,h2,a{color:#d6b76a}
h1{letter-spacing:3px}
small,p{line-height:1.5}
.grid{display:grid;grid-template-columns:
repeat(auto-fit,minmax(220px,1fr));gap:12px}
section,table,pre{background:#1c1f23;border:1px solid #343434;
padding:15px;margin:8px 0;overflow-wrap:anywhere}
section h2{margin:9px 0}
table{width:100%;border-collapse:collapse}
td,th{text-align:left;padding:10px;border-bottom:1px solid #343434;
overflow-wrap:anywhere}
input{background:#222;color:#fff;border:1px solid #777;
padding:12px;width:65%;max-width:600px}
button{background:#d6b76a;border:0;padding:13px;cursor:pointer}
pre{white-space:pre-wrap}
</style>
</head><body>
<h1>AURUM EXPLORER</h1>
<p>TESTNET 1 - Public Alpha - No real monetary value</p>
<p><a href="?">Dashboard</a></p>
<form method="get">
<input name="q" maxlength="64" placeholder="Block height or transaction hash">
<button>Search</button>
</form>
""" + content + """
<hr><small>Data from TG-001. Supply reduction is measured against
genesis supply. RPC snapshots are not independent cryptographic proofs.
</small></body></html>"""

def application(environ,start_response):
    status = "200 OK"

    try:
        if environ["REQUEST_METHOD"] != "GET":
            status = "405 Method Not Allowed"
            content = "<p>Method not allowed.</p>"

        elif len(environ.get("QUERY_STRING","")) > 256:
            status = "400 Bad Request"
            content = "<p>Invalid query.</p>"

        else:
            q = parse_qs(environ.get("QUERY_STRING","")).get("q",[""])[0].strip()

            if q and not (
                re.fullmatch(r"[0-9]{1,12}",q)
                or re.fullmatch(r"[0-9a-fA-F]{64}",q)
            ):
                status = "400 Bad Request"
                content = "<p>Enter a block height or transaction hash.</p>"
            else:
                s = chain_status()
                latest = int(s["sync_info"]["latest_block_height"])

                if not q:
                    content = dashboard(s)
                elif re.fullmatch(r"[0-9]{1,12}",q):
                    content = block_view(int(q),latest)
                else:
                    content = tx_view(q.upper())

    except Exception:
        status = "503 Service Unavailable"
        content = "<p>Data unavailable or record not found. Retry later.</p>"

    body = page(content).encode("utf-8")

    start_response(status,[
        ("Content-Type","text/html; charset=utf-8"),
        ("Content-Length",str(len(body))),
        ("Cache-Control","no-store"),
        ("X-Content-Type-Options","nosniff"),
        ("X-Frame-Options","DENY"),
        ("Content-Security-Policy",
         "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'")
    ])

    return [body]