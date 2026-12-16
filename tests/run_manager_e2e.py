"""Drive a real MyGo macOS app with a private home and synthetic Messages API."""
import argparse
import base64
from collections import Counter
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent))
from test_escape_probe import MODEL
from synthetic_gui import SECOND_MODEL, create_server
import synthetic_gui

REPO = Path(__file__).resolve().parents[1]


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def wait_until(check, timeout, stage):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = check()
        if value:
            return value
        time.sleep(0.25)
    raise RuntimeError(f"Timed out: {stage}")


class Automation:
    def __init__(self, path):
        self.path = path

    def call(self, method, **params):
        with socket.socket(socket.AF_UNIX) as conn:
            conn.settimeout(12)
            conn.connect(str(self.path))
            conn.sendall((json.dumps({'id': 1, 'method': method, 'params': params}) + '\n').encode())
            with conn.makefile('rb') as stream:
                response = json.loads(stream.readline(32 * 1024 * 1024))
        if 'error' in response:
            raise RuntimeError(f"Automation {method}: {response['error']['code']}")
        return response['result']

    def nodes(self, window):
        return self.call('tree', window=window)['nodes']

    def node(self, window, name, by='key'):
        return next((node for node in self.nodes(window) if node.get(by) == name
                     and 'disabled' not in node.get('states', [])), None)

    def press(self, window, name, by='key', timeout=20):
        node = wait_until(lambda: self.node(window, name, by), timeout, name)
        self.call('act', window=window, id=node['id'], action='press')

    def script(self, window, script):
        return self.call('eval', window=window, script=script)['value']

    def capture(self, window, path):
        shot = self.call('capture', window=window)
        require(shot['width'] > 0 and shot['height'] > 0, 'empty window capture')
        path.write_bytes(base64.b64decode(shot['png'], validate=True))


def build_app(root):
    app = root / 'CS Manager E2E.app'
    exe = app / 'Contents/MacOS/CS Manager'
    exe.parent.mkdir(parents=True)
    (app / 'Contents/Resources').mkdir()
    subprocess.run(['go', 'build', '-tags', 'e2e', '-trimpath', '-o', exe, '.'],
                   cwd=REPO, check=True, env=dict(os.environ, GOTOOLCHAIN='local', CGO_ENABLED='1'))
    plist = app / 'Contents/Info.plist'
    shutil.copyfile(REPO / 'resources/manager-Info.plist', plist)
    shutil.copyfile(REPO / 'resources/icon.png', app / 'Contents/Resources/icon.png')
    for key, value in [('CFBundleIdentifier', 'com.cretu.csmanager.local-e2e'),
                       ('CFBundleShortVersionString', (REPO / 'VERSION').read_text().strip())]:
        subprocess.run(['/usr/bin/plutil', '-replace', key, '-string', value, plist], check=True)
    subprocess.run(['/usr/bin/codesign', '--force', '--sign', '-', app], check=True)
    subprocess.run(['/usr/bin/codesign', '--verify', '--deep', '--strict', app], check=True)
    return exe


def web_get(path):
    return f'return await (await fetch({json.dumps(path)}, {{cache: "no-store"}})).json()'


PROJECT = '[data-testid="project-row-link"][aria-label="Open project Example project"]'
NEW_SESSION = '[data-testid="new-session-button"]'
COMPOSER = '[data-testid="composer"]'
EDITOR = '[contenteditable="true"]'
SEND = '[data-testid="send-button"]'
MODEL_MENU = '[data-testid="model-selector"]'
MODEL_OPTION = '[role="menuitemradio"], [role="menuitem"]'
HIT_TEST = '''
  const visible = element => {
    const r = element.getBoundingClientRect();
    const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    return r.width > 0 && r.height > 0 && !!hit && element.contains(hit);
  };
  const findVisible = (selector, root = document) => [...root.querySelectorAll(selector)].find(visible);
'''
ACTIVE_COMPOSER = HIT_TEST + f'''
  const editor = findVisible({json.dumps(COMPOSER + ' ' + EDITOR)});
  const composer = editor?.closest({json.dumps(COMPOSER)});
'''


