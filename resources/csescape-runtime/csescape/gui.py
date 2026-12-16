"""Machine-readable backend for switching the installed Claude Science application."""
import argparse
import http.client
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys

from . import api, bundle, maintenance, progress

COMMANDS = ("gui-status", "gui-test", "gui-switch")
FAILURES = (OSError, ValueError, RuntimeError, KeyError, TypeError, sqlite3.Error,
            subprocess.SubprocessError, http.client.HTTPException)


class GuiError(ValueError):
    def __init__(self, code, message, fields=None):
        super().__init__(message)
        self.code = code
        self.fields = fields or {}


class Parser(argparse.ArgumentParser):
    def error(self, message):
        # argparse errors can quote arbitrary user input, including credentials.
        raise GuiError("invalid_arguments", "Invalid GUI backend arguments")


def parse(command, argv):
    parser = Parser(prog=command, add_help=False)
    if command in ("gui-test", "gui-switch"):
        parser.add_argument("--api-base", required=command == "gui-test")
        parser.add_argument("--model")
    if command == "gui-switch":
        parser.add_argument("--mode", choices=("native", "escape"), required=True)
        parser.add_argument("--source", type=Path)
    return parser.parse_args(argv)


def endpoint(raw):
    try:
        return api.normalize_base(raw)
    except ValueError:
        raise GuiError("invalid_endpoint", "Enter a credential-free HTTP loopback address with an optional /v1 suffix") from None


def model_test(raw, model=None):
    base = endpoint(raw)
    try:
        models = api.catalog(base)
    except FAILURES:
        raise GuiError("catalog_failed", "Could not read a complete Anthropic model catalog at the loopback address") from None
    result = {"api_base": base, "models": models, "messages": None}
    if model is not None:
        if model not in models:
            raise GuiError("model_unavailable", "The selected model ID is absent from the API catalog", result)
        try:
            result["messages"] = api.probe(base, model)
        except FAILURES:
            raise GuiError("messages_failed", "The selected model did not complete the streaming tool round trip", result) from None
    return result


def entry(command, argv):
    from . import modes
    os.umask(0o077)
    switching = command == "gui-switch"
    if switching:
        progress.emit("preflight")
    try:
        args = parse(command, argv)
        bundle.check_platform()
        if command == "gui-test":
            result = model_test(args.api_base, args.model)
        else:
            home = maintenance.account_home()
            if command == "gui-status":
                result = modes.Controller(home, bundle.INSTALLED).status()
            else:
                result = modes.Controller(home, bundle.INSTALLED, report=progress.emit).switch(
                    args.mode, args.api_base, args.model, args.source)
        payload, code = {"ok": True, **result}, 0
    except GuiError as exc:
        payload, code = {"ok": False, "error": {"code": exc.code, "message": str(exc)}, **exc.fields}, 1
    except KeyboardInterrupt:
        payload, code = {"ok": False, "error": {"code": "interrupted",
                                                "message": "GUI operation was interrupted"}}, 130
    except Exception:
        # Keep the GUI protocol intact even for unexpected local parse errors.
        payload, code = {"ok": False, "error": {"code": "backend_failed",
                                                "message": "Could not verify or complete the local operation"}}, 1
    print(json.dumps(payload, ensure_ascii=False, allow_nan=False, separators=(",", ":")))
    if switching:
        progress.emit("verified" if code == 0 and progress.verified(result, args.mode) else "failed")
    return code
