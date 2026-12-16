"""Keep the accepted CS Escape candidate's synthetic loopback online for GUI review.

start/status/stop operate only on the fixed private acceptance directory. The
server never persists request bodies, credentials, cookies, or conversation text.
"""
import hashlib
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import sys
import time
from urllib.parse import urlsplit

sys.path.insert(0, str(Path(__file__).resolve().parent))
from test_escape_probe import MODEL, reply_stream, tool_stream

SECOND_MODEL = 'test-local-model-alt'
MODELS = (MODEL, SECOND_MODEL)

BASE = Path(os.environ.get('CS_GUI_ACCEPTANCE_ROOT', '/private/tmp/cse-acceptance-gztulvzo')).absolute()
APP = BASE / 'CS Escape Isolated.app'
HOME = BASE / 'home'
STATE = BASE / 'synthetic-gui-status.json'
SERVER_LOG = BASE / 'synthetic-gui-server.log'
DESKTOP_LOG = BASE / 'synthetic-gui-desktop.log'


def settings():
    from csescape import bundle
    config = json.loads((APP / bundle.INSTANCE).read_text())
    if BASE.is_symlink() or BASE.resolve(strict=True) != BASE or BASE.stat().st_uid != os.getuid() or BASE.stat().st_mode & 0o077:
        raise RuntimeError('Expected private canonical acceptance root')
    bundle.validate_isolated_home(config['isolatedHome'])
    if config['isolatedHome'] != str(HOME) or config['model'] != MODEL or 'smokeHome' in config:
        raise RuntimeError('Candidate is not the accepted synthetic isolated workspace')
    if bundle.digest(APP / bundle.CLI) != config['cliSHA256']:
        raise RuntimeError('Candidate executable changed')
    subprocess.run(['/usr/bin/codesign', '--verify', '--deep', '--strict', str(APP)],
                   check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
    target = urlsplit(config['baseURL'])
    if target.scheme != 'http' or target.hostname != '127.0.0.1' or not target.port or target.path:
        raise RuntimeError('Expected canonical synthetic loopback endpoint')
    return target.port


def own_process(pid, name):
    if type(pid) is not int or pid <= 1:
        return False
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    result = subprocess.run(['/bin/ps', '-p', str(pid), '-o', 'command='],
                            capture_output=True, text=True, timeout=5)
    return result.returncode == 0 and result.stdout.strip() == name


def state():
    if not STATE.exists() or STATE.is_symlink() or STATE.stat().st_uid != os.getuid() or STATE.stat().st_mode & 0o077:
        raise RuntimeError('Missing or unsafe synthetic server state')
    return json.loads(STATE.read_text())


def listening(port, pid):
    result = subprocess.run(['/usr/sbin/lsof', '-nP', '-iTCP:' + str(port), '-sTCP:LISTEN', '-Fpn'],
                            capture_output=True, text=True, timeout=5)
    return result.returncode == 0 and {x for x in result.stdout.splitlines() if x.startswith('p')} == {'p' + str(pid)} and 'n127.0.0.1:' + str(port) in result.stdout.splitlines()


def server_name(port):
    # macOS /usr/bin/python3 uses the system Python.app process executable.
    return (f'/Applications/Xcode.app/Contents/Developer/Library/Frameworks/Python3.framework/Versions/3.9/'
            f'Resources/Python.app/Contents/MacOS/Python -I -B {Path(__file__).resolve()} serve {port}')


def create_server(port, *, echo_smoke=False, request_log=None, authorize=None):
    class Handler(BaseHTTPRequestHandler):
        def log_request(self, *args):
            if request_log is not None:
                request_log.append((self.command, self.path))
        def log_message(self, *_):
            pass
        def reply(self, content, kind):
            self.send_response(200)
            self.send_header('Content-Type', kind)
            self.send_header('Content-Length', str(len(content)))
            self.end_headers()
            self.wfile.write(content)
        def do_GET(self):
            if self.path != '/v1/models?limit=100':
                self.send_error(404)
                return
            if authorize and not authorize(self.headers):
                self.send_error(401)
                return
            self.reply(json.dumps({'data': [
                {'id': MODEL, 'display_name': 'Synthetic GUI test A'},
                {'id': SECOND_MODEL, 'display_name': 'Synthetic GUI test B'},
            ], 'has_more': False}).encode(), 'application/json')
        def do_POST(self):
            if self.path not in ('/v1/messages', '/v1/messages/count_tokens'):
                self.send_error(404)
                return
            try:
                length = int(self.headers.get('Content-Length', '-1'))
                if not 0 <= length <= 2 * 1024 * 1024:
                    self.send_error(413)
                    return
                request = json.loads(self.rfile.read(length))
                model = request.get('model')
                if model not in MODELS:
                    self.send_error(400)
                    return
                if self.path.endswith('/count_tokens'):
                    self.reply(b'{"input_tokens":1}', 'application/json')
                elif any(t.get('name') == 'cs_escape_probe' for t in request.get('tools', [])):
                    self.reply(tool_stream(), 'text/event-stream')
                else:
                    # Routing metadata only. Never retain request messages or headers.
                    with (BASE / 'synthetic-model-counts.jsonl').open('a', encoding='utf-8') as audit:
                        audit.write(json.dumps({'model': model}) + '\n')
                    marker = (re.search(r'CS_ESCAPE_SMOKE_OK_[0-9a-f]{16}', json.dumps(request.get('messages')))
                              if echo_smoke else None)
                    text = 'CS_ESCAPE_GUI_SYNTHETIC_A' if model == MODEL else 'CS_ESCAPE_GUI_SYNTHETIC_B'
                    self.reply(reply_stream(text=marker.group() if marker else text, model=model), 'text/event-stream')
            except (ValueError, TypeError, KeyError):
                self.send_error(400)
            except (BrokenPipeError, ConnectionResetError):
                pass
    return ThreadingHTTPServer(('127.0.0.1', port), Handler)


def serve(port):
    os.umask(0o077)
    with create_server(port) as http:
        http.serve_forever(poll_interval=0.2)


def check_health(port):
    conn = HTTPConnection('127.0.0.1', port, timeout=2)
    try:
        conn.request('GET', '/v1/models?limit=100')
        response = conn.getresponse()
        return response.status == 200 and [row['id'] for row in json.loads(response.read())['data']] == list(MODELS)
    finally:
        conn.close()


def start(mode='desktop'):
    os.umask(0o077)
    port = settings()
    if STATE.exists():
        saved = state()
        if saved.get('port') != port or saved.get('model') != MODEL:
            raise RuntimeError('Old synthetic state differs; inspect before replacing it')
        if own_process(saved['pid'], server_name(port)):
            raise RuntimeError('Synthetic GUI server is already running; use status')
        if listening(port, saved['pid']):
            raise RuntimeError('Synthetic port ownership changed; inspect before restarting')
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', port))
    env = {'HOME': str(HOME), 'PATH': '/usr/bin:/bin:/usr/sbin:/sbin', 'TMPDIR': str(HOME / 'tmp'),
           'OPERON_DISABLE_TELEMETRY': '1', 'OPERON_DISABLE_NONESSENTIAL_TRAFFIC': '1',
           'OPERON_DISABLE_WIRE_LIVENESS': '1', 'NO_COLOR': '1',
           'XDG_CONFIG_HOME': str(HOME / 'config'), 'XDG_CACHE_HOME': str(HOME / 'cache'),
           'XDG_DATA_HOME': str(HOME / 'share')}
    for name in ('tmp', 'config', 'cache', 'share'):
        (HOME / name).mkdir(mode=0o700, exist_ok=True)
    env['CS_GUI_ACCEPTANCE_ROOT'] = str(BASE)
    with SERVER_LOG.open('ab') as log:
        server = subprocess.Popen(['/usr/bin/python3', '-I', '-B', str(Path(__file__).resolve()), 'serve', str(port)],
                                  cwd=HOME, env=env, stdout=log, stderr=log, start_new_session=True)
    deadline = time.monotonic() + 8
    while time.monotonic() < deadline and server.poll() is None:
        try:
            if listening(port, server.pid) and check_health(port):
                break
        except (OSError, ValueError):
            pass
        time.sleep(0.15)
    else:
        raise RuntimeError('Synthetic server did not become ready; inspect private server log')
    STATE.write_text(json.dumps({'pid': server.pid, 'port': port, 'model': MODEL}) + '\n')
    if mode == 'browser':
        browser(port, env)
        return
    if mode != 'desktop':
        raise ValueError('Unknown GUI launch mode')
    with DESKTOP_LOG.open('ab') as log:
        desktop = subprocess.Popen([str(APP / 'Contents/MacOS/ClaudeScience')], cwd=HOME, env=env,
                                   stdout=log, stderr=log, start_new_session=True)
    print(json.dumps({'synthetic_service': 'ready', 'desktop_spawned': desktop.poll() is None,
                      'isolated_app': str(APP), 'isolated_home': str(HOME), 'port': port,
                      'server_pid': server.pid, 'desktop_pid': desktop.pid}))


def browser(port, env):
    from csescape import bundle, native
    root = HOME / '.claude-science'
    cli = APP / bundle.CLI
    if (root / 'operon.lock').exists():
        lock = native.record(root)
        if native.process_exists(lock['pid']):
            raise RuntimeError('Existing isolated daemon needs manual review before browser launch')
    # The CLI starts only this candidate's daemon; the browser is never given a direct unauthenticated URL.
    with SERVER_LOG.open('ab') as log:
        subprocess.run([str(cli), 'serve', '--no-browser', '--detached', '--host', '127.0.0.1',
                        '--port', '0', '--sandbox-port', '0'], env=env, cwd=HOME,
                       stdout=log, stderr=log, check=True, timeout=45)
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        try:
            lock, live = native.status(root, APP)
            if live['boot'] == 'serving':
                break
        except (OSError, ValueError, RuntimeError):
            pass
        time.sleep(0.3)
    else:
        raise RuntimeError('Isolated daemon did not reach serving state')
    open_safari(lock, env)


def open_safari(lock, env):
    from csescape import bundle
    from urllib.parse import parse_qs
    cli = APP / bundle.CLI
    result = subprocess.run([str(cli), 'url'], env=env, cwd=HOME,
                            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                            check=True, timeout=10)
    target = result.stdout.decode().strip()
    parsed = urlsplit(target)
    if (parsed.scheme != 'http' or parsed.hostname not in ('127.0.0.1', 'localhost', '::1')
            or parsed.port != lock['port'] or not parse_qs(parsed.query).get('nonce')):
        raise RuntimeError('Candidate CLI did not provide a guarded one-time workspace link')
    safari = Path('/Applications/Safari.app')
    if not safari.is_dir() or not (safari / 'Contents/MacOS/Safari').is_file():
        raise RuntimeError('Expected installed Safari application')
    # LaunchServices is explicitly directed to Safari; it does not ask for
    # Automation permission or change the user's default browser. The native
    # one-use URL lives only in this short-lived child argv, never in logs.
    subprocess.run(['/usr/bin/open', '-a', str(safari), target], env=env, cwd=HOME,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True, timeout=12)
    print(json.dumps({'synthetic_service': 'ready', 'safari_open_requested': True,
                      'isolated_home': str(HOME), 'candidate_daemon_verified': True,
                      'server_pid': state()['pid']}))


def reopen_safari():
    os.umask(0o077)
    port = settings()
    saved = state()
    if saved['port'] != port or saved['model'] != MODEL or not own_process(saved['pid'], server_name(port)) or not listening(port, saved['pid']) or not check_health(port):
        raise RuntimeError('Synthetic API identity changed')
    from csescape import native
    lock, live = native.status(HOME / '.claude-science', APP)
    if live['boot'] != 'serving':
        raise RuntimeError('Candidate daemon is not serving')
    env = {'HOME': str(HOME), 'PATH': '/usr/bin:/bin:/usr/sbin:/sbin', 'TMPDIR': str(HOME / 'tmp')}
    open_safari(lock, env)


def status():
    port = settings()
    saved = state()
    server_ok = (saved['port'] == port and saved['model'] == MODEL and
                 own_process(saved['pid'], server_name(port)) and listening(port, saved['pid']) and check_health(port))
    print(json.dumps({'synthetic_service': 'ready' if server_ok else 'unverified',
                      'isolated_app': str(APP), 'isolated_home': str(HOME), 'port': port}))
    return 0 if server_ok else 1


def stop():
    port = settings()
    saved = state()
    if saved['port'] != port or not own_process(saved['pid'], server_name(port)) or not listening(port, saved['pid']):
        raise RuntimeError('Refusing to stop unverified synthetic service')
    # The service must remain available while a native desktop or daemon may be using it.
    from csescape import native
    root = HOME / '.claude-science'
    if (root / 'operon.lock').exists():
        lock = native.record(root)
        if native.process_exists(lock['pid']):
            native.status(root, APP)  # verify exact isolated executable and daemon identity
            raise RuntimeError('Candidate daemon still running; quit its desktop and stop only its own daemon first')
    os.kill(saved['pid'], signal.SIGTERM)
    print('Synthetic service stop requested; isolated candidate bundle and home retained')


if __name__ == '__main__':
    sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'resources/csescape-runtime'))
    action = sys.argv[1] if len(sys.argv) > 1 else ''
    try:
        if action == 'serve' and len(sys.argv) == 3:
            serve(int(sys.argv[2]))
        elif action == 'start':
            start()
        elif action == 'start-browser':
            start('browser')
        elif action == 'open-safari':
            reopen_safari()
        elif action == 'status':
            raise SystemExit(status())
        elif action == 'stop':
            stop()
        else:
            raise ValueError('Usage: synthetic_gui.py start|status|stop')
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as err:
        print(f'Synthetic GUI: {err}', file=sys.stderr)
        raise SystemExit(1)
