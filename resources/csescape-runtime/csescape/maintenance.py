"""Conservative single-user cutover, backup and symmetric rollback."""
from contextlib import closing, contextmanager
import ctypes
import fcntl
import json
import plistlib
import os
from pathlib import Path
import pwd
import re
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import time

from . import bundle, native, smoke
from .bundle import sync_dir

CS_LABEL = re.compile(r"(claude[._ -]?science|claude[._ -]?bioscience|(?:^|[._-])operon(?:$|[._-]))", re.I)
MODEL_FILE = "cs-local-model.json"
SQLITE_HEADER = b"SQLite format 3\x00"
SQLITE_SIDECARS = ("-wal", "-shm", "-journal")
CHROMIUM_DATABASES = {"Cookies", "DIPS", "History", "Login Data", "Network Action Predictor",
                      "SharedStorage", "Trust Tokens", "Web Data"}


def account_home():
    if os.getuid() == 0 or os.getuid() != os.geteuid():
        raise RuntimeError("Run as the logged-in instance owner without sudo")
    return Path(pwd.getpwuid(os.getuid()).pw_dir).resolve(strict=True)


def data_root(home):
    return home / ".claude-science"


def desktop_root(home):
    return home / "Library/Application Support/Claude Science"


def private_dir(path, create=False):
    if create:
        path.mkdir(mode=0o700, exist_ok=True)
    st = path.lstat()
    if (not stat.S_ISDIR(st.st_mode) or path.resolve(strict=True) != path
            or st.st_uid != os.getuid() or st.st_mode & 0o077):
        raise ValueError("CS Escape backup directory must be private and owned by this account")
    return path


def validate_dir(path):
    if not path.exists() and not path.is_symlink():
        return
    st = path.lstat()
    if (not stat.S_ISDIR(st.st_mode) or path.resolve(strict=True) != path
            or st.st_uid != os.getuid() or st.st_mode & 0o022):
        raise ValueError(f"Unsafe existing directory: {path.name}")


def backup_root(home):
    parent = home / "Library/Application Support"
    validate_dir(parent)
    return parent / "CS Escape"


def service_check(home, *, allow_magpie=False):
    keeper = home / ".config/magpie/claude-science.json"
    if os.path.lexists(keeper) and not allow_magpie:
        raise ValueError("An existing magpie CS keeper is registered. This release requires an unmanaged instance")
    state = data_root(home) / "service-manager"
    if os.path.lexists(state):
        raise ValueError("CS service-manager state exists. This supervisor is unsupported")
    for folder in (home / "Library/LaunchAgents", Path("/Library/LaunchAgents"), Path("/Library/LaunchDaemons")):
        if not folder.exists():
            continue
        for path in folder.glob("*.plist"):
            try:
                with path.open("rb") as file:
                    row = plistlib.load(file)
            except (OSError, ValueError, TypeError):
                if CS_LABEL.search(path.name):
                    raise ValueError("Cannot verify a possible CS supervisor definition")
                continue
            if isinstance(row, dict) and CS_LABEL.search(" ".join(
                    [path.name, str(row.get("Label", "")), str(row.get("Program", "")),
                     *map(str, row.get("ProgramArguments") or []),
                     str(row.get("WorkingDirectory", ""))])):
                raise ValueError("A CS launchd definition is present; its lifecycle is unsupported")
    for domain in (f"gui/{os.getuid()}", f"user/{os.getuid()}", "system"):
        result = bundle.run("/bin/launchctl", "print", domain, timeout=12)
        for line in result.stdout.decode(errors="replace").splitlines():
            # LaunchServices GUI records are checked separately by process and open handle.
            if CS_LABEL.search(line) and not re.search(
                    r"application\.com\.anthropic\.claudescience\.[\w.-]+|com\.anthropic\.claudescience\.MachPortRendezvousServer\.\d+",
                    line, re.I):
                raise ValueError(f"Possible CS supervisor in launchd {domain}")


