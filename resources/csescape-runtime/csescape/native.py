"""Read and authenticate the local CS instance without exposing its nonce."""
import http.client
import http.cookies
import json
import os
from pathlib import Path
import socket
import stat
import subprocess
from urllib.parse import urlencode

from . import api, bundle


def owned_regular(path, private=True):
    s = path.lstat()
    if (not stat.S_ISREG(s.st_mode) or s.st_uid != os.getuid() or s.st_nlink != 1
            or (private and s.st_mode & 0o077)):
        raise ValueError(f"Unexpected owner, type or permissions for {path.name}")


def process_exists(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    return True


def process_executable(pid, cli, port=None):
    args = ["/usr/sbin/lsof", "-nP", "-a", "-p", str(pid), "-Ffn", "-d", "txt", "--", cli]
    r = subprocess.run(args, timeout=10, capture_output=True, text=True)
    if r.returncode or r.stderr or "ftxt" not in r.stdout.splitlines() or "n" + str(cli) not in r.stdout.splitlines():
        raise ValueError("Daemon is not executing the expected bundle binary")
    if port is not None:
        r = bundle.run("/usr/sbin/lsof", "-nP", "-iTCP:" + str(port), "-sTCP:LISTEN", "-Fpn")
        lines = r.stdout.decode().splitlines()
        owners = {line for line in lines if line.startswith("p")}
        names = {line for line in lines if line.startswith("n")}
        if (owners != {"p" + str(pid)} or "n127.0.0.1:" + str(port) not in names
                or names - {"n127.0.0.1:" + str(port), "n[::1]:" + str(port)}):
            raise ValueError("Native daemon listener is ambiguous or exposed")


def record(root):
    lock = root / "operon.lock"
    owned_regular(lock, private=False)
    value = json.loads(lock.read_bytes())
    for key in ("pid", "port"):
        if type(value.get(key)) is not int or value[key] < 2:
            raise ValueError(f"Invalid daemon {key}")
    if (value["port"] > 65535 or not isinstance(value.get("started_at"), str)
            or not value["started_at"] or value.get("require_token") is not True
            or value.get("sock") != str(root / "daemon.sock")):
        raise ValueError("Unsupported native daemon lock, socket or session mode")
    return value


def status(root, app, idle=False):
    lock = record(root)
    process_executable(lock["pid"], app / bundle.CLI, lock["port"])
    conn, res = api.request(f'http://127.0.0.1:{lock["port"]}', "GET", "/daemon/status", timeout=3)
    try:
        if res.status != 200:
            raise ValueError("Native daemon status unavailable")
        live = api.read_json(res)
    finally:
        conn.close()
    if (any(live.get(k) != lock[k] for k in ("pid", "port", "started_at"))
            or live.get("data_dir") != str(root) or live.get("boot") != "serving"):
        raise ValueError("Native daemon identity or startup state mismatch")
    for key in ("active_frames", "active_conversations"):
        value = live.get(key)
        if type(value) is not int or value < 0 or (idle and value != 0):
            raise ValueError("Native work is active or its idle state is unknown")
    return lock, live


class Session:
    def __init__(self, root, lock):
        addr = root / "daemon.sock"
        st = addr.lstat()
        if not stat.S_ISSOCK(st.st_mode) or st.st_uid != os.getuid() or st.st_mode & 0o077:
            raise ValueError("Unexpected native socket owner, type or permissions")
        if record(root) != lock:
            raise ValueError("Daemon lock changed during session setup")

        class Unix(http.client.HTTPConnection):
            def connect(self):
                self.sock = socket.socket(socket.AF_UNIX)
                self.sock.settimeout(4)
                self.sock.connect(str(addr))

        conn = Unix("localhost")
        try:
            conn.request("POST", "/nonce", b"")
            res = conn.getresponse()
            if res.status != 200:
                raise ValueError("Native nonce request failed")
            nonce = api.read_json(res)
        finally:
            conn.close()
        host = nonce.get("url_host", "localhost")
        self.port = lock["port"]
        if host not in ("localhost", "127.0.0.1", "::1", "[::1]") or nonce["port"] != self.port:
            raise ValueError("Native nonce origin mismatch")
        if not isinstance(nonce.get("nonce"), str) or not nonce["nonce"]:
            raise ValueError("Missing native nonce")
        self.host = f'{("[::1]" if host == "::1" else host)}:{self.port}'
        self.origin = "http://" + self.host
        self.cookies = http.cookies.SimpleCookie()
        code, _, _ = self.raw("POST", "/api/auth/nonce", urlencode({"nonce": nonce["nonce"], "dest": "/"}),
                              {"Content-Type": "application/x-www-form-urlencoded", "Accept": "text/html"})
        if code not in (200, 302, 303) or self.raw("GET", "/")[0] != 200 or "operon_csrf" not in self.cookies:
            raise ValueError("Native nonce exchange failed")

    def raw(self, method, path, body=None, headers=None):
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=15)
        request_headers = {"Host": self.host, "Origin": self.origin,
                           "Cookie": "; ".join(c.OutputString(attrs=[]) for c in self.cookies.values())}
        if "operon_csrf" in self.cookies:
            request_headers["x-operon-csrf"] = self.cookies["operon_csrf"].value
        request_headers.update(headers or {})
        try:
            conn.request(method, path, body, request_headers)
            res = conn.getresponse()
            for k, v in res.getheaders():
                if k.lower() == "set-cookie":
                    self.cookies.load(v)
            data = res.read(api.MAX_BODY + 1)
            if len(data) > api.MAX_BODY:
                raise ValueError("Oversize native response")
            return res.status, data, res.getheader("Content-Type", "")
        finally:
            conn.close()

    def json(self, method, path, body=None):
        code, data, _ = self.raw(method, path, json.dumps(body) if body is not None else None,
                                 {"Content-Type": "application/json", "Accept": "application/json"})
        if code not in (200, 201, 202):
            raise ValueError(f"{method} {path} returned native HTTP {code}")
        return json.loads(data)
