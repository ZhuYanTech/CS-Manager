"""Command line entry point."""
import argparse
from contextlib import contextmanager
import ctypes
import http.client
import json
import os
from pathlib import Path
import socket
import sqlite3
import subprocess
import sys
import tempfile

from . import api, bundle, smoke

PROJECT = Path(__file__).resolve().parents[1]


def argspec(*, manager=False):
    parser = argparse.ArgumentParser(description="Build a fingerprint-pinned Claude Science local Anthropic Messages workspace")
    sub = parser.add_subparsers(dest="action", required=True)
    actions = (
        ("check", "read-only bundle, instance, supervisor and optional model API checks"),
        ("build", "build and smoke-test a private candidate from the official app"),
        ("apply", "build, validate and atomically exchange the idle official app"),
        ("rollback", "restore the app from the latest CS Escape publication receipt"),
        ("gui-status", "read the installed mode for MyGo"),
        ("gui-test", "test a model API for MyGo"),
        ("gui-switch", "switch the installed mode for MyGo"),
    )
    for name, help_text in actions:
        if manager and name != "build":
            continue
        command = sub.add_parser(name, help=help_text)
        if name in ("check", "build", "apply"):
            command.add_argument("--source", type=Path, default=bundle.INSTALLED,
                                 help="exact official source app (default: installed app)")
            command.add_argument("--api-base", required=name != "check", help="local HTTP Anthropic API base")
            command.add_argument("--model", help="exact catalog ID; check probes it when supplied")
        if name == "build":
            command.add_argument("--output", type=Path, required=True, help="new app path outside the project")
            command.add_argument("--manager-home", type=Path, required=manager, help="isolated CS Manager data home")
            if not manager:
                command.add_argument("--isolated-home", type=Path, help="existing private and marked CS Escape home for 0.1.76")
    return parser


def read_check(action):
    try:
        return {"ok": True, "result": action()}
    except (OSError, ValueError, RuntimeError, TypeError, KeyError, subprocess.SubprocessError, http.client.HTTPException) as exc:
        return {"ok": False, "reason": str(exc)}


def check(args, home, source):
    from . import maintenance

    report = {
        "official_source": read_check(lambda: bundle.source_version(source)),
        "installed": read_check(lambda: bundle.installed_kind(bundle.INSTALLED)),
        "instance": read_check(lambda: maintenance.instance_state(home, bundle.INSTALLED)),
        "supervisor": read_check(lambda: maintenance.service_check(home) or "unmanaged"),
        "desktop_registry": read_check(lambda: maintenance.desktop_registry(home) or "local-only"),
    }
    report["apply_ready"] = (
        report["official_source"].get("result") == "0.1.75" and
        report["installed"].get("result") == "pinned official"
        and report["instance"].get("result", {}).get("state") == "quiescent"
        and report["supervisor"]["ok"] and report["desktop_registry"]["ok"]
    )
    if args.api_base:
        base = api.normalize_base(args.api_base)
        report["api_base"] = base
        report["catalog"] = read_check(lambda: api.catalog(base))
        if args.model and report["catalog"]["ok"]:
            report["messages"] = read_check(
                lambda: api.probe(base, api.select_model(report["catalog"]["result"], args.model)))
        else:
            report["messages"] = "skipped"
    results = [value for value in report.values() if isinstance(value, dict) and "ok" in value]
    return report, (0 if all(result["ok"] for result in results) else 1)


def output_path(value, *, manager=False):
    path = value.expanduser()
    output = path.parent.resolve(strict=True) / path.name
    suffix = ".bundle" if manager else ".app"
    if (output.suffix != suffix or output.is_relative_to(PROJECT)
            or output.is_relative_to(bundle.INSTALLED.parent)):
        raise ValueError(f"Build output must be a new {suffix} outside the project and /Applications")
    if os.path.lexists(output):
        raise ValueError("Build output already exists")
    return output


def publish_output(stage, output):
    rename = ctypes.CDLL("/usr/lib/libSystem.B.dylib", use_errno=True).renamex_np
    rename.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint]
    rename.restype = ctypes.c_int
    if rename(os.fsencode(stage), os.fsencode(output), 4):  # RENAME_EXCL
        exc = ctypes.get_errno()
        raise OSError(exc, os.strerror(exc), output)
    bundle.sync_dir(output.parent)