def inspect_handles(home, app):
    run = subprocess.run(["/usr/sbin/lsof", "-nP", "-Ffatn", "-u", str(os.getuid())],
                         capture_output=True, text=True, timeout=25)
    if run.returncode or run.stderr or not run.stdout:
        raise RuntimeError("Open-file inspection is unavailable or incomplete")
    roots = (app, data_root(home), desktop_root(home))
    access = None
    kind = None
    for row in run.stdout.splitlines():
        if not row:
            continue
        key, value = row[0], row[1:]
        if key == "f":
            access = kind = None
        elif key == "a":
            access = value
        elif key == "t":
            kind = value
        elif key == "n" and any(value == str(base) or value.startswith(str(base) + "/") for base in roots):
            if kind != "DIR" or access != "r":
                raise RuntimeError("Claude Science application or data files are open")


def instance_state(home, app):
    root = data_root(home)
    validate_dir(root)
    validate_dir(desktop_root(home))
    if os.path.lexists(root / "operon.lock"):
        lock, live = native.status(root, app)
        return {"state": "serving", "idle": live["active_frames"] == live["active_conversations"] == 0,
                "port": lock["port"], "protected": True}
    if os.path.lexists(root / "daemon.sock"):
        raise ValueError("Native socket remains without a daemon lock")
    inspect_handles(home, app)
    return {"state": "quiescent", "idle": True}


def quiescent(home, app):
    if instance_state(home, app)["state"] != "quiescent":
        raise ValueError("Quit the native desktop and stop Claude Science gracefully before applying")
    service_check(home)


@contextmanager
def exclusive(home):
    path = home / ".claude-science-maintenance.lock"
    fd = os.open(path, os.O_NOFOLLOW | os.O_RDWR | os.O_CREAT, 0o600)
    try:
        st = os.fstat(fd)
        if (not stat.S_ISREG(st.st_mode) or st.st_uid != os.getuid() or st.st_mode & 0o077 or st.st_nlink != 1):
            raise ValueError("Unsafe native maintenance lock")
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ValueError("Claude Science is running or another maintenance operation holds the lock")
        def verify():
            if not os.path.samestat(st, path.lstat()):
                raise ValueError("Native maintenance lock was replaced")
        yield verify
    finally:
        os.close(fd)


