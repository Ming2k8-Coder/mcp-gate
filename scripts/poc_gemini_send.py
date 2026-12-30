#!/usr/bin/env python3
"""Standalone PoC for Gemini Web's executeGraphqlStream (WebChannel VER=8).

Supports both:
- Spawning a brand-new TASK/Agent conversation (omit --conv-id, pass --mcp-tool-name)
- Sending a follow-up prompt preserving full history & agent state (pass --conv-id)

Flow:
1. POST handshake (Authorization: SAPISIDHASH, optional X-Goog-Api-Key / X-Server-Token)
2. GET  xmlhttp stream reader (parses THOUGHT, TOOL_CALL, quota, text)
3. POST ofs=0 sessionStart (isAgentChat=true, userSelectedFeatureMode=FEATURE_MODE_REMY)
4. POST ofs=1 start (graphqlSubscriptionChatTransportSubscription)
5. POST ofs=2 disconnect

Zero external deps (Python 3 stdlib). Never prints cookies, hashes, or tokens.
"""

import argparse
import hashlib
import json
import os
import random
import re
import stat
import string
import sys
import threading
import time
import urllib.parse
import urllib.request
import uuid

ALLOWED_DOMAINS = {".google.com", "google.com", "gemini.google.com"}
DOMAIN_PRIORITY = {"gemini.google.com": 3, "google.com": 2, ".google.com": 1}
ORIGIN = "https://gemini.google.com"
WC_BASE = "https://geminiweb-pa.clients6.google.com/v1/executeGraphqlStream"
PERSISTED_QUERY_ID = "2/WlDwdNFhy/DgMRKj1eT1RjHBBNKQqOyl7NHSLhXlbuU="
UA = "Mozilla/5.0"


def load_cookies(path: str) -> tuple[str, dict[str, str]]:
    path = os.path.expanduser(path)
    st = os.stat(path)
    if st.st_mode & stat.S_IROTH:
        sys.exit(f"ERROR: cookie file {path} is world-readable; run chmod 600")
    with open(path, "r", encoding="utf-8") as f:
        data = json.load(f)
    best: dict[str, tuple[int, str]] = {}
    for c in data:
        if not isinstance(c, dict):
            continue
        domain = str(c.get("domain", "")).strip().lower()
        name = str(c.get("name", "")).strip()
        value = str(c.get("value", ""))
        if not name or domain not in ALLOWED_DOMAINS:
            continue
        prio = DOMAIN_PRIORITY[domain]
        prev = best.get(name)
        if prev is None or prio > prev[0]:
            best[name] = (prio, value)
    if not best:
        sys.exit("ERROR: no matching .google.com / gemini.google.com cookies found")
    flat = {k: v for k, (_, v) in best.items()}
    return "; ".join(f"{k}={v}" for k, v in sorted(flat.items())), flat


def sapisidhash(sapisid: str, origin: str = ORIGIN) -> str:
    ts = int(time.time())
    digest = hashlib.sha1(f"{ts} {sapisid} {origin}".encode("utf-8")).hexdigest()
    return f"SAPISIDHASH {ts}_{digest}"


def rand_zx(n: int = 12) -> str:
    return "".join(random.choices(string.ascii_lowercase + string.digits, k=n))


def extract_events(raw: str) -> dict:
    thoughts, tool_calls, quota_hits, texts = [], [], [], []

    def walk(obj):
        if isinstance(obj, dict):
            for k, v in obj.items():
                lk = k.lower()
                if lk in ("thought", "thoughttext", "reasoning") and isinstance(v, str) and v.strip():
                    thoughts.append(v.strip())
                elif lk in ("toolcall", "functioncall", "toolname") and v:
                    tool_calls.append(str(v)[:200])
                elif lk in ("quota", "quotastatus", "refilltime", "remainingpercent") and v:
                    quota_hits.append(f"{k}={v}")
                elif lk == "text" and isinstance(v, str) and v.strip():
                    texts.append(v.strip())
                else:
                    walk(v)
        elif isinstance(obj, list):
            for item in obj:
                walk(item)

    for line in raw.splitlines():
        s = line.strip()
        if not (s.startswith("[") or s.startswith("{")):
            continue
        try:
            walk(json.loads(s))
        except json.JSONDecodeError:
            pass

    return {
        "thoughts": list(dict.fromkeys(thoughts)),
        "tool_calls": list(dict.fromkeys(tool_calls)),
        "quota": list(dict.fromkeys(quota_hits)),
        "texts": texts,
    }


