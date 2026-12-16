"""One bounded, synthetic, private CS Escape build and native acceptance attempt.

Run only against the exact installed signed source. Retains private logs and smoke
artifacts so a failed attempt can be inspected without reading account data.
"""
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile
import threading
import time

sys.path.insert(0, str(Path(__file__).resolve().parent))
from test_escape_probe import MODEL, loopback, reply_stream, tool_stream

ROOT = Path(__file__).resolve().parents[1]
ENTRY = ROOT / 'resources/csescape-runtime/cs_escape.py'
MARKER = re.compile(r'CS_ESCAPE_SMOKE_OK_[0-9a-f]{16}')
DEADLINE_SECONDS = 540


def respond(body):
    if any(item.get('name') == 'cs_escape_probe' for item in body.get('tools', [])):
        return tool_stream()
    match = MARKER.search(json.dumps(body))
    return reply_stream(text=match.group() if match else 'OK')


def run():
    folder = Path(tempfile.mkdtemp(dir='/private/tmp', prefix='cse-acceptance-'))
    folder.chmod(0o700)
    home = folder / 'home'
    home.mkdir(mode=0o700)
    marker = home / '.cs-escape-isolated-home'
    marker.write_text('CS Escape isolated home\n')
    marker.chmod(0o600)
    output = folder / 'CS Escape Isolated.app'
    status = folder / 'attempt-status.json'
    logpath = folder / 'build.log'
    print(f'Isolated acceptance directory: {folder}', flush=True)
    with loopback(respond) as (base, requests):
        runtime = str(ENTRY.parent)
        command = f'import sys; sys.path.insert(0, {runtime!r}); from csescape.cli import main; raise SystemExit(main())'
        cmd = ['/usr/bin/python3', '-I', '-B', '-c', command, 'build',
               '--source', '/Applications/Claude Science.app', '--isolated-home', str(home),
               '--output', str(output), '--api-base', base, '--model', MODEL]
        env = {'HOME': str(home), 'PATH': '/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin',
               'TMPDIR': str(folder), 'PYTHONDONTWRITEBYTECODE': '1'}
        timed_out = False
        with logpath.open('wb') as log:
            process = subprocess.Popen(cmd, env=env, cwd=folder, stdout=log,
                                       stderr=subprocess.STDOUT, start_new_session=True)
            try:
                returncode = process.wait(timeout=DEADLINE_SECONDS)
            except subprocess.TimeoutExpired:
                timed_out = True
                process.send_signal(signal.SIGINT)
                try:
                    returncode = process.wait(timeout=20)
                except subprocess.TimeoutExpired:
                    process.terminate()
                    try:
                        returncode = process.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        returncode = process.wait(timeout=5)
    outcome = {'build_exit': returncode, 'deadline_exceeded': timed_out,
               'synthetic_message_requests': len(requests),
               'candidate_exists': output.is_dir(), 'output': str(output) if output.is_dir() else None}
    status.write_text(json.dumps(outcome, indent=2) + '\n')
    print(json.dumps(outcome), flush=True)
    return 0 if returncode == 0 and output.is_dir() and not timed_out else 1


if __name__ == '__main__':
    raise SystemExit(run())
