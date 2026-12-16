"""Start the built payload with a blank, disposable home and native desktop."""
from contextlib import contextmanager
import json
import os
import secrets
import sys
from pathlib import Path
import socket
import subprocess
import tempfile
import time
from urllib.parse import parse_qs, urlsplit

from . import bundle, native


def wait_for(action, seconds, description):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            result = action()
            if result:
                return result
        except (OSError, ValueError, RuntimeError):
            pass
        time.sleep(0.3)
    raise RuntimeError(f"Timed out waiting for {description}")


def available_ports():
    for _ in range(30):
        with socket.socket() as app, socket.socket() as preview:
            app.bind(("127.0.0.1", 0))
            port = app.getsockname()[1]
            if port in (7999, 8000, 8001, 65535):
                continue
            try:
                preview.bind(("127.0.0.1", port + 1))
            except OSError:
                continue
            return port, port + 1
    raise RuntimeError("Could not reserve an isolated app and preview port pair")


def environment(home):
    return {
        "HOME": str(home), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
        "USER": str(os.getuid()), "TMPDIR": str(home / "tmp"),
        "OPERON_DISABLE_TELEMETRY": "1", "OPERON_DISABLE_NONESSENTIAL_TRAFFIC": "1",
        "OPERON_DISABLE_WIRE_LIVENESS": "1", "NO_COLOR": "1",
        "XDG_CONFIG_HOME": str(home / "config"), "XDG_CACHE_HOME": str(home / "cache"),
        "XDG_DATA_HOME": str(home / "share"),
    }


def unauthorized(port, path, expected, headers=None):
    from http.client import HTTPConnection
    conn = HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request("GET", path, headers=headers or {})
        res = conn.getresponse()
        res.read()
        if res.status != expected:
            raise ValueError(f"Native {path} protection returned HTTP {res.status}; expected {expected}")
    finally:
        conn.close()


def check_cli_link(app, home, env, lock, session):
    result = subprocess.run([app / bundle.CLI, "url"], env=env, cwd=home,
                            capture_output=True, text=True, timeout=8)
    if result.returncode:
        raise ValueError("Isolated daemon could not issue a workspace link")
    url = urlsplit(result.stdout.strip())
    query = parse_qs(url.query, keep_blank_values=True, strict_parsing=True)
    if (url.scheme != "http" or url.hostname not in ("localhost", "127.0.0.1", "::1")
            or url.username is not None or url.port != lock["port"] or url.path not in ("", "/")
            or url.fragment or set(query) != {"nonce"} or len(query["nonce"]) != 1 or not query["nonce"][0]):
        raise ValueError("Isolated daemon issued an invalid workspace link")
    code, body, _ = session.raw("GET", "/?" + url.query, headers={"Cookie": "", "Host": url.netloc})
    if code != 200 or b"/api/auth/nonce" not in body:
        raise ValueError("Native workspace link did not serve the local session form")


def web_assets(app, session):
    root = app / bundle.RES / "local-web-dist"
    for stem, markers in (
        ("ProjectSettings", (b"Local API settings", b'children:"Settings"')),
        ("ControlPanelModal", (b"Models are supplied by your local API.",)),
        ("CapabilitiesPage", (b"servingStale", b"Showing cached Claude directory connectors",
                              b"local-connector-directory-note")),
    ):
        candidate, = (root / "assets").glob(f"{stem}-*-cs-local-*.js")
        code, body, _ = session.raw("GET", "/" + candidate.relative_to(root).as_posix())
        if code != 200 or not all(marker in body for marker in markers):
            raise ValueError(f"Native web asset did not serve its local-mode UI: {stem}")

