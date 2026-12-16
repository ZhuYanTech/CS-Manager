"""Plan, attest and publish both GUI modes at the installed bundle path."""
from contextlib import contextmanager
from dataclasses import dataclass
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import socket
import stat
import subprocess
import tempfile

from . import api, bundle, keeper, maintenance as fs, native, smoke
from .gui import FAILURES, GuiError, endpoint, model_test

LEGACY_CONFIG = "430393175710e64672cea3868cb8c4b0e893bc9e365af563564683738b1030cd"
LEGACY_DEFAULT = "remote-magpie/group/free"
CONFIG = "config.toml"


@dataclass(frozen=True)
class Mode:
    name: str
    identity: dict
    base: str = None
    default: str = None
    legacy: bool = False


def profile(app, identity):
    path = app / bundle.INSTANCE
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 16384:
        raise ValueError("Missing signed Escape profile")
    row = json.loads(path.read_bytes())
    if (row.get("schema") != 1 or "smokeHome" in row or row.get("cliSHA256") != identity["cli"]
            or api.normalize_base(row["baseURL"]) != row["baseURL"]):
        raise ValueError("Invalid signed Escape profile")
    model = row.get("model")
    if model is not None and (not isinstance(model, str) or not api.MODEL_ID.fullmatch(model)):
        raise ValueError("Invalid signed model")
    return row["baseURL"], model


def topology(raw):
    """Read supported top-level network scalars without depending on Python 3.11."""
    after_table = False
    seen = {}
    for line in (raw or b"").decode().splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        if '"""' in line or "'''" in line:
            raise GuiError("config_ambiguous", "Multiline configuration requires a manual topology check")
        if line.startswith("["):
            after_table = True
        if after_table:
            continue
        found = re.match(r"([A-Za-z0-9_-]+)\s*=\s*(.*)", line)
        if not found:
            raise GuiError("config_ambiguous", "Unsupported top-level Claude Science configuration syntax")
        key, value = found.groups()
        if key in ("host", "port", "require_token", "base_path"):
            if key in seen:
                raise GuiError("config_ambiguous", "Duplicate Claude Science network configuration")
            seen[key] = value
    valid = {
        "host": r'''["'](?:127\.0\.0\.1|localhost)["']\s*(?:#.*)?''',
        "port": r"(?:[1-9][0-9]{0,4})\s*(?:#.*)?",
        "require_token": r"true\s*(?:#.*)?",
        "base_path": r"""(?:""|'')\s*(?:#.*)?""",
    }
    if any(not re.fullmatch(valid[k], v) for k, v in seen.items()):
        raise GuiError("config_unsupported", "Use the protected loopback daemon without a custom base path")
    port = int(seen["port"].split("#", 1)[0]) if "port" in seen else None
    if port is not None and not 2 <= port <= 65535:
        raise GuiError("config_unsupported", "Claude Science configuration has an invalid port")
    return port


def model_data(content):
    if content is None:
        return {}
    value = json.loads(content)
    if not isinstance(value, dict):
        raise ValueError("Invalid local model settings")
    model = value.get("model")
    if model is not None and (not isinstance(model, str) or not api.MODEL_ID.fullmatch(model)):
        raise ValueError("Invalid saved local model")
    return value


