"""Credential-free Anthropic Messages probes against a literal loopback."""
import http.client
import json
import re
import time
from urllib.parse import urlsplit

MODEL_ID = re.compile(r"[!-~]{1,256}", re.ASCII)
MAX_BODY = 2 * 1024 * 1024
# A thinking block can consume the output budget before the first tool block.
PROBE_MAX_TOKENS = 1024


class ProbeError(ValueError):
    def __init__(self, code, message, http_status=None):
        super().__init__(message)
        self.code = code
        self.http_status = http_status


def normalize_base(value):
    if not value or value != value.strip() or any(c.isspace() for c in value) or any(c in value for c in "%\\?#"):
        raise ValueError("Use an HTTP loopback address without credentials, a query or a fragment")
    if "://" not in value:
        value = "http://" + value
    parsed = urlsplit(value)
    if (parsed.scheme != "http" or parsed.hostname not in ("localhost", "127.0.0.1", "::1")
            or parsed.username is not None or parsed.password is not None
            or parsed.path not in ("", "/", "/v1", "/v1/")):
        raise ValueError("Use HTTP localhost, 127.0.0.1 or [::1], optionally ending in /v1")
    if not re.fullmatch(r"(?:localhost|127\.0\.0\.1|\[::1\])(?::[0-9]{1,5})?", parsed.netloc, re.I):
        raise ValueError("Invalid loopback authority")
    port = parsed.port
    if port == 0 or parsed.netloc.endswith(":"):
        raise ValueError("Invalid API port")
    host = "[::1]" if parsed.hostname == "::1" else "127.0.0.1"
    return "http://" + host + (f":{port}" if port not in (None, 80) else "")


def request(base, method, route, body=None, accept="application/json", timeout=25):
    url = urlsplit(base)
    conn = http.client.HTTPConnection(url.hostname, url.port or 80, timeout=timeout)
    try:
        headers = {"anthropic-version": "2023-06-01", "Accept": accept}
        if body is not None:
            headers["Content-Type"] = "application/json"
        conn.request(method, route, json.dumps(body).encode() if body is not None else None, headers)
        return conn, conn.getresponse()
    except BaseException:
        conn.close()
        raise


def read_json(response):
    data = response.read(MAX_BODY + 1)
    if len(data) > MAX_BODY:
        raise ValueError("Oversize API response")
    return json.loads(data)


def catalog(base):
    conn, res = request(base, "GET", "/v1/models?limit=100", timeout=8)
    try:
        if res.status != 200:
            raise ProbeError("http", f"GET /v1/models returned HTTP {res.status}", res.status)
        body = read_json(res)
    finally:
        conn.close()
    rows = body.get("data") if isinstance(body, dict) else None
    if not isinstance(rows, list) or not rows or body.get("has_more") is True:
        raise ValueError("Expected a complete, nonempty Anthropic model catalog")
    ids = [row.get("id") if isinstance(row, dict) else None for row in rows]
    if any(not isinstance(i, str) or not MODEL_ID.fullmatch(i) for i in ids) or len(set(ids)) != len(ids):
        raise ValueError("Catalog contains invalid or duplicate model IDs")
    return ids


def select_model(ids, requested):
    if requested in ids:
        return requested
    if requested is None and len(ids) == 1:
        return ids[0]
    raise ValueError("Specify an exact model ID from check --api-base; no model was selected")


def events(response):
    if response.status != 200:
        raise ProbeError("http", f"POST /v1/messages returned HTTP {response.status}", response.status)
    if response.getheader("Content-Type", "").split(";")[0].strip().lower() != "text/event-stream":
        raise ProbeError("not_sse", "Messages stream did not return text/event-stream")
    size = 0
    data = []
    deadline = time.monotonic() + 45
    while True:
        if time.monotonic() > deadline:
            raise TimeoutError("Messages stream did not complete in time")
        line = response.readline(MAX_BODY + 1)
        size += len(line)
        if size > MAX_BODY:
            raise ValueError("Oversize Messages stream")
        if not line:
            break
        line = line.rstrip(b"\r\n")
        if line.startswith(b"data:"):
            data.append(line[5:].lstrip())
        elif not line and data:
            payload = json.loads(b"\n".join(data))
            data.clear()
            if not isinstance(payload, dict) or not isinstance(payload.get("type"), str):
                raise ValueError("Invalid Messages stream event")
            if payload.get("type") == "error":
                raise ProbeError("stream_error", "Messages stream returned an error event")
            yield payload
            if payload.get("type") == "message_stop":
                return
    raise ProbeError("incomplete_stream", "Messages stream ended before message_stop")


