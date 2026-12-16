"""Coordinate the verified magpie CS registration without touching the model service."""
import json
import os
from pathlib import Path
import time

from . import api, bundle, maintenance, native
from .gui import GuiError

MAGPIE = Path("/Applications/magpie.app")
MAGPIE_CODES = frozenset({
    "fe2a2350b3e7048c31d9378bc8c01d1dba523ad7",
    "cbecf67a75095cb7b8ea3cebac9abe8e689593a8",  # macOS arm64 0.1.5297
})
MAGPIE_TEAM = "LY7MVTUDZG"
BASE = "http://127.0.0.1:3425"
PORT = 8000


def api_process():
    try:
        bundle.run("/usr/bin/codesign", "--verify", "--strict", MAGPIE)
        detail = bundle.run("/usr/bin/codesign", "-dvvv", MAGPIE).stderr.decode().splitlines()
        if ("Identifier=com.yetone.magpie" not in detail or f"TeamIdentifier={MAGPIE_TEAM}" not in detail
                or not any(f"CDHash={code}" in detail for code in MAGPIE_CODES)):
            raise ValueError("Unverified magpie version")
        listeners = bundle.run("/usr/sbin/lsof", "-nP", "-iTCP:3425", "-sTCP:LISTEN", "-Fp").stdout
        owner, = set(line[1:] for line in listeners.splitlines() if line.startswith(b"p"))
        pid = int(owner)
        native.process_executable(pid, MAGPIE / "Contents/MacOS/magpie", 3425)
        return pid
    except (OSError, ValueError, RuntimeError):
        raise GuiError("keeper_unverified", "The magpie API listener or signed keeper version could not be verified") from None


class Keeper:
    def __init__(self, home, *, report=None):
        self.report = report
        self.folder = home / ".config/magpie"
        self.marker = self.folder / "claude-science.json"
        self.saved = self.folder / ".cs-escape-claude-science-parked.json"

    def read(self):
        active = os.path.lexists(self.marker)
        parked = os.path.lexists(self.saved)
        if active and parked:
            raise GuiError("keeper_ambiguous", "Both active and parked magpie registrations exist")
        if not (active or parked):
            return "none", None
        try:
            maintenance.validate_dir(self.folder)
            path = self.marker if active else self.saved
            native.owned_regular(path)
            if path.stat().st_size > 4096:
                raise ValueError("Oversize registration")
            value = json.loads(path.read_bytes())
            if (not isinstance(value, dict) or set(value) != {"url", "pid", "port"}
                    or value["url"] != BASE or type(value["port"]) is not int or value["port"] != PORT
                    or type(value["pid"]) is not int or value["pid"] < 2):
                raise ValueError("Unverified registration")
        except (OSError, ValueError, TypeError):
            raise GuiError("keeper_unverified", "The magpie CS registration did not match the supported format") from None
        return ("active" if active else "parked"), value

    def verify_active(self, lock):
        if lock is None:
            raise GuiError("keeper_target_unknown", "The active magpie registration has no verified Claude Science daemon")
        state, row = self.read()
        if state != "active" or (row["pid"], row["port"]) != (lock["pid"], lock["port"]):
            raise GuiError("keeper_target_unknown", "The magpie registration does not identify the same live daemon")
        fingerprint = api_process()
        if fingerprint == lock["pid"]:
            raise GuiError("keeper_target_unknown", "The model API and Claude Science are not separate verified processes")
        return fingerprint, row

    def park(self, lock, recheck):
        fingerprint, row = self.verify_active(lock)
        if recheck() != lock or self.read() != ("active", row):
            raise GuiError("keeper_target_unknown", "The magpie registration changed before maintenance")
        maintenance.rename_exclusive(self.marker, self.saved)
        # The pinned keeper polls this registration every ten seconds.
        time.sleep(12)
        if self.read() != ("parked", row) or api_process() != fingerprint:
            raise GuiError("keeper_changed", "The magpie API or registration changed while waiting for the keeper")
        return fingerprint

    def restore(self, lock, escape_base, expected_api=None):
        state, row = self.read()
        if state != "parked" or escape_base != BASE:
            return False
        if self.report is not None:
            self.report("restore_keeper")
        if lock["port"] != PORT:
            raise GuiError("keeper_target_unknown", "The Escape daemon is on a different port from the saved magpie registration")
        api_pid = api_process()
        if api_pid == lock["pid"] or (expected_api is not None and api_pid != expected_api):
            raise GuiError("keeper_changed", "The magpie API changed before keeper restoration")
        if self.read() != ("parked", row):
            raise GuiError("keeper_changed", "The magpie registration changed before restoration")
        maintenance.write_json(self.saved, dict(row, pid=lock["pid"]))
        maintenance.rename_exclusive(self.saved, self.marker)
        if self.read() != ("active", dict(row, pid=lock["pid"])) or api_process() != api_pid:
            raise GuiError("keeper_changed", "The restored magpie keeper or model API could not be verified")
        return True
