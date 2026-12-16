"""Content-free JSON Lines events for the GUI switch subprocess."""
import json
import sys

STAGES = frozenset({
    "preflight", "recover_interrupted", "check_catalog", "test_model",
    "reuse_bundle", "build_bundle", "smoke_test", "stage_bundle", "backup_app",
    "pause_keeper", "quit_desktop", "stop_daemon", "snapshot_data",
    "exchange_bundle", "relaunch", "verify_launch", "restore_keeper",
    "reopen_desktop", "resume_launch", "no_change", "restore_previous",
    "verify_result", "verified", "failed",
})
UNVERIFIED = frozenset({
    "launch_unverified", "recovery_required", "daemon_unknown",
    "verification_failed", "unknown_installation", "status_failed",
})


def emit(stage):
    if stage not in STAGES:
        return
    event = {"type": "cs_escape_progress", "stage": stage}
    try:
        print(json.dumps(event, separators=(",", ":")), file=sys.stderr, flush=True)
    except (OSError, ValueError):
        # Loss of the progress reader must not affect a switch in flight.
        pass


def verified(result, mode):
    return result.get("mode") == mode and result.get("blocked_code") not in UNVERIFIED