def message(base, model, messages, tools=None):
    body = {"model": model, "max_tokens": PROBE_MAX_TOKENS, "stream": True, "messages": messages}
    if tools:
        body.update(tools=tools, tool_choice={"type": "tool", "name": tools[0]["name"]})
    conn, res = request(base, "POST", "/v1/messages", body, "text/event-stream")
    try:
        received = list(events(res))
        first = next((event for event in received if event["type"] != "ping"), {})
        metadata = first.get("message")
        accepted = metadata.get("model") if isinstance(metadata, dict) else None
        if (first.get("type") != "message_start" or not isinstance(accepted, str)
                or not MODEL_ID.fullmatch(accepted)):
            raise ValueError("Messages stream did not identify its model")
        stop = next((event["delta"]["stop_reason"] for event in reversed(received)
                     if event["type"] == "message_delta" and isinstance(event.get("delta"), dict)
                     and event["delta"].get("stop_reason") is not None), None)
        if stop == "max_tokens":
            raise ProbeError("tool_limit" if tools else "reply_limit",
                             f"Messages probe exhausted its {PROBE_MAX_TOKENS}-token output budget")
        if stop == "refusal":
            raise ProbeError("refusal", "Model declined the synthetic Messages probe")
        if tools and stop != "tool_use":
            raise ProbeError("tool_choice_ignored", "Model did not honor the requested synthetic tool call")
        if not tools and stop not in ("end_turn", "stop_sequence"):
            raise ProbeError("reply", "Tool result did not produce a completed reply")
        return received
    finally:
        conn.close()


def probe(base, model):
    tool_name = "cs_escape_probe"
    user = {"role": "user", "content": "Call cs_escape_probe with the value 'ping'. Then reply OK after receiving the result."}
    tool = {"name": tool_name, "description": "Return a synthetic protocol test value",
            "input_schema": {"type": "object", "properties": {"value": {"type": "string"}},
                             "required": ["value"]}}
    stream = message(base, model, [user], [tool])
    blocks = {}
    completed = set()
    for event in stream:
        kind = event.get("type")
        index = event.get("index")
        if kind == "content_block_start":
            block = event["content_block"]
            if block.get("type") == "tool_use":
                blocks[index] = (block, [])
        elif kind == "content_block_delta" and index in blocks:
            delta = event["delta"]
            if delta.get("type") == "input_json_delta":
                blocks[index][1].append(delta["partial_json"])
        elif kind == "content_block_stop":
            completed.add(index)
    if len(blocks) != 1 or not set(blocks) <= completed:
        raise ProbeError("tool_block_missing", "Messages stream did not complete one requested tool block")
    block, fragments = next(iter(blocks.values()))
    inputs = json.loads("".join(fragments)) if fragments else block.get("input")
    if (block.get("name") != tool_name or not isinstance(block.get("id"), str) or not block["id"]
            or not isinstance(inputs, dict) or inputs.get("value") != "ping"):
        raise ProbeError("tool_input", "Messages stream did not return the expected tool input")
    use = {"type": "tool_use", "id": block["id"], "name": tool_name, "input": inputs}
    result = {"type": "tool_result", "tool_use_id": block["id"], "content": "ping"}
    followup = message(base, model, [user, {"role": "assistant", "content": [use]},
                                     {"role": "user", "content": [result]}])
    if not any(event.get("type") == "content_block_delta"
               and event.get("delta", {}).get("type") == "text_delta"
               and event["delta"].get("text") for event in followup):
        raise ProbeError("reply", "Tool result did not produce streaming text")
    server_models = sorted({event["message"]["model"] for event in stream + followup
                            if event["type"] == "message_start"})
    return {"model": model, "server_model_ids": server_models, "stream": "passed", "tool_round_trip": "passed"}