@contextmanager
def operation_lock(store):
    fd = os.open(store / "gui.lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    try:
        st = os.fstat(fd)
        if (not stat.S_ISREG(st.st_mode) or st.st_uid != os.getuid() or st.st_mode & 0o077 or st.st_nlink != 1):
            raise GuiError("state_unsafe", "GUI maintenance lock is not a private file")
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise GuiError("operation_pending", "Another GUI mode switch is running") from None
        yield
    finally:
        os.close(fd)


class Controller:
    def __init__(self, home, app, *, report=None):
        self.home = home
        self.report = report or (lambda stage: None)
        self.app = app
        self.data = fs.data_root(home)
        self.keeper = keeper.Keeper(home, report=self.report)
        self.store = fs.backup_root(home) / "gui-modes"
        self.settings = self.data / fs.MODEL_FILE
        self.config = self.data / CONFIG

    def history(self):
        if not os.path.lexists(self.store):
            return []
        fs.private_dir(self.store)
        result = []
        for directory in sorted(self.store.glob("op-*"), reverse=True):
            fs.private_dir(directory)
            path = directory / "transaction.json"
            if not os.path.lexists(path):
                continue
            row = fs.read_json(path)
            if row["phase"] not in ("prepared", "aborted", "committed"):
                raise ValueError("Unrecognized GUI transaction")
            result.append((directory, row))
        return result

    def original_history(self):
        store = self.store.parent
        if not os.path.lexists(store):
            return []
        return fs.journals(fs.private_dir(store), include_prepared=True)

    def identify(self, history, original_history):
        actual = bundle.identity(self.app)
        if actual["cdhash"] == bundle.OFFICIAL_CODE:
            return Mode("native", bundle.official(self.app))
        if (actual["cdhash"], actual["cli"], actual["asar"]) == (
                bundle.COMPARISON_CODE, bundle.COMPARISON_CLI,
                "c2260a2db69d34b8c16909f94e28a7a00aea9569629f036d9189df2fe2cda8fa"):
            base, _ = profile(self.app, actual)
            if base != keeper.BASE:
                raise ValueError("Legacy Escape profile does not match the verified registration")
            return Mode("escape", actual, base, LEGACY_DEFAULT, True)
        owned = any(actual == row["new"] and row["to_mode"] == "escape"
                    or actual == row["old"] and row["from_mode"] == "escape"
                    for _, row in history if row["phase"] != "aborted")
        owned = owned or any(row["action"] == "apply" and row["new"] == actual for _, row in original_history)
        if owned:
            base, model = profile(self.app, actual)
            if model is not None:
                return Mode("escape", actual, base, model)
        raise GuiError("unknown_installation", "Installed Claude Science is neither the exact official app nor a verified Escape build")

    def source(self, mode, explicit, history, original_history):
        if explicit is not None:
            candidate = explicit.expanduser().absolute()
            try:
                bundle.official(candidate)
            except FAILURES:
                raise GuiError("source_invalid", "Choose the intact official macOS arm64 Claude Science 0.1.75 bundle") from None
            return candidate
        if mode.name == "native":
            return self.app
        candidates = [directory / "before.app" for directory, row in history
                      if row["phase"] == "committed" and row["from_mode"] == "native"]
        candidates += [directory / self.app.name for directory, row in reversed(original_history)
                       if row["action"] == "apply" and row["phase"] == "committed"]
        # A source imported while converting legacy Escape is also saved by hash.
        candidates += [directory / "official.app" for directory, row in history
                       if row["phase"] != "aborted"]
        for app in candidates:
            if not os.path.lexists(app):
                continue
            try:
                bundle.official(app)
                return app
            except FAILURES:
                continue
        return None

    def running(self):
        fs.validate_dir(self.data)
        fs.validate_dir(fs.desktop_root(self.home))
        if os.path.lexists(self.data / "operon.lock"):
            try:
                return native.status(self.data, self.app)
            except FAILURES:
                raise GuiError("daemon_unknown", "Could not verify the daemon identity, listener or task counters") from None
        if os.path.lexists(self.data / "daemon.sock"):
            raise GuiError("daemon_unknown", "A native socket remains without a verified daemon")
        return None, None

    def preflight(self, mode):
        lock, live = self.running()
        if live and (live["active_frames"] or live["active_conversations"]):
            raise GuiError("daemon_busy", "Claude Science is busy. Wait for its active work to finish")
        state, _ = self.keeper.read()
        fs.service_check(self.home, allow_magpie=state == "active")
        if state == "active":
            if mode.name != "escape" or mode.base != keeper.BASE:
                raise GuiError("keeper_target_unknown", "The active magpie keeper is not paired with its verified Escape mode")
            self.keeper.verify_active(lock)
        if lock and mode.name == "native":
            raise GuiError("native_running", "Quit Claude Science and stop its official daemon first. This build has no atomic idle shutdown guard")
        if not lock:
            fs.inspect_handles(self.home, self.app)
        fs.desktop_registry(self.home)
        topology(self.read_config())
        return lock, state

    def settings_view(self, mode, history):
        state = model_data(fs.model_settings(self.settings))
        if mode.name == "escape":
            return mode.base, state.get("model") or mode.default
        for _, row in history:
            if row["phase"] == "committed":
                for side, key in (("to", "target_profile"), ("from", "origin_profile")):
                    if row[f"{side}_mode"] == "escape":
                        value = row[key]
                        return value["base"], state.get("model") or value["model"]
        for directory, row in reversed(self.original_history()):
            if row["phase"] == "committed" and row["action"] == "rollback":
                try:
                    base, default = profile(directory / self.app.name, row["old"])
                    return base, state.get("model") or default
                except FAILURES:
                    break
        return None, state.get("model")

    @staticmethod
    def last_publication(mode, history):
        return next(((directory, row) for directory, row in history
                     if row["phase"] == "committed" and row["new"] == mode.identity), None)

    def status(self):
        result = dict(mode="unknown", api_base=None, model=None, source=None, blocked_reason=None,
                      blocked_code=None, port=None, daemon_pid=None, supervisor="unknown", keeper_state=None,
                      legacy=False)
        try:
            history, original = self.history(), self.original_history()
            mode = self.identify(history, original)
            result.update(mode=mode.name, legacy=mode.legacy)
            source = self.source(mode, None, history, original)
            result["source"] = str(source) if source else None
            result["api_base"], result["model"] = self.settings_view(mode, history)
            lock, _ = self.running()
            result["port"] = lock["port"] if lock else topology(self.read_config()) or 8000
            result["daemon_pid"] = lock["pid"] if lock else None
            state, _ = self.keeper.read()
            result.update(supervisor="none" if state == "none" else "magpie", keeper_state=state)
            if any(row["phase"] == "prepared" for _, row in history):
                raise GuiError("recovery_required", "An interrupted GUI switch must be recovered before another exchange")
            if any(row["phase"] == "prepared" for _, row in original):
                raise GuiError("recovery_required", "Run the original rollback command to recover its pending transaction")
            last = self.last_publication(mode, history)
            if last and not last[1].get("launch_verified"):
                raise GuiError("launch_unverified", "The bundle was exchanged. Request its current mode to verify or resume the launch")
            self.preflight(mode)
            if mode.name == "escape" and not source:
                raise GuiError("source_required", "Select the intact official Claude Science 0.1.75 bundle to switch to Native")
        except GuiError as exc:
            result.update(blocked_code=exc.code, blocked_reason=str(exc))
        except FAILURES:
            result.update(blocked_code="verification_failed",
                          blocked_reason="Could not verify the installed bundle, open files, or supervisor")
        return result

    def read_config(self):
        if not os.path.lexists(self.config):
            return None
        native.owned_regular(self.config, private=False)
        if self.config.stat().st_mode & 0o022 or self.config.stat().st_size > 65536:
            raise GuiError("config_unsafe", "Cannot verify the existing Claude Science configuration file")
        return self.config.read_bytes()

    def cached_escape(self, history, original, base, model, config, port):
        if base is None:
            return None
        for directory, row in history:
            if row["phase"] != "committed" or row["from_mode"] != "escape":
                continue
            path, identity = directory / "before.app", row["old"]
            try:
                if bundle.identity(path) != identity:
                    continue
                address, default = profile(path, identity)
                legacy = row["origin_profile"]["legacy"]
                if address != base:
                    continue
                if legacy:
                    if port != keeper.PORT or model not in (LEGACY_DEFAULT, "remote-magpie/group/chatgpt"):
                        continue
                    before = fs.recorded_settings(directory, row, "config-before")
                    after = fs.recorded_settings(directory, row, "config-after")
                    if config != after:
                        continue
                    if before is not None and bundle.patches.sha(before) != LEGACY_CONFIG:
                        continue
                    return path, Mode("escape", identity, base, LEGACY_DEFAULT, True), before
                if default == model:
                    return path, Mode("escape", identity, base, default), config
            except FAILURES:
                continue
        for directory, row in reversed(original):
            if row["phase"] == "committed" and row["action"] == "rollback":
                try:
                    path = directory / self.app.name
                    identity = bundle.identity(path)
                    if identity == row["old"] and profile(path, identity) == (base, model):
                        return path, Mode("escape", identity, base, model), config
                except FAILURES:
                    continue
        return None

    def select_escape(self, history, original, source, temp, raw_base, supplied_model, proposed_config, port):
        self.report("check_catalog")
        verified = model_test(raw_base)
        base = verified["api_base"]
        try:
            model = api.select_model(verified["models"], supplied_model)
        except ValueError:
            raise GuiError("model_required", "Choose an exact model returned by the local API catalog") from None
        try:
            self.report("test_model")
            protocol = api.probe(base, model)
        except FAILURES:
            raise GuiError("messages_failed", "The selected model did not complete the streaming tool round trip") from None
        saved = self.cached_escape(history, original, base, model, proposed_config, port)
        if saved:
            self.report("reuse_bundle")
            path, mode, config = saved
            return path, mode, config, protocol, model
        if not source:
            raise GuiError("source_required", "Select the intact official Claude Science 0.1.75 bundle to build Escape")
        candidate = temp / bundle.APP_NAME
        try:
            self.report("build_bundle")
            identity = bundle.build(source, candidate, base, model)
            self.report("smoke_test")
            validation = dict(protocol, **smoke.run(candidate, model))
        except FAILURES:
            raise GuiError("build_failed", "The Escape build or isolated smoke test failed before changing the installed application") from None
        return candidate, Mode("escape", identity, base, model), proposed_config, validation, model

    def desktop_pid(self):
        rows = bundle.run("/bin/ps", "-U", str(os.getuid()), "-ww", "-o", "pid=,comm=").stdout.decode().splitlines()
        candidates = []
        for line in rows:
            cols = line.strip().split(None, 1)
            if len(cols) == 2 and cols[1] == str(self.app / bundle.DESKTOP):
                candidates.append(int(cols[0]))
        if len(candidates) > 1:
            raise GuiError("desktop_ambiguous", "More than one matching Claude Science desktop is running")
        if candidates:
            native.process_executable(candidates[0], self.app / bundle.DESKTOP)
            return candidates[0]
        return None

    def quit_desktop(self, pid):
        if self.desktop_pid() != pid:
            raise GuiError("desktop_changed", "The desktop process changed during the switch")
        script = ('ObjC.import("AppKit"); '
                  f'$.NSRunningApplication.runningApplicationWithProcessIdentifier({pid}).terminate')
        reply = bundle.run("/usr/bin/osascript", "-l", "JavaScript", "-e", script, timeout=12)
        if reply.stdout.strip() != b"true":
            raise GuiError("desktop_open", "The desktop did not accept a normal quit")
        try:
            smoke.wait_for(lambda: not native.process_exists(pid), 12, "desktop normal quit")
        except RuntimeError:
            raise GuiError("desktop_open", "The desktop did not quit normally; the app was not exchanged") from None

    def checked_idle(self, expected):
        lock, _ = native.status(self.data, self.app, idle=True)
        if lock != expected:
            raise GuiError("daemon_changed", "Claude Science changed generation during the switch")
        return lock

    def stop(self, mode, expected):
        if mode.name != "escape":
            raise GuiError("native_running", "The official daemon has no atomic idle shutdown guard")
        self.checked_idle(expected)
        session = native.Session(self.data, expected)
        self.checked_idle(expected)
        code, _, _ = session.raw("POST", "/daemon/shutdown", b"", {"x-release-generation": expected["started_at"]})
        if code != 200:
            raise GuiError("daemon_stop_refused", "The running Escape daemon refused guarded idle shutdown")
        smoke.wait_for(lambda: not native.process_exists(expected["pid"]), 15, "guarded idle shutdown")

    def launch_env(self):
        user = os.environ.get("USER") or self.home.name
        return {"HOME": str(self.home), "USER": user, "LOGNAME": user,
                "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "en_US.UTF-8",
                "TMPDIR": os.environ.get("TMPDIR", "/private/tmp")}

    @staticmethod
    def check_ports(ports):
        sockets = []
        try:
            for port in set(p for p in ports if p is not None):
                sock = socket.socket()
                sockets.append(sock)
                sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
                sock.bind(("127.0.0.1", port))
        except OSError:
            raise GuiError("port_in_use", "A required Claude Science loopback port is already in use") from None
        finally:
            for sock in sockets:
                sock.close()

    def launch(self, mode, port, sandbox):
        self.check_ports((port, sandbox))
        if bundle.identity(self.app) != mode.identity:
            raise GuiError("bundle_changed", "The installed bundle changed before launch")
        command = [self.app / bundle.CLI, "serve", "--no-browser", "--detached", "--data-dir",
                   self.data, "--host", "127.0.0.1", "--port", str(port)]
        if sandbox is not None:
            command += ["--sandbox-port", str(sandbox)]
        result = subprocess.run(command, env=self.launch_env(), cwd=self.home,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=50)
        if result.returncode:
            raise GuiError("launch_failed", "The selected bundle could not start on the preserved loopback port")
        lock, _ = smoke.wait_for(lambda: native.status(self.data, self.app), 15, "switched daemon")
        return self.verify_launch(mode, lock, port, sandbox)

    def verify_launch(self, mode, lock, port, sandbox):
        self.report("verify_launch")
        if lock["port"] != port or (sandbox is not None and lock.get("sandbox_port") != sandbox):
            raise GuiError("launch_unverified", "The daemon did not retain the expected port or preview port")
        auth = native.Session(self.data, lock).json("GET", "/api/auth/status")
        if (auth.get("api_mode") is True) != (mode.name == "escape"):
            raise GuiError("launch_unverified", "The daemon did not report the selected authentication mode")
        return lock

    def reopen(self, mode):
        if bundle.identity(self.app) != mode.identity:
            return False
        proc = subprocess.Popen([self.app / bundle.DESKTOP], env=self.launch_env(), cwd=self.home,
                               stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                               stderr=subprocess.DEVNULL, start_new_session=True)
        try:
            smoke.wait_for(self.desktop_pid, 8, "desktop launch")
        except RuntimeError:
            return False
        return proc.poll() is None

    def guard(self, app):
        fs.quiescent(self.home, self.app)
        fs.inspect_handles(self.home, app)
        if self.keeper.read()[0] == "active":
            raise GuiError("keeper_active", "The magpie registration became active during maintenance")

    def recover(self, directory, row):
        stage = Path(row["stage"])
        if (stage.name != self.app.name or stage.parent.parent != self.app.parent
                or not stage.parent.name.startswith(".cs-escape-")):
            raise GuiError("recovery_required", "Interrupted switch has an invalid stage path")
        fs.private_dir(stage.parent)
        pairs = [(path, fs.recorded_settings(directory, row, f"{stem}-before"),
                  fs.recorded_settings(directory, row, f"{stem}-after"))
                 for path, stem in ((self.settings, "model"), (self.config, "config"))]
        with fs.exclusive(self.home) as verify:
            self.guard(stage)
            before, after = row["old"], row["new"]
            identities = bundle.identity(self.app), bundle.identity(stage)
            if identities not in ((before, after), (after, before)):
                raise GuiError("recovery_required", "Interrupted switch could not prove both bundle identities")
            for path, old, new in pairs:
                value = self.read_config() if path == self.config else fs.model_settings(path)
                if value not in (old, new):
                    raise GuiError("recovery_required", "A setting changed independently after the interrupted switch")
            verify()
            if identities == (after, before):
                fs.atomic_swap(self.app, stage)
            for path, old, new in pairs:
                value = self.read_config() if path == self.config else fs.model_settings(path)
                if old != value:
                    fs.restore_settings(path, old)
            if bundle.identity(self.app) != before:
                raise GuiError("recovery_required", "Interrupted switch recovery could not verify the restored app")
            fs.write_json(directory / "transaction.json", dict(row, phase="aborted"))
        shutil.rmtree(stage.parent)

    def switch(self, requested, raw_base=None, model=None, source_arg=None):
        if requested == "native":
            # A GUI may send its Escape form values while switching away.
            raw_base, model = None, None
        fs.private_dir(self.store.parent, create=True)
        fs.private_dir(self.store, create=True)
        with operation_lock(self.store):
            return self._switch(requested, raw_base, model, source_arg)

    def _switch(self, requested, raw_base, model, source_arg):
        history, original = self.history(), self.original_history()
        if any(row["phase"] == "prepared" for _, row in original):
            raise GuiError("recovery_required", "Run the original rollback command to recover its pending transaction")
        pending = [(directory, row) for directory, row in history if row["phase"] == "prepared"]
        if len(pending) > 1:
            raise GuiError("recovery_required", "More than one GUI switch is pending recovery")
        if pending:
            self.report("recover_interrupted")
            try:
                self.recover(*pending[0])
            except FAILURES:
                raise GuiError("recovery_required", "Could not recover the interrupted switch with both bundles quiescent and verified") from None
            history = self.history()
        now = self.identify(history, original)
        source = self.source(now, source_arg, history, original)
        current_base, current_model = self.settings_view(now, history)
        if raw_base is not None:
            raw_base = endpoint(raw_base)
        unchanged = requested == now.name and (
            requested == "native" or (raw_base in (None, current_base) and model in (None, current_model)))
        last = self.last_publication(now, history)
        if last and not last[1].get("launch_verified"):
            if not unchanged:
                raise GuiError("launch_unverified", "Request the current mode first to verify or resume its launch")
            self.resume_launch(now, *last)
        if unchanged:
            if not last or last[1].get("launch_verified"):
                self.report("no_change")
            state, _ = self.keeper.read()
            if state == "parked" and now.name == "escape" and now.base == keeper.BASE:
                lock, _ = self.running()
                if lock and lock["port"] == keeper.PORT:
                    idle, _ = self.preflight(now)
                    self.keeper.restore(idle, now.base)
            self.report("verify_result")
            return {"changed": False, **self.status()}
        lock, keeper_state = self.preflight(now)
        if requested == "native" and not source:
            raise GuiError("source_required", "Select the intact official Claude Science 0.1.75 bundle to switch to Native")
        config = self.read_config()
        settings = fs.model_settings(self.settings)
        port = lock["port"] if lock else topology(config) or next(
            (row["port"] for _, row in history if row["phase"] == "committed" and row["new"] == now.identity), 8000)
        sandbox = lock.get("sandbox_port") if lock else next(
            (row.get("sandbox_port") for _, row in history
             if row["phase"] == "committed" and row["new"] == now.identity and row["port"] == port), None)
        if sandbox is not None and (type(sandbox) is not int or not 2 <= sandbox <= 65535 or sandbox == port):
            raise GuiError("daemon_unknown", "The current preview port could not be verified")
        desired_config = config
        if now.legacy and config is not None:
            if bundle.patches.sha(config) != LEGACY_CONFIG:
                raise GuiError("legacy_config_changed", "The legacy config changed; it cannot be paired safely with Native mode")
            native.owned_regular(self.config)
            desired_config = f'host = "127.0.0.1"\nport = {port}\n'.encode()

        with tempfile.TemporaryDirectory(dir="/private/tmp", prefix="cs-gui-") as t:
            if requested == "native":
                candidate, target = source, Mode("native", bundle.official(source))
                desired_model, validation = settings, None
            else:
                base = raw_base or current_base
                if not base:
                    raise GuiError("endpoint_required", "Enter the local Anthropic-compatible API address")
                chosen = model or (current_model if base == current_base else None)
                candidate, target, desired_config, validation, chosen = self.select_escape(
                    history, original, source, Path(t), base, chosen, desired_config, port)
                current_settings = model_data(settings)
                desired_model = settings
                if current_settings.get("model") != chosen:
                    desired_model = (json.dumps(dict(current_settings, model=chosen, effort=None),
                                                sort_keys=True) + "\n").encode()
            lock_after, keeper_after = self.preflight(now)
            if lock_after != lock or keeper_after != keeper_state:
                raise GuiError("daemon_changed", "The daemon or its supervisor changed while preparing the switch")
            if self.read_config() != config:
                raise GuiError("config_changed", "The native configuration changed while preparing the switch")
            return self.exchange(now, target, candidate, source, lock, port, sandbox,
                                 config, desired_config, settings, desired_model, validation)

    def resume_launch(self, mode, directory, row):
        self.report("resume_launch")
        lock, _ = self.running()
        try:
            if lock:
                self.verify_launch(mode, lock, row["port"], row.get("sandbox_port"))
            else:
                self.preflight(mode)
                self.report("relaunch")
                self.launch(mode, row["port"], row.get("sandbox_port"))
        except FAILURES:
            raise GuiError("launch_unverified", "Could not verify or complete the launch. Both signed bundles remain backed up") from None
        fs.write_json(directory / "transaction.json", dict(row, launch_verified=True))
        stage = Path(row["stage"])
        if (stage.parent.parent == self.app.parent and stage.name == self.app.name
                and stage.parent.name.startswith(".cs-escape-") and stage.exists()
                and bundle.identity(stage) == row["old"]):
            shutil.rmtree(fs.private_dir(stage.parent))

    def exchange(self, origin, target, candidate, source, lock, port, sandbox,
                 config, desired_config, settings, desired_model, validation):
        self.report("stage_bundle")
        staging = fs.stage_dir(self.app)
        stage = staging / self.app.name
        directory = fs.make_operation(self.store)
        journal = directory / "transaction.json"
        desktop = None
        keeper_pid = None
        published = False
        launch_verified = False
        try:
            bundle.copy(candidate, stage)
            self.report("backup_app")
            bundle.copy(self.app, directory / "before.app")
            if bundle.identity(stage) != target.identity or bundle.identity(directory / "before.app") != origin.identity:
                raise GuiError("stage_invalid", "The staged and backup bundles did not match their signatures")
            if source is not None and origin.name != "native":
                saved = directory / "official.app"
                bundle.copy(source, saved)
                bundle.official(saved)
            desktop = self.desktop_pid()
            if self.keeper.read()[0] == "active":
                keeper_pid, _ = self.keeper.verify_active(lock)
                self.report("pause_keeper")
                if self.keeper.park(lock, lambda: self.checked_idle(lock)) != keeper_pid:
                    raise GuiError("keeper_changed", "The magpie API changed before the switch")
            if lock:
                self.checked_idle(lock)
                if desktop:
                    self.report("quit_desktop")
                    self.quit_desktop(desktop)
                    self.checked_idle(lock)
                self.report("stop_daemon")
                self.stop(origin, lock)
            self.data.mkdir(mode=0o700, exist_ok=True)
            with fs.exclusive(self.home) as verify:
                self.guard(stage)
                self.check_ports((port, sandbox))
                if self.read_config() != config:
                    raise GuiError("config_changed", "The native configuration changed before the exchange")
                current_model = fs.model_settings(self.settings)
                if current_model != settings:
                    raise GuiError("model_changed", "The selected model changed while preparing the exchange")
                pairs = ((self.config, config, desired_config),) if config != desired_config else ()
                try:
                    self.report("snapshot_data")
                    count = fs.snapshot(self.home, directory / "sqlite")
                except FAILURES:
                    raise GuiError("backup_failed", "SQLite backup could not be completed; the installed bundle was not exchanged") from None
                row = {"phase": "prepared", "from_mode": origin.name, "to_mode": target.name,
                       "old": origin.identity, "new": target.identity, "stage": str(stage),
                       "port": port, "sandbox_port": sandbox, "snapshots": count,
                       "origin_profile": {"base": origin.base, "model": origin.default, "legacy": origin.legacy},
                       "target_profile": {"base": target.base, "model": target.default, "legacy": target.legacy},
                       "validation": validation}
                for stem, before, after in (("model", current_model, desired_model),
                                             ("config", config, desired_config)):
                    row[f"{stem}-before"] = fs.remember(directory, f"{stem}-before", before)
                    row[f"{stem}-after"] = fs.remember(directory, f"{stem}-after", after)
                def guard():
                    verify()
                    self.guard(stage)
                    if not pairs and self.read_config() != config:
                        raise GuiError("config_changed", "The native configuration changed during the exchange")
                self.report("exchange_bundle")
                fs.publish_exchange(self.app, stage, origin.identity, target.identity, self.settings,
                                    current_model, desired_model, directory, row, guard, paired=pairs)
                published = True

            # Read back a fresh launch while the keeper is still paused.
            try:
                self.report("relaunch")
                running = self.launch(target, port, sandbox)
                launch_verified = True
                fs.write_json(journal, dict(row, phase="committed", launch_verified=True))
            except FAILURES:
                try:
                    self.guard(stage)
                except FAILURES:
                    raise GuiError("launch_unverified", "The bundle switched, but the daemon could not be verified; both bundles were retained") from None
                self.report("restore_previous")
                fs.write_json(journal, row)
                self.recover(directory, row)
                published = False
                raise GuiError("launch_failed_reverted", "The selected daemon did not start; the previous bundle and paired settings were restored") from None

            if target.name == "escape" and port == keeper.PORT:
                self.keeper.restore(running, target.base, keeper_pid)
            reopened = False
            if desktop:
                self.report("reopen_desktop")
                try:
                    reopened = self.reopen(target)
                except FAILURES:
                    pass
            self.report("verify_result")
            return {"changed": True, "desktop_reopened": reopened, **self.status()}
        except BaseException:
            phase = fs.read_json(journal)["phase"] if journal.exists() else None
            if not published and phase != "prepared" and lock:
                self.report("restore_previous")
                self.restore_previous(origin, lock, port, sandbox, keeper_pid, desktop)
            raise
        finally:
            if staging.exists():
                phase = fs.read_json(journal)["phase"] if journal.exists() else None
                if phase != "prepared" and not (published and not launch_verified):
                    shutil.rmtree(staging)

    def restore_previous(self, origin, expected, port, sandbox, keeper_pid, desktop):
        """Recover only when the original process or a quiescent original is proved."""
        try:
            if bundle.identity(self.app) != origin.identity:
                return
            running, _ = self.running()
            if not running:
                fs.quiescent(self.home, self.app)
                running = self.launch(origin, port, sandbox)
            elif running != expected:
                return
            if origin.name == "escape":
                self.keeper.restore(running, origin.base, keeper_pid)
            if desktop and self.desktop_pid() is None:
                self.reopen(origin)
        except FAILURES:
            # The parked registration and both signed copies remain for recovery.
            return