def build_request_template(args, cid: str, turn_id: str, query_text: str) -> dict:
    tpl = {
        "interfaceLocale": {"languageCode": "vi"},
        "enableTokenStreaming": True,
        "disableQuiz": False,
        "requestedModeId": args.mode_id,
        "requestedModeCategory": args.mode_category,
        "requestedThinkingLevel": "THINKING_LEVEL_STANDARD",
        "smartModelSelectionEnabled": True,
        "memoryOptions": {"retrievalMode": "RETRIEVAL_MODE_ENABLED"},
        "isPersonalContextDisabled": False,
        "query": {"text": query_text, "isZeroStatePrompt": False},
        "isAgentChat": not args.plain_chat,
        "clientTurnId": turn_id,
    }
    if not args.plain_chat:
        tpl["userSelectedFeatureMode"] = "FEATURE_MODE_REMY"
    if args.mcp_tool_name.strip():
        tpl["toolMentions"] = [{
            "toolName": args.mcp_tool_name.strip(),
            "isBotMention": False,
            "appName": args.mcp_app_name.strip() or "MCP Gate",
        }]
    if cid:
        cont = {"conversationId": cid}
        if args.fp_history_version:
            cont["fpHistoryVersion"] = args.fp_history_version
        tpl["conversationContinuationIdentifiers"] = cont
    else:
        tpl["identifiers"] = {}
    return tpl