def click(client, page, selector, label=None):
    script = HIT_TEST + '''
      const button = [...document.querySelectorAll(SELECTOR)].find(el =>
        visible(el) && !el.disabled && el.getAttribute('aria-disabled') !== 'true' &&
        (LABEL === null || el.textContent.trim().startsWith(LABEL)));
      if (!button) return false;
      button.click();
      return true;
    '''.replace('SELECTOR', json.dumps(selector)).replace('LABEL', json.dumps(label))
    wait_until(lambda: client.script(page, script), 20, label or selector)


def verify_conversation(client, page, root, report):
    models = client.script(page, web_get('/api/models'))
    require(models['default_model_id'] == MODEL and
            {m['id'] for m in models['models']['anthropic']} == {MODEL, SECOND_MODEL},
            'WebView did not see both synthetic models')
    click(client, page, PROJECT)
    click(client, page, NEW_SESSION)
    audit = root / 'synthetic-model-counts.jsonl'
    session_path = None

    for model, suffix in [(MODEL, 'A'), (SECOND_MODEL, 'B')]:
        if suffix == 'B':
            wait_until(lambda: client.script(page, ACTIVE_COMPOSER + f'''
              const trigger = composer && findVisible({json.dumps(f'button{MODEL_MENU}, {MODEL_MENU} button')}, composer);
              if (!trigger || trigger.disabled) return false;
              trigger.click();
              return true;
            '''), 20, 'active composer model menu')
            try:
                click(client, page, MODEL_OPTION, 'Synthetic GUI test B')
            except RuntimeError:
                client.capture(page, root / 'model-picker.png')
                raise
        label = json.dumps('Synthetic GUI test ' + suffix)
        wait_until(lambda: client.script(page, ACTIVE_COMPOSER + f'''
          return composer?.querySelector({json.dumps(MODEL_MENU)})?.textContent.includes({label}) === true;
        '''), 20, f'active composer model {suffix}')
        offset = audit.stat().st_size if audit.exists() else 0
        request = f'Synthetic Manager test {suffix} {uuid4().hex}'
        wait_until(lambda: client.script(page, ACTIVE_COMPOSER + f'''
          if (!editor) return false;
          editor.focus();
          return document.execCommand('insertText', false, {json.dumps(request)});
        '''), 20, 'workspace composer input')
        wait_until(lambda: client.script(page, ACTIVE_COMPOSER + f'''
          const send = composer && findVisible({json.dumps(SEND)}, composer);
          const selection = composer?.querySelector({json.dumps(MODEL_MENU)});
          if (!send || send.disabled || !selection?.textContent.includes({label})) return false;
          send.click();
          return true;
        '''), 20, f'send from active composer for model {suffix}')
        marker = json.dumps('CS_ESCAPE_GUI_SYNTHETIC_' + suffix)
        try:
            wait_until(lambda: client.script(page, ACTIVE_COMPOSER + f'''
              return document.body.innerText.includes({marker}) && !!editor;
            '''), 70, f'visible reply and restored composer for model {suffix}')
        except RuntimeError:
            client.capture(page, root / f'conversation-{suffix.lower()}-timeout.png')
            raise
        with audit.open('rb') as stream:
            stream.seek(offset)
            counts = Counter(json.loads(line)['model'] for line in stream)
        require(set(counts) == {model}, 'actual inference requests used an unexpected model')
        path = client.script(page, 'location.pathname')
        if session_path is None:
            session_path = path
        else:
            require(session_path == path and client.script(page,
                    "document.body.innerText.includes('CS_ESCAPE_GUI_SYNTHETIC_A')"),
                    'second turn did not stay in the same visible conversation')
        client.capture(page, root / f'conversation-{suffix.lower()}.png')
    report.update(webview_messages='passed', same_frame_two_model_routing='passed')