def atomic_write(path, content, mode=0o600):
    fd, tmp = tempfile.mkstemp(prefix=".cs-escape-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as file:
            os.fchmod(file.fileno(), mode)
            file.write(content)
            file.flush()
            os.fsync(file.fileno())
        os.replace(tmp, path)
        sync_dir(path.parent)
    finally:
        Path(tmp).unlink(missing_ok=True)


def write_json(path, content):
    atomic_write(path, (json.dumps(content, sort_keys=True, indent=2) + "\n").encode())


def read_json(path):
    native.owned_regular(path)
    return json.loads(path.read_bytes())


def model_settings(path):
    if not os.path.lexists(path):
        return None
    native.owned_regular(path)
    if path.stat().st_size > 65536:
        raise ValueError("Local model settings are unexpectedly large")
    return path.read_bytes()


def restore_settings(path, content):
    if content is None:
        path.unlink(missing_ok=True)
        sync_dir(path.parent)
    else:
        atomic_write(path, content)


def desktop_registry(home):
    registry = desktop_root(home) / "hosts.json"
    if not os.path.lexists(registry):
        return
    native.owned_regular(registry, private=False)
    state = json.loads(registry.read_bytes())
    rows = state.get("hosts")
    if (state.get("activeHostId") != "local" or not isinstance(rows, list) or len(rows) != 1
            or rows[0].get("id") != "local" or rows[0].get("kind") != "local"):
        raise ValueError("Desktop uses an additional or nonlocal host; its stored configuration is unsupported")


def databases(root, desktop=False):
    if not root.exists():
        return
    pruned = {".git", "node_modules", "conda", "venvs", "Cache", "Code Cache", "GPUCache",
              "DawnWebGPUCache", "DawnGraphiteCache", "artifacts", "workspace", "workspaces",
              "sbx-bind-src", ".oauth-tokens"}
    def raise_scan_error(error):
        raise error
    for folder, dirs, names in os.walk(root, followlinks=False, onerror=raise_scan_error):
        parent = Path(folder)
        for name in list(dirs):
            candidate = parent / name
            if name in pruned:
                dirs.remove(name)
            elif candidate.is_symlink():
                if desktop or candidate == root / "orgs" or parent == root / "orgs":
                    raise ValueError(f"Cannot verify linked database directory: {candidate.relative_to(root)}")
                dirs.remove(name)
        for name in names:
            path = parent / name
            if name.endswith(SQLITE_SIDECARS):
                primary = path.with_name(name.rsplit("-", 1)[0])
                known = primary.suffix in (".db", ".sqlite", ".sqlite3") or primary.name in CHROMIUM_DATABASES
                if known and not primary.is_file():
                    raise ValueError(f"Database sidecar lacks its primary file: {name}")
                continue
            known = path.suffix in (".db", ".sqlite", ".sqlite3") or name in CHROMIUM_DATABASES
            if not (desktop or known):
                continue
            if path.is_symlink():
                if known:
                    raise ValueError(f"Cannot snapshot linked database: {path.relative_to(root)}")
                continue
            if not path.is_file():
                continue
            with path.open("rb") as f:
                if f.read(16) == SQLITE_HEADER:
                    yield path


@contextmanager
def snapshot_source(source, dest, offline):
    if not offline:
        with closing(sqlite3.connect(source.as_uri() + "?mode=ro", uri=True, timeout=3)) as live:
            yield live
        return
    # Chromium databases may use WAL without existing sidecars. Recover on a
    # private copy, including any uncheckpointed WAL or rollback journal.
    with tempfile.TemporaryDirectory(prefix=".sqlite-source-", dir=dest.parent) as folder:
        copy = Path(folder) / source.name
        for suffix in ("", *SQLITE_SIDECARS):
            original = source.with_name(source.name + suffix)
            if os.path.lexists(original):
                native.owned_regular(original, private=False)
                shutil.copyfile(original, copy.with_name(copy.name + suffix))
        with closing(sqlite3.connect(copy, timeout=3)) as live:
            yield live


def snapshot(home, target):
    target.mkdir(mode=0o700)
    names = []
    for sub, root in (("daemon", data_root(home)), ("desktop", desktop_root(home))):
        for source in databases(root, desktop=sub == "desktop"):
            relative = Path(sub) / source.relative_to(root)
            dest = target / relative
            dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            if os.path.lexists(dest):
                raise ValueError("Duplicate snapshot path")
            deadline = time.monotonic() + 60
            def progress(status, remaining, total):
                if time.monotonic() >= deadline:
                    raise TimeoutError(f"SQLite backup timed out: {relative}")
            with snapshot_source(source, dest, offline=sub == "desktop") as live:
                with closing(sqlite3.connect(dest)) as saved:
                    live.backup(saved, pages=128, sleep=0.05, progress=progress)
                    if saved.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
                        raise ValueError(f"SQLite integrity check failed: {relative}")
            with dest.open("rb") as file:
                os.fsync(file.fileno())
            sync_dir(dest.parent)
            names.append({"path": str(relative), "sha256": bundle.digest(dest)})
    write_json(target / "manifest.json", names)
    return len(names)



def rename_exclusive(left, right):
    rename = ctypes.CDLL("/usr/lib/libSystem.B.dylib", use_errno=True).renamex_np
    rename.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint]
    rename.restype = ctypes.c_int
    if rename(os.fsencode(left), os.fsencode(right), 4):  # RENAME_EXCL
        error = ctypes.get_errno()
        raise OSError(error, os.strerror(error))
    sync_dir(left.parent)
    if left.parent != right.parent:
        sync_dir(right.parent)

def atomic_swap(left, right):
    rename = ctypes.CDLL("/usr/lib/libSystem.B.dylib", use_errno=True).renamex_np
    rename.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint]
    rename.restype = ctypes.c_int
    if rename(os.fsencode(left), os.fsencode(right), 2):
        error = ctypes.get_errno()
        raise OSError(error, "Atomic app exchange failed; staging must share the app volume")
    sync_dir(left.parent)
    if left.parent != right.parent:
        sync_dir(right.parent)


def publish_exchange(app, stage, current, expected, path, previous, desired, directory, record, verify, *, paired=()):
    journal = directory / "transaction.json"
    swapped = False
    touched = []
    files = [(path, previous, desired), *paired]
    def matching(index):
        return all(model_settings(entry[0]) == entry[index] for entry in files)
    try:
        write_json(journal, record)
        if bundle.identity(app) != current or bundle.identity(stage) != expected or not matching(1):
            raise RuntimeError("Bundle or paired settings changed while staging")
        verify()
        atomic_swap(app, stage)
        swapped = True
        verify()
        for target, before, after in files:
            if before != after:
                touched.append((target, before, after))
                restore_settings(target, after)
        if bundle.identity(app) != expected or bundle.identity(stage) != current or not matching(2):
            raise RuntimeError("Cutover readback did not match the staged app and settings")
        write_json(journal, dict(record, phase="committed"))
    except BaseException:
        if not swapped:
            # A successful syscall followed by an fsync failure is still an exchange.
            swapped = bundle.identity(app) == expected
        if swapped and bundle.identity(app) == expected and bundle.identity(stage) == current:
            atomic_swap(app, stage)
        for target, before, after in reversed(touched):
            if model_settings(target) in (before, after):
                restore_settings(target, before)
        if bundle.identity(app) == current and matching(1):
            write_json(journal, dict(record, phase="aborted"))
        raise