def post_wc(base_headers: dict, qs: dict, form: dict, timeout: int = 20) -> tuple[int, str, object]:
    url = f"{WC_BASE}?{urllib.parse.urlencode(qs)}"
    body = urllib.parse.urlencode(form).encode("utf-8")
    req = urllib.request.Request(
        url, data=body,
        headers={**base_headers, "Content-Type": "application/x-www-form-urlencoded;charset=UTF-8"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return resp.status, resp.read(1 << 20).decode("utf-8", errors="replace"), resp.headers


def main() -> None:
    p = argparse.ArgumentParser(description="Gemini Web executeGraphqlStream TASK/Agent PoC")
    p.add_argument("--cookie-file", default=os.environ.get("COOKIE_FILE", "~/.config/swarm-gate/gemini/cookies/default.json"))
    p.add_argument("--conv-id", default=os.environ.get("CONV_ID", ""))
    p.add_argument("--fp-history-version", default=os.environ.get("FP_HISTORY_VERSION", ""))
    p.add_argument("--mode-id", default="56fdd199312815e2")  # Helium
    p.add_argument("--mode-category", default="MODE_CATEGORY_FAST")
    p.add_argument("--mcp-tool-name", default=os.environ.get("MCP_TOOL_NAME", ""))
    p.add_argument("--mcp-app-name", default=os.environ.get("MCP_APP_NAME", "MCP Gate"))
    p.add_argument("--plain-chat", action="store_true", help="Disable FEATURE_MODE_REMY / isAgentChat")
    p.add_argument("--prompt", default=os.environ.get("PROMPT", "PoC ping via executeGraphqlStream"))
    p.add_argument("--stream-wait", type=int, default=10)
    args = p.parse_args()

    cookie_header, flat = load_cookies(args.cookie_file)
    sapi = flat.get("SAPISID") or flat.get("__Secure-3PAPISID") or ""
    if not sapi:
        sys.exit("ERROR: SAPISID cookie missing")

    auth_hdr = sapisidhash(sapi)
    rid = random.randint(10000, 99999)
    base_headers = {
        "Cookie": cookie_header,
        "Origin": ORIGIN,
        "Referer": ORIGIN + "/",
        "User-Agent": UA,
    }

    # 1. Handshake POST
    hdr_lines = [f"Authorization:{auth_hdr}", "X-Goog-AuthUser:0"]
    if api_key := os.environ.get("GEMINI_WEB_API_KEY", "").strip():
        hdr_lines.append(f"X-Goog-Api-Key:{api_key}")
    if srv_tok := os.environ.get("GEMINI_WEB_SERVER_TOKEN", "").strip():
        hdr_lines.append(f"X-Server-Token:{srv_tok}")

    status, raw, hdrs = post_wc(
        base_headers,
        {"VER": "8", "RID": str(rid), "CVER": "22", "X-HTTP-Session-Id": "gsessionid", "zx": rand_zx(), "t": "1"},
        {"headers": "\r\n".join(hdr_lines) + "\r\n"},
    )
    gsid = hdrs.get("X-HTTP-Session-Id", "")
    sid_m = re.search(r'"c","([^"]+)"', raw)
    sid = sid_m.group(1) if sid_m else ""
    print(f"HANDSHAKE -> HTTP {status} has_gsessionid={bool(gsid)} has_sid={bool(sid)}")
    if not gsid or not sid:
        return

    # 2. Start background GET xmlhttp stream reader
    stream_buf: list[str] = []
    stream_info = {"code": 0, "err": ""}

    def read_stream():
        surl = f"{WC_BASE}?" + urllib.parse.urlencode({
            "gsessionid": gsid, "VER": "8", "RID": "rpc", "SID": sid,
            "AID": "0", "CI": "0", "TYPE": "xmlhttp", "zx": rand_zx(), "t": "1",
        })
        sreq = urllib.request.Request(surl, headers=base_headers, method="GET")
        try:
            with urllib.request.urlopen(sreq, timeout=args.stream_wait + 4) as sresp:
                stream_info["code"] = sresp.status
                deadline = time.time() + args.stream_wait
                while time.time() < deadline:
                    chunk = sresp.read1(1024) if hasattr(sresp, "read1") else sresp.read(1024)
                    if not chunk:
                        break
                    stream_buf.append(chunk.decode("utf-8", errors="replace"))
        except Exception as exc:
            stream_info["err"] = str(exc)[:180]

    t = threading.Thread(target=read_stream, daemon=True)
    t.start()
    time.sleep(0.3)

    cid = args.conv_id.strip()
    if cid and not cid.startswith("c_"):
        cid = "c_" + cid
    turn_id = "client:chat:" + json.dumps([f"document-{uuid.uuid4()}", "attempt", str(uuid.uuid4()), "1"], separators=(",", ":"))

    # 3. POST ofs=0 sessionStart
    session_start = {
        "sessionRequest": {
            "initialRequest": {
                "clientSessionTimeUsec": "0",
                "clientMetadata": {"locale": "vi", "requestSource": 1, "modeId": args.mode_id, "turnId": turn_id},
                "sessionStart": {
                    "bard": {
                        "requestTemplate": build_request_template(args, cid, turn_id, ""),
                        "interactionMode": "BARD_INTERACTION_MODE_CLASSIC",
                    }
                },
            }
        }
    }
    st0, ack0, _ = post_wc(
        base_headers,
        {"VER": "8", "gsessionid": gsid, "SID": sid, "RID": str(rid + 1), "AID": "0", "zx": rand_zx(), "t": "1"},
        {"count": "1", "ofs": "0", "req0___data__": json.dumps(session_start, ensure_ascii=False)},
    )
    print(f"SESSION_START (ofs=0) -> HTTP {st0} ack={ack0.strip()}")

    # 4. POST ofs=1 start (graphqlSubscriptionChatTransportSubscription)
    variables = {
        "input": {
            "request": build_request_template(args, cid, turn_id, args.prompt),
            "clientTurnId": turn_id,
        },
        "isAgentDirectMessage": False,
        "includeClientMutatingOps": False,
        "includeTurnDebugInfo": False,
        "includeDebugResponseProtos": False,
    }
    start_frame = {
        "start": {
            "subscriptionId": "1",
            "persistedQueryId": PERSISTED_QUERY_ID,
            "operationName": "graphqlSubscriptionChatTransportSubscription",
            "variablesJson": json.dumps(variables, ensure_ascii=False),
        }
    }
    st1, ack1, _ = post_wc(
        base_headers,
        {"VER": "8", "gsessionid": gsid, "SID": sid, "RID": str(rid + 2), "AID": "1", "zx": rand_zx(), "t": "1"},
        {"count": "1", "ofs": "1", "req0___data__": json.dumps(start_frame, ensure_ascii=False)},
    )
    print(f"START_PROMPT (ofs=1) -> HTTP {st1} ack={ack1.strip()}")

    t.join(timeout=args.stream_wait + 2)
    full = "".join(stream_buf)
    print(f"STREAM -> HTTP {stream_info['code']} bytes={len(full)} err={stream_info['err'] or 'none'}")

    ev = extract_events(full)
    print(f"PARSED -> thoughts={len(ev['thoughts'])} tool_calls={len(ev['tool_calls'])} quota={len(ev['quota'])} text_chunks={len(ev['texts'])}")
    if ev["thoughts"]:
        print("THOUGHTS:", ev["thoughts"][:3])
    if ev["tool_calls"]:
        print("TOOL_CALLS:", ev["tool_calls"][:3])
    if ev["quota"]:
        print("QUOTA:", ev["quota"][:5])
    if ev["texts"]:
        print("TEXT:", " ".join(ev["texts"])[:600])
    elif full:
        print("RAW_STREAM_PREVIEW:", full[:2000])

    # 5. Clean disconnect
    try:
        post_wc(
            base_headers,
            {"VER": "8", "gsessionid": gsid, "SID": sid, "RID": str(rid + 3), "AID": "2", "zx": rand_zx(), "t": "1"},
            {"count": "1", "ofs": "2", "req0___data__": json.dumps({"sessionRequest": {"disconnect": {"reason": "USER_INITIATED_DISCONNECT"}}})},
            timeout=5,
        )
    except Exception:
        pass


if __name__ == "__main__":
    main()