def run(root, source, catalog_only=False, compact_dark=False, inspect_installed=False, entries=False):
    from csescape import bundle, native

    if not catalog_only:
        bundle.official(source, manager=True)
    exe = build_app(root)
    home = root / 'home'
    home.mkdir(mode=0o700)
    tmp = root / 'tmp'
    tmp.mkdir(mode=0o700)
    sock = root / 'manager.sock'
    data = root / 'support/escape-workspace/home'
    runtime = data.parent / 'builds/current' / bundle.WORKSPACE_NAME
    daemon_root = data / '.claude-science'
    env = {'PATH': '/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin',
           'HOME': str(home), 'TMPDIR': str(tmp), 'LANG': 'en_US.UTF-8',
           'CS_MANAGER_E2E_ROOT': str(root), 'CS_MANAGER_E2E_SOURCE': str(source),
           'MYGO_AUTOMATION': str(sock)}
    if entries:
        env['CS_MANAGER_E2E_ENTRIES']='1'
    if inspect_installed or not catalog_only:
        env['CS_MANAGER_E2E_INSPECT_INSTALLED'] = '1'
        env['CFFIXED_USER_HOME'] = str(home)
    old_app = os.environ.get('CS_TEST_OFFICIAL_UPGRADE_FROM') if os.environ.get('CS_MANAGER_E2E_LIVE_FEED') == '1' else None
    if old_app and inspect_installed:
        apps = home / 'Applications'
        apps.mkdir(mode=0o700)
        subprocess.run(['/usr/bin/ditto', old_app, apps / 'CS Archive.app'], check=True)
    if os.environ.get('CS_MANAGER_E2E_LIVE_FEED') == '1':
        env['CS_MANAGER_E2E_LIVE_FEED'] = '1'
    if compact_dark:
        env['CS_MANAGER_E2E_COMPACT_DARK'] = '1'
    synthetic_gui.BASE = root
    requests = []
    allowed = ('GET', '/v1/models?limit=100')
    secret = 'fixture-' + uuid4().hex
    auth = []

    def authorize(headers):
        bearer, key = headers.get('Authorization'), headers.get('X-Api-Key')
        if bearer is None and key is None:
            auth.append('anonymous')
            return len(auth) == 1
        if bearer == 'Bearer ' + secret and key is None:
            auth.append('bearer')
            return True
        if bearer is None and key == secret:
            auth.append('x-api-key')
            return True
        auth.append('invalid')
        return False

    with create_server(0, request_log=requests, authorize=authorize if catalog_only else None) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        with (root / 'manager.log').open('wb') as log:
            proc = subprocess.Popen([exe], cwd=root, env=env, stdout=log, stderr=log)
        try:
            client = Automation(sock)
            wait_until(lambda: sock.is_socket(), 25, 'Manager automation socket')

            def window(kind):
                require(proc.poll() is None, 'Manager exited during the test')
                return next((w['id'] for w in client.call('windows')['windows'] if w['kind'] == kind), None)

            manager = wait_until(lambda: window('content'), 20, 'Manager main window')
            wait_until(lambda: client.node(manager, 'workspace-source'), 20, 'installation scan')
            bounds = next(w for w in client.call('windows')['windows'] if w['id'] == manager)['bounds']
            if compact_dark:
                require((bounds['width'], bounds['height']) == (690, 480), 'unexpected minimum size')
            def feed_ready():
                return not any(n.get('label') == '正在检查更新…' for n in client.nodes(manager))
            wait_until(feed_ready, 25, 'release check')
            client.capture(manager, root / 'manager-official.png')
            if old_app and inspect_installed:
                client.press(manager, 'version-select')
                client.capture(manager, root / 'manager-versions.png')
                client.press(manager, '0.1.75', by='label')
                wait_until(lambda: (client.node(manager, 'version-select') or {}).get('value') == '0.1.75' and feed_ready(), 30, 'older app selected')
                client.capture(manager, root / 'manager-upgrade.png')
                require(client.node(manager, 'install') and client.node(manager, 'install')['label']=='升级安装', 'missing update prompt')
                client.press(manager, 'version-select')
                client.press(manager, '0.1.76', by='label')
                wait_until(lambda: (client.node(manager, 'version-select') or {}).get('value') == '0.1.76' and feed_ready(), 30, 'current app selected')
                require(not client.node(manager, 'install'), 'current app prompted for update')

            require(not any(n.get('label') in ('API Key','模型配置','服务地址','本机连接诊断') for n in client.nodes(manager)), 'model information leaked into original mode')
            for label in ['检查管理器更新', '检查版本', '选择应用…', '启动 APP', '启动网页端']:
                require(any(n.get('label') == label and n['bounds']['height'] > 0
                            for n in client.nodes(manager)), 'missing launcher control: ' + label)
            if not inspect_installed and catalog_only:
                require(client.node(manager, 'install') and not client.node(manager, 'workspace-window') and
                        not client.node(manager, 'workspace-browser'), 'missing installation not guided')
            else:
                require(client.node(manager, 'workspace-window') and client.node(manager, 'workspace-browser'), 'installed build not ready')
            client.press(manager, '自定义模型', by='label')
            client.press(manager, '本机连接诊断', by='label')
            wait_until(lambda: client.node(manager, '返回启动页', by='label'), 10, 'diagnostic page')
            client.capture(manager, root / 'manager-diagnostics.png')
            client.press(manager, '返回启动页', by='label')
            endpoint = wait_until(lambda: client.node(manager, 'workspace-endpoint'), 15, 'API field')
            client.capture(manager, root / 'manager-local-setup.png')
            client.call('act', window=manager, id=endpoint['id'], action='setValue',
                        text=f'http://127.0.0.1:{server.server_port}')
            client.press(manager, 'workspace-catalog')
            wait_until(lambda: client.node(manager, 'workspace-model'), 20, 'model list')
            client.capture(manager, root / 'manager-models.png')
            require(requests == [allowed], 'catalog discovery sent an unexpected request')
            if catalog_only:
                client.press(manager, 'workspace-model')
                client.press(manager, SECOND_MODEL, by='label')
                require(requests == [allowed], 'model selection sent a provider request')
                wait_until(lambda: client.node(manager, 'workspace-model').get('value') == SECOND_MODEL, 5, 'second model')
                client.capture(manager, root / 'manager-selection.png')

                def enter_key(value):
                    field = next(n for n in client.nodes(manager) if n.get('key', '').startswith('workspace-key-'))
                    require('password' in field['states'], 'key field is unprotected')
                    client.call('act', window=manager, id=field['id'], action='setValue', text=value)
                    require(secret not in json.dumps(client.nodes(manager)), 'accessibility tree leaked key')
                    wait_until(lambda: not client.node(manager, 'workspace-model'), 5, 'reset after editing key')

                enter_key('invalid')
                client.press(manager, 'workspace-catalog')
                wait_until(lambda: any('401' in n.get('label', '') for n in client.nodes(manager)), 10, '401 notice')
                client.capture(manager, root / 'manager-unauthorized.png')
                enter_key(secret)
                for mode in ['bearer', 'x-api-key']:
                    if mode == 'x-api-key':
                        client.press(manager, 'workspace-auth')
                        client.press(manager, mode, by='label')
                        wait_until(lambda: client.node(manager, 'workspace-auth').get('value') == mode and
                                   not client.node(manager, 'workspace-model'), 5, 'reset after auth change')
                    client.press(manager, 'workspace-catalog')
                    wait_until(lambda: client.node(manager, 'workspace-model'), 10, 'authenticated catalog')
                    require(auth[-1] == mode, 'wrong auth mode')
                    require(not client.node(manager, 'workspace-window'), 'key would be dropped during launch')
                    client.press(manager, 'workspace-model')
                    client.press(manager, SECOND_MODEL, by='label')
                    wait_until(lambda: client.node(manager, 'workspace-model').get('value') == SECOND_MODEL,
                               5, 'authenticated model selection')
                    require(secret not in json.dumps(client.nodes(manager)), 'key was exposed')
                    client.capture(manager, root / ('manager-' + mode + '.png'))
                client.call('act', window=manager, id=client.node(manager, 'workspace-endpoint')['id'],
                            action='setValue', text=f'http://localhost:{server.server_port}/v1')
                client.press(manager, 'workspace-catalog')
                wait_until(lambda: any('401' in n.get('label', '') for n in client.nodes(manager)), 10, 'new endpoint')
                require(auth == ['anonymous', 'invalid', 'bearer', 'x-api-key', 'anonymous'], 'wrong auth sequence')
                require(requests == [allowed] * len(auth), 'unexpected provider requests')
                for path in [root / 'manager.log', *(root / 'support').rglob('*.json'), *home.rglob('*.json')]:
                    require(secret.encode() not in path.read_bytes(), 'secret stored on disk')
                report = {'native_ui': 'passed', 'window_size': [bounds['width'], bounds['height']],
                          'expanded_launcher': 'passed', 'diagnostic_navigation': 'passed',
                          'catalog_selection_only_get': 'passed', 'masked_input': 'passed', 'key_reset': 'passed',
                          'authorization_sequence': auth, 'provider_requests': requests}
                (root / 'validation.json').write_text(json.dumps(report, indent=2) + '\n')
                print(json.dumps(report), flush=True)
                return
            client.press(manager, 'workspace-window')
            page = wait_until(lambda: window('page'), 210, 'prepared MyGo workspace window')
            lock, _ = native.status(daemon_root, runtime)

            if entries:
                wait_until(lambda: any(n.get('label') == 'APP 运行中' and 'disabled' in n.get('states',[]) for n in client.nodes(manager)) and
                           not client.node(manager, 'workspace-window') and client.node(manager, 'workspace-browser'),
                           10, 'independent APP state')
                client.capture(manager, root / 'app-open.png')
                name = 'Claude Science · 自定义模型 · ' + str(lock['port'])
                ego = '/Applications/ego lite.app/Contents/Frameworks/ego Framework.framework/Versions/Current/Helpers/ego-browser'
                def browser(script):
                    return subprocess.run([ego, 'nodejs'], text=True, input='const name = '+json.dumps(name)+';\n'+script,
                                          stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=30, check=True).stdout
                require('CS_FRESH' in browser('if (!(await listTaskSpaces()).some(s=>s.name===name)) console.log("CS_FRESH")'), 'existing browser space')
                try:
                    client.press(manager, 'workspace-browser')
                    wait_until(lambda: any(n.get('label') == '网页端运行中' and 'disabled' in n.get('states',[]) for n in client.nodes(manager)),
                               45, 'live browser tab')
                    require(not client.node(manager, 'workspace-window'), 'APP duplicate enabled')
                    client.capture(manager, root / 'both-open.png')
                    result = browser("""
                        const task=await useTaskSpace(name);
                        const page=task.page('p1');
                        const tabs=await task.tabs();
                        if (tabs.filter(t=>t.label).length===1 && new URL(await page.url()).port===String("""+str(lock['port'])+""")) console.log("CS_TAB_OK");
                    """)
                    require('CS_TAB_OK' in result, 'wrong browser port or duplicate')
                finally:
                    browser("""if((await listTaskSpaces()).some(s=>s.name===name && s.ownership!=='user' && s.ownership!=='agentDelegatedToUser')) {
                        const task=await useTaskSpace(name); await task.finish({keep:[]});
                    }""")
                wait_until(lambda: client.node(manager, 'workspace-browser'), 15, 'web re-enabled')
                require(not client.node(manager, 'workspace-window'), 'closing web unlocked APP')
                client.press(manager, '停止后台', by='label')
                client.press(manager, '确认停止', by='label')
                wait_until(lambda: not (daemon_root/'operon.lock').exists() and not window('page')
                           and client.node(manager, 'workspace-window') and client.node(manager, 'workspace-browser'),
                           50, 'stopped launch actions')
                client.capture(manager, root / 'stopped.png')
                require(all(r==allowed for r in requests), 'unexpected model request')
                report={'isolated_native_app_window':'passed','ego_tab_same_port':'passed',
                        'independent_launch_lockout':'passed','enabled_after_closing_tab':'passed','stop':'passed'}
                (root/'validation.json').write_text(json.dumps(report,indent=2)+'\n')
                print(json.dumps(report),flush=True)
                return

            page_state = {}

            def projects_ready():
                try:
                    state = client.script(page, '''return {
                      loopback: ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname),
                      launchQueryPresent: new URLSearchParams(location.search).has('nonce'),
                      projectsVisible: /Projects/.test(document.body?.innerText ?? ''),
                      exampleVisible: !!document.querySelector('[data-testid="project-row-link"]')
                        ?.getClientRects().length,
                      signInVisible: /Sign in/i.test(document.body?.innerText ?? ''),
                      ready: document.readyState
                    }''')
                except (RuntimeError, TimeoutError, socket.timeout) as exc:
                    page_state.update(evaluation=type(exc).__name__)
                    return False
                page_state.clear()
                page_state.update(state)
                return (state['loopback'] and not state['launchQueryPresent'] and
                        state['projectsVisible'] and state['exampleVisible'])

            try:
                wait_until(projects_ready, 40, 'native nonce exchange and Projects rendering')
            except RuntimeError:
                print(json.dumps(page_state, sort_keys=True), flush=True)
                raise
            client.capture(page, root / 'projects.png')
            report = {'native_ui': 'passed', 'catalog': 'passed', 'projects': 'passed'}
            require(set(requests) == {allowed}, 'first launch sent an automatic model request')
            report['first_launch_catalog_only'] = 'passed'
            verify_conversation(client, page, root, report)
            default_model = client.script(page, web_get('/api/models'))['default_model_id']

            client.press(manager, '停止后台', by='label')
            client.press(manager, '确认停止', by='label')
            wait_until(lambda: not (daemon_root / 'operon.lock').exists() and not window('page'),
                       40, 'stop from Manager')
            before_restart = len(requests)
            client.press(manager, 'workspace-window')
            page = wait_until(lambda: window('page'), 60, 'reopen from Manager')
            wait_until(projects_ready, 40, 'Projects after restart')
            require(all(row == allowed for row in requests[before_restart:]), 'restart sent an automatic model request')
            restarted, _ = native.status(daemon_root, runtime)
            require(restarted['started_at'] != lock['started_at'], 'Manager did not start a new daemon generation')
            require(client.script(page, web_get('/api/models'))['default_model_id'] == default_model,
                    'workspace default model did not survive restart')
            client.press(manager, '停止后台', by='label')
            client.press(manager, '确认停止', by='label')
            wait_until(lambda: not (daemon_root / 'operon.lock').exists() and not window('page'),
                       40, 'final stop from Manager')
            client.capture(manager, root / 'manager.png')
            report.update(stop='passed', restart='passed', model_persistence='passed')
            (root / 'validation.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
            print(json.dumps(report, ensure_ascii=False), flush=True)
        finally:
            try:
                if (daemon_root / 'operon.lock').exists():
                    lock, _ = native.status(daemon_root, runtime, idle=True)
                    session = native.Session(daemon_root, lock)
                    require(session.raw('POST', '/daemon/shutdown', b'',
                                        {'x-release-generation': lock['started_at']})[0] == 200,
                            'isolated test daemon did not accept shutdown')
                    wait_until(lambda: not native.process_exists(lock['pid']), 20, 'test daemon shutdown')
            finally:
                try:
                    if proc.poll() is None:
                        proc.terminate()
                        proc.wait(timeout=15)
                finally:
                    server.shutdown()
                    thread.join(timeout=5)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--source', type=Path, default=Path('/Applications/Claude Science.app'))
    parser.add_argument('--catalog-only', action='store_true', help='Verify mode selection and model discovery without launching CS')
    parser.add_argument('--compact-dark', action='store_true', help='Check the minimum window in dark mode')
    parser.add_argument('--inspect-installed', action='store_true', help='Show the detected installation in catalog screenshots')
    parser.add_argument('--entries', action='store_true', help='Verify native window and Ego Lite lifecycle with isolated data')
    args = parser.parse_args()
    if args.entries and args.catalog_only:
        parser.error('--entries and --catalog-only are separate tests')
    if (args.compact_dark or args.inspect_installed) and not args.catalog_only:
        parser.error('Use --catalog-only with --compact-dark or --inspect-installed')
    os.umask(0o077)
    root = Path(tempfile.mkdtemp(prefix='csm-e2e-', dir='/private/tmp'))
    print(f'Private E2E evidence: {root}', flush=True)
    run(root, args.source.absolute(), args.catalog_only, args.compact_dark, args.inspect_installed, args.entries)


if __name__ == '__main__':
    main()