def conversation(session, model, home, strict_model=False):
    audit = home / "accepted-models.jsonl"
    completed_before = audit.stat().st_size if audit.exists() else 0
    project = session.json("POST", "/api/projects", {"name": "CS Escape smoke", "find_or_create": True})
    frame = session.json("POST", "/api/frames", {"project_id": project["project_id"]})["root_frame_id"]
    route = "/api/frames/" + frame
    marker = "CS_ESCAPE_SMOKE_OK_" + secrets.token_hex(8)
    session.json("POST", route + "/message", {
        "input_data": {"request": f"Reply with exactly {marker}. Do not call any tools."},
    })

    def read():
        current = session.json("GET", route)
        return current if current.get("status") in ("completed", "failed", "awaiting_user_response",
                                                   "awaiting_plan_approval", "cancelled") else None

    state = wait_for(read, 90, "synthetic native conversation")
    accepted = []
    if audit.exists():
        with audit.open("rb") as file:
            file.seek(completed_before)
            accepted = [json.loads(line) for line in file]
    marker_seen = marker in str(state.get("output_data", {}).get("response", ""))
    correct_models = set(accepted) == {model} if strict_model else model in accepted
    if state.get("status") != "completed" or not correct_models or not marker_seen:
        raise ValueError(f"Synthetic conversation status={state.get('status')}, API models={accepted}, expected_text={marker_seen}")


@contextmanager
def preserved_smoke_dir():
    # A failed native run must keep its private evidence and isolated bundle.
    # The operator decides when to remove even a successful smoke directory.
    yield tempfile.mkdtemp(dir="/private/tmp", prefix="cse-")


def phase(folder, name):
    # Only known stage labels are stored; no account, request, or log content.
    if name not in ("prepared", "daemon", "settings", "web", "desktop", "conversation",
                    "shutdown", "restart", "complete"):
        raise ValueError("Unknown smoke stage")
    (folder / "smoke-stage.txt").write_text(name + "\n")