def journals(store, include_prepared=False):
    out = []
    for path in sorted(store.glob("op-*")):
        private_dir(path)
        journal = path / "transaction.json"
        if not journal.exists():
            continue
        value = read_json(journal)
        phase = value.get("phase")
        if phase == "prepared" and not include_prepared:
            raise ValueError(f"Interrupted maintenance transaction: run rollback to recover {path}")
        if phase not in ("committed", "aborted", "prepared") or value.get("action") not in ("apply", "rollback"):
            raise ValueError(f"Invalid maintenance journal: {path}")
        if phase in ("committed", "prepared"):
            out.append((path, value))
    return out


def stage_dir(app):
    return Path(tempfile.mkdtemp(prefix=".cs-escape-", dir=app.parent))


def make_operation(store):
    return Path(tempfile.mkdtemp(prefix=f"op-{time.time_ns()}-", dir=store))


def remember(directory, name, value):
    if value is not None:
        atomic_write(directory / name, value)
    return bundle.patches.sha(value) if value is not None else None


def recorded_settings(directory, receipt, name):
    value = model_settings(directory / name)
    fingerprint = bundle.patches.sha(value) if value is not None else None
    if fingerprint != receipt[name]:
        raise ValueError(f"Private backup failed verification: {name}")
    return value


def apply(home, app, candidate, model, smoke_report):
    if bundle.installed_kind(app) != "pinned official":
        raise ValueError("Apply requires the pinned official installation; this installed build is read-only")
    quiescent(home, app)
    desktop_registry(home)
    store = private_dir(backup_root(home), create=True)
    root = data_root(home)
    root.mkdir(mode=0o700, exist_ok=True)
    path = root / MODEL_FILE
    staging = stage_dir(app)
    stage = staging / app.name
    retained = False
    try:
        bundle.copy(candidate, stage)
        original, expected = bundle.official(app), bundle.identity(stage)
        with exclusive(home) as verify:
            quiescent(home, app)
            desktop_registry(home)
            existing = journals(store)
            if existing and existing[-1][1]["action"] == "apply":
                raise ValueError("An unresolved published installation already has a backup")
            directory = make_operation(store)
            backup = directory / app.name
            bundle.copy(app, backup)
            if bundle.official(backup) != original:
                raise ValueError("Private backup does not match the installed original")
            count = snapshot(home, directory / "sqlite")
            previous = model_settings(path)
            desired = (json.dumps({"model": model, "effort": None}, sort_keys=True) + "\n").encode()
            settings = {"model-before": remember(directory, "model-before", previous),
                        "model-after": remember(directory, "model-after", desired)}
            metadata = settings | {"action": "apply", "phase": "prepared", "old": original, "new": expected,
                        "stage": str(stage), "database_snapshots": count, "smoke": smoke_report}
            def guard():
                verify()
                quiescent(home, app)
                inspect_handles(home, stage)
            try:
                publish_exchange(app, stage, original, expected, path, previous, desired, directory, metadata, guard)
            finally:
                transaction = directory / "transaction.json"
                retained = transaction.exists() and read_json(transaction).get("phase") == "prepared"
        return {"status": "applied", "backup": str(directory), "sqlite_snapshots": count, "bundle": expected}
    finally:
        if not retained:
            shutil.rmtree(staging)