class BuildStepError(RuntimeError):
    def __init__(self, stage, cause):
        super().__init__(str(cause))
        self.diagnostic = {"stage": stage, "code": "failed"}
        if isinstance(cause, api.ProbeError):
            self.diagnostic["code"] = cause.code
            if cause.http_status is not None:
                self.diagnostic["http_status"] = cause.http_status
        elif isinstance(cause, (TimeoutError, socket.timeout, subprocess.TimeoutExpired)):
            self.diagnostic["code"] = "timeout"
        elif stage in ("catalog", "messages") and isinstance(cause, ConnectionError):
            self.diagnostic["code"] = "connection"
        elif stage == "build" and isinstance(cause, FileNotFoundError) and cause.filename == "node":
            self.diagnostic["code"] = "node_missing"


@contextmanager
def build_step(stage):
    try:
        yield
    except (OSError, ValueError, RuntimeError, KeyError, TypeError, AttributeError, sqlite3.Error,
            subprocess.SubprocessError, http.client.HTTPException) as exc:
        raise BuildStepError(stage, exc) from exc


def dispatch(args, home):
    if args.action in ("apply", "rollback"):
        from . import maintenance

    if args.action == "rollback":
        return maintenance.rollback(home, bundle.INSTALLED), 0

    source = args.source.expanduser().absolute()
    if args.action == "check":
        if args.model and not args.api_base:
            raise ValueError("check --model requires --api-base")
        return check(args, home, source)

    if args.action == "apply":
        if bundle.installed_kind(bundle.INSTALLED) != "pinned official":
            raise ValueError("Apply requires the pinned official installation. This installed build is read-only")
        maintenance.quiescent(home, bundle.INSTALLED)
        maintenance.desktop_registry(home)
    manager_home = getattr(args, "manager_home", None)
    with build_step("output"):
        output = output_path(args.output, manager=manager_home is not None) if args.action == "build" else None
    isolated_home = getattr(args, "isolated_home", None)
    with build_step("source"):
        if manager_home is not None and isolated_home is not None:
            raise ValueError("Select one isolated workspace home")
        version = bundle.source_version(source)
        if manager_home is not None and version != "0.1.76":
            raise ValueError("Manager builds require the pinned 0.1.76 source")
        if isolated_home is not None:
            if version != "0.1.76":
                raise ValueError("Isolated CS Escape builds require the pinned 0.1.76 source")
            bundle.validate_isolated_home(isolated_home)
        if version == "0.1.76" and isolated_home is None and manager_home is None:
            raise ValueError("0.1.76 requires --isolated-home for a standalone build")
    with build_step("catalog"):
        base = api.normalize_base(args.api_base)
        ids = api.catalog(base)
    with build_step("selection"):
        model = api.select_model(ids, args.model)
    protocol = {}
    if manager_home is None:
        with build_step("messages"):
            protocol = api.probe(base, model)
    temp_dir = output.parent if output else Path("/private/tmp")
    with tempfile.TemporaryDirectory(prefix=".cs-escape-", dir=temp_dir) as directory:
        stage = Path(directory) / (bundle.APP_NAME if manager_home is None else bundle.WORKSPACE_NAME)
        with build_step("build"):
            identity = bundle.build(source, stage, base, model, manager_home=manager_home,
                                    isolated_home=isolated_home)
        with build_step("smoke"):
            validation = dict(protocol, **smoke.run(stage, model, desktop=manager_home is None))
        if output:
            with build_step("output"):
                publish_output(stage, output)
            return {"status": "built and smoke-tested", "output": str(output),
                    "bundle": identity, "validation": validation}, 0
        result = maintenance.apply(home, bundle.INSTALLED, stage, model, validation)
        return dict(result, validation=validation), 0


def main(*, manager=False):
    if not manager:
        from . import gui, maintenance

        if len(sys.argv) > 1 and sys.argv[1] in gui.COMMANDS:
            return gui.entry(sys.argv[1], sys.argv[2:])
    args = argspec(manager=manager).parse_args()
    os.umask(0o077)
    try:
        bundle.check_platform()
        home = None if manager else maintenance.account_home()
        result, code = dispatch(args, home)
        print(json.dumps(result, indent=2, ensure_ascii=False))
        return code
    except (OSError, ValueError, RuntimeError, KeyError, TypeError, sqlite3.Error,
            subprocess.SubprocessError, http.client.HTTPException) as exc:
        if getattr(args, "manager_home", None) is not None:
            # Manager displays only known codes. Never serialize exception text,
            # subprocess output, or the response that caused the error.
            diagnostic = exc.diagnostic if isinstance(exc, BuildStepError) else {"stage": "setup", "code": "failed"}
            print(json.dumps({"error": diagnostic}))
        else:
            print(f"CS Escape: {exc}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("CS Escape: interrupted", file=sys.stderr)
        return 130