def run(candidate, model, *, desktop=True):
    settings = json.loads((candidate / bundle.INSTANCE).read_text())
    manager = "managerHome" in settings
    checks = {}
    isolated = manager or "isolatedHome" in settings
    if desktop:
        from . import standalone_desktop

        if manager:
            raise ValueError("Manager runtime requires daemon-only smoke")
    with preserved_smoke_dir() as temp:
        folder = Path(temp)
        print(f"CS Escape smoke evidence: {folder}", file=sys.stderr, flush=True)
        phase(folder, "prepared")
        home = folder / "home"
        home.mkdir(mode=0o700)
        (home / ".cs-escape-smoke").write_text("fresh\n")
        (home / "tmp").mkdir()
        root = home / ".claude-science"
        root.mkdir()
        port, sandbox = available_ports()
        (root / "config.toml").write_text(
            f'host = "127.0.0.1"\nport = {port}\n[conda]\nauto_install = false\n')
        app = folder / (bundle.WORKSPACE_NAME if manager else bundle.APP_NAME)
        if desktop:
            standalone_desktop.isolated_copy(candidate, app, home)
        else:
            bundle.isolated_copy(candidate, app, home)
        env = environment(home)

        def start_isolated():
            ports = ["--host", "127.0.0.1", "--port", "0", "--sandbox-port", "0"] if manager else ["--sandbox-port", str(sandbox)]
            result = subprocess.run([app / bundle.CLI, "serve", "--no-browser", "--detached", *ports],
                                    env=env, cwd=home, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=45)
            if result.returncode:
                raise RuntimeError(f"Isolated native daemon failed to start ({result.returncode})")
            lock, _ = wait_for(lambda: native.status(root, app), 15, "isolated native daemon")
            if not manager and (lock["port"] != port or lock["sandbox_port"] != sandbox):
                raise ValueError("Isolated daemon or preview used an unexpected port")
            if manager:
                result = subprocess.run([app / bundle.CLI, "status"], env=env, cwd=home,
                                        capture_output=True, timeout=8, check=True)
                status = json.loads(result.stdout)
                if status.get("running") is not True or status.get("port") != lock["port"]:
                    raise ValueError("CLI status did not identify the isolated daemon")
            return lock

        def stop(lock):
            native.status(root, app, idle=True)
            if manager:
                result = subprocess.run([app / bundle.CLI, "stop"], env=env, cwd=home,
                                        capture_output=True, timeout=30)
                if result.returncode:
                    raise ValueError("Isolated CLI could not stop its own daemon")
            else:
                session = native.Session(root, lock)
                if session.raw("POST", "/daemon/shutdown", b"", {"x-release-generation": lock["started_at"]})[0] != 200:
                    raise ValueError("Isolated native daemon refused graceful shutdown")
            wait_for(lambda: not native.process_exists(lock["pid"]), 15, "native shutdown")

        lock = None
        try:
            phase(folder, "daemon")
            lock = start_isolated()
            phase(folder, "settings")
            unauthorized(lock["port"], "/api/models", 401)
            unauthorized(lock["port"], "/api/models", 403, {"Host": "invalid.local"})
            session = native.Session(root, lock)
            if session.raw("PUT", "/api/models/selection", json.dumps({"model": model}),
                           {"Origin": "http://invalid.local", "Content-Type": "application/json"})[0] != 403:
                raise ValueError("Native credentialed Origin guard failed")
            auth = session.json("GET", "/api/auth/status")
            models = session.json("GET", "/api/models")
            if (auth.get("api_mode") is not True or auth.get("authenticated") is not False
                    or models.get("default_model_id") != model
                    or model not in [item["id"] for item in models["models"]["anthropic"]]):
                raise ValueError("Native Settings did not confirm local model and account status")
            if session.raw("PUT", "/api/models/selection", json.dumps({"model": "invalid-cse-probe"}),
                           {"Content-Type": "application/json"})[0] != 400:
                raise ValueError("Native Settings accepted an invalid model")
            saved = session.json("PUT", "/api/models/selection", {"model": model, "effort": "low"})
            if saved.get("default_model_id") != model or saved.get("default_effort") != "low":
                raise ValueError("Native Settings did not save the model selection")
            if manager:
                check_cli_link(app, home, env, lock, session)
            phase(folder, "web")
            web_assets(app, session)
            if desktop:
                phase(folder, "desktop")
                standalone_desktop.smoke_test(app, home, lock, folder, env)
            if not manager:
                phase(folder, "conversation")
                conversation(session, model, home, strict_model=isolated)
                checks["native_chat"] = "passed"
            phase(folder, "shutdown")
            stop(lock)
            old = lock
            phase(folder, "restart")
            lock = standalone_desktop.smoke_test(app, home, None, folder, env) if desktop else start_isolated()
            if lock["pid"] == old["pid"] or lock["started_at"] == old["started_at"]:
                raise ValueError("Native daemon generation did not change on restart")
            if not manager and (lock["port"] != port or lock["sandbox_port"] != sandbox):
                raise ValueError("Standalone daemon or preview changed ports on restart")
            restarted = native.Session(root, lock).json("GET", "/api/models")
            if restarted["default_model_id"] != model or restarted.get("default_effort") != "low":
                raise ValueError("Native model selection did not survive restart")
            stop(lock)
            lock = None
            phase(folder, "complete")
        finally:
            if (root / "operon.lock").exists():
                # Recovery is limited to an executable inside this disposable bundle.
                lock = native.record(root)
            if lock and native.process_exists(lock["pid"]):
                native.process_executable(lock["pid"], app / bundle.CLI)
                try:
                    stop(lock)
                except (OSError, RuntimeError, ValueError):
                    os.kill(lock["pid"], 15)
                    wait_for(lambda: not native.process_exists(lock["pid"]), 10, "isolated process cleanup")
    checks.update(native_session="passed", native_settings="passed", native_web_assets="passed")
    if desktop:
        checks.update(native_desktop_nonce="passed", native_cold_desktop_restart="passed")
    else:
        checks["native_cold_daemon_restart"] = "passed"
    return checks