def rollback(home, app):
    root = backup_root(home)
    if not os.path.lexists(root):
        raise ValueError("No CS Escape publication is recorded for rollback")
    store = private_dir(root)
    history = journals(store, include_prepared=True)
    if history and history[-1][1]["phase"] == "prepared":
        return recover(home, app, *history[-1])
    if not history or history[-1][1]["action"] != "apply":
        raise ValueError("No active CS Escape installation recorded for rollback")
    published, receipt = history[-1]
    current, original = receipt["new"], receipt["old"]
    backup = published / app.name
    if bundle.identity(app) != current or bundle.official(backup) != original:
        raise ValueError("Installed app or private backup does not match the publication receipt")
    service_check(home)
    root = data_root(home)
    state = instance_state(home, app)
    if state["state"] == "serving":
        lock, _ = native.status(root, app, idle=True)
        # An open desktop can reconnect or respawn. Ask for a normal desktop quit.
        rows = bundle.run("/bin/ps", "-U", str(os.getuid()), "-ww", "-o", "comm=").stdout.decode().splitlines()
        if any(row.strip() == str(app / bundle.DESKTOP) for row in rows):
            raise ValueError("Quit the native desktop before rolling back")
        service_check(home)
        session = native.Session(root, lock)
        if session.raw("POST", "/daemon/shutdown", b"", {"x-release-generation": lock["started_at"]})[0] != 200:
            raise ValueError("The running daemon refused guarded idle shutdown")
        smoke.wait_for(lambda: not native.process_exists(lock["pid"]), 15, "installed idle daemon shutdown")
    staging = stage_dir(app)
    stage = staging / app.name
    retained = False
    try:
        bundle.copy(backup, stage)
        with exclusive(home) as verify:
            quiescent(home, app)
            if not journals(store) or journals(store)[-1][0] != published:
                raise ValueError("Publication record changed during rollback")
            directory = make_operation(store)
            bundle.copy(app, directory / app.name)
            if bundle.identity(directory / app.name) != current:
                raise ValueError("Displaced bundle backup verification failed")
            count = snapshot(home, directory / "sqlite")
            path = root / MODEL_FILE
            previous = model_settings(path)
            applied = recorded_settings(published, receipt, "model-after")
            initial = recorded_settings(published, receipt, "model-before")
            desired = initial if previous == applied else previous
            settings = {"model-before": remember(directory, "model-before", previous),
                        "model-after": remember(directory, "model-after", desired)}
            metadata = settings | {"action": "rollback", "phase": "prepared", "old": current, "new": original,
                        "stage": str(stage), "publication": published.name, "database_snapshots": count}
            def guard():
                verify()
                quiescent(home, app)
                inspect_handles(home, stage)
            try:
                publish_exchange(app, stage, current, original, path, previous, desired, directory, metadata, guard)
            finally:
                transaction = directory / "transaction.json"
                retained = transaction.exists() and read_json(transaction).get("phase") == "prepared"
        return {"status": "rolled back", "backup": str(directory), "sqlite_snapshots": count,
                "newer_model_settings_preserved": previous != applied}
    finally:
        if not retained:
            shutil.rmtree(staging)


def recover(home, app, directory, receipt):
    """Undo a prepared transaction after a crash, only from provable states."""
    stage = Path(receipt["stage"])
    if (stage.name != app.name or stage.parent.parent != app.parent
            or not stage.parent.name.startswith(".cs-escape-")):
        raise ValueError("Interrupted operation has an invalid stage path")
    private_dir(stage.parent)
    before, after = receipt["old"], receipt["new"]
    current_app, staged_app = bundle.identity(app), bundle.identity(stage)
    if (current_app, staged_app) not in ((before, after), (after, before)):
        raise ValueError("Interrupted operation has ambiguous bundle identities")
    path = data_root(home) / MODEL_FILE
    previous = recorded_settings(directory, receipt, "model-before")
    desired = recorded_settings(directory, receipt, "model-after")
    with exclusive(home) as verify:
        quiescent(home, app)
        inspect_handles(home, stage)
        value = model_settings(path)
        if (value not in (previous, desired) or bundle.identity(app) != current_app
                or bundle.identity(stage) != staged_app):
            raise ValueError("Interrupted operation changed independently; retained both copies")
        verify()
        if current_app == after:
            atomic_swap(app, stage)
        if value != previous:
            restore_settings(path, previous)
        if bundle.identity(app) != before or model_settings(path) != previous:
            raise ValueError("Recovery readback failed")
        write_json(directory / "transaction.json", dict(receipt, phase="aborted"))
    shutil.rmtree(stage.parent)
    return {"status": "interrupted operation recovered", "reverted": receipt["action"], "backup": str(directory)}
