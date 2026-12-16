"""Legacy standalone desktop build and smoke. Excluded from CS Manager."""
import json
from pathlib import Path
import plistlib
import re
import struct
import subprocess
import time

from . import bundle, native, patches
from .patches import LOCAL as local, once, sha

DESKTOP = Path("Contents/MacOS/ClaudeScience")
FRAMEWORK_BINARY = Path("Contents/Frameworks/Electron Framework.framework/Versions/A/Electron Framework")
FRAMEWORK_HASH = {
    False: "0801565c0cfa372fa9ccbea9a4f530005d6266f0704c67b64fea858c54080dd8",
    True: "d4f72c266f83aeb670cbc308c28c4e5d8f088fe502a6b6a6b69108171551ab64",
}


def asar_read(data):
    size = struct.unpack_from('<I', data, 12)[0]
    header_bytes = data[16:16+size]
    header = json.loads(header_bytes)
    base = 8 + struct.unpack_from('<I', data, 4)[0]
    files = {}
    def walk(node, prefix=''):
        for name, entry in node['files'].items():
            key = prefix + name
            if 'files' in entry: walk(entry, key + '/')
            else:
                if 'link' in entry or entry.get('unpacked'): raise ValueError('Unexpected ASAR special entry')
                payload = data[base+int(entry['offset']):base+int(entry['offset'])+entry['size']]
                integrity = entry['integrity']
                if len(payload) != entry['size'] or sha(payload) != integrity['hash']: raise ValueError('ASAR file integrity mismatch')
                block = integrity['blockSize']
                if [sha(payload[i:i+block]) for i in range(0,len(payload),block)] != integrity['blocks']:
                    raise ValueError('ASAR block integrity mismatch')
                files[key] = payload
    walk(header)
    return files, header_bytes

def asar_pack(files):
    header = {'files': {}}; payload = bytearray()
    for name, content in files.items():
        parts = name.split('/'); node = header
        for part in parts[:-1]: node = node['files'].setdefault(part, {'files': {}})
        block = 4194304
        node['files'][parts[-1]] = {'size': len(content), 'offset': str(len(payload)),
            'integrity': {'algorithm': 'SHA256', 'hash': sha(content), 'blockSize': block,
                          'blocks': [sha(content[i:i+block]) for i in range(0,len(content),block)]}}
        payload.extend(content)
    raw = json.dumps(header, separators=(',', ':'), ensure_ascii=False).encode()
    string = struct.pack('<I', len(raw)) + raw
    string += b'\0' * ((-len(string)) % 4)
    pickle = struct.pack('<I', len(string)) + string
    return struct.pack('<II',4,len(pickle)) + pickle + payload, raw


def desktop(files):
    main = files['main.js'].decode()
    main = once(main, '  shell,\n} = require("electron");', '  shell,\n} = require("electron");\nconst csRelease = require(require("path").join(process.resourcesPath,"release-bootstrap.cjs"));\ncsRelease.configure();')
    main = once(main, 'function trustedHome() {', 'function trustedHome() {\n  if (process.env.CS_LOCAL_MODE === "1") return process.env.CS_LOCAL_HOME;')
    main = once(main, '  return detector.detect();', '''  const result = await detector.detect();
  if (process.env.CS_LOCAL_MODE === "1") {
    if (result.dataDir !== path.join(trustedHome(), '.claude-science') || result.stale) throw Error('Unexpected instance root or stale lock');
    if (result.daemon) {
      if (!result.daemon.statusOk || !cliStillTrusted()) throw Error('Daemon status or signature mismatch');
      csRelease.verifyProcess(result.daemon.pid, result.daemon.port, result.dataDir, result.daemon.startedAt);
    }
  }
  return result;''')
    boot = '      const detection = await detectNow();\n      if (takeoverVouchedCli) {'
    main = once(main, boot, '''      let detection = await detectNow();
      if (process.env.CS_LOCAL_MODE === "1" && !detection.daemon) {
        await execHiddenCli(["serve", "--no-browser", "--detached"], { timeoutMs: 45000 });
        detection = await detectNow();
        if (!detection.daemon) throw Error("The protected local daemon did not start");
      }
      if (takeoverVouchedCli) {''')
    main = once(main, 'if (verdict.kind === "follow") {', '''if (verdict.kind === "follow") {
        if (process.env.CS_LOCAL_MODE === "1") csRelease.verifyProcess(verdict.daemon.pid, verdict.daemon.port, detection.dataDir, verdict.daemon.startedAt);''')
    main = once(main, '  stopAdoptWatch();\n  stripTakingOver', '''  if (process.env.CS_LOCAL_MODE === "1") {
    const current = await detectNow();
    if (current.daemon?.activeFrames !== 0 || current.daemon.activeConversations !== 0 || current.daemon.boot !== "serving" || current.daemon.port !== daemon.port || current.daemon.pid !== daemon.pid || current.daemon.startedAt !== daemon.startedAt || current.dataDir !== detection.dataDir || cutover.takeoverGate(current.daemon,current.serviceUnits).kind !== gate.kind) throw Error('Takeover target changed');
  }
  stopAdoptWatch();
  stripTakingOver''')
    anchor = '    await execHiddenCli(["stop", "--data-dir", detection.dataDir], {\n'
    main = once(main, anchor, anchor + '      expectedGeneration: daemon.startedAt,\n')
    anchor = 'function execHiddenCli(args, opts) {'
    i = main.index(anchor); j = main.index('    delete env.SSLKEYLOGFILE;', i)
    main = main[:j] + '    if (opts?.expectedGeneration) env.CS_STOP_GENERATION = opts.expectedGeneration;\n' + main[j:]
    for name in ['bakedAppUpdateFeed','resolvedAppUpdateFeed','ensureAppUpdater']:
        hook = 'function '+name+'() {'
        main = once(main, hook, hook+'\n  if ('+local+') '+ ('throw Error("Local release updates disabled");' if name == 'ensureAppUpdater' else 'return null;'))
    main = once(main, '    INTEGRITY_ERROR ||\n    !FLAT ||', '    '+local+' ||\n    INTEGRITY_ERROR ||\n    !FLAT ||')
    main = once(main, 'FLAT && !INTEGRITY_ERROR && AUTOMATION_ADMITTED === null', 'process.env.CS_LOCAL_MODE !== "1" && FLAT && !INTEGRITY_ERROR && AUTOMATION_ADMITTED === null')
    main = once(main, 'cutoverMode !== "adopt"\n            ? [', 'cutoverMode !== "adopt" && process.env.CS_LOCAL_MODE !== "1"\n            ? [')
    detector = files['detect.js'].decode()
    hook = '  async function probeCli(dataDir) {'
    detector = once(detector, hook, hook+'\n    if ('+local+') return {...examineCli(bundledCli.path,"bundled"),stale:[],offPath:[],pathSource:"bundle"};')
    for key in ['active_frames','active_conversations']:
        expr = f'Number.isInteger(Number(st.{key}))'
        detector = once(detector, expr, f'({local} ? Number.isInteger(st.{key}) : {expr})')
    guard = 'if (!st || !lock) return false;'
    detector = once(detector, guard, guard+'\n  if ('+local+' && (!lock.startedAt || st.started_at !== lock.startedAt || st.port !== lock.port)) return false;')
    detector = once(detector, 'if (st.data_dir === undefined || st.data_dir === null) return true;', 'if (st.data_dir === undefined || st.data_dir === null) return process.env.CS_LOCAL_MODE !== "1";')
    files.update({'main.js':main.encode(),'detect.js':detector.encode(),'build-signing.json':b'{"signing":"adhoc","layout":"flat"}\n'})



def patch_hosts(files):
    def replace(name, old, new):
        data = files[name].decode()
        if data.count(old) != 1:
            raise ValueError(f'Unexpected {name} source at {old!r}')
        files[name] = data.replace(old, new, 1).encode()

    # Electron constructs its native Keychain provider when this export is loaded.
    if b'  safeStorage,\n' in files['main.js']:
        replace('main.js', '  safeStorage,\n', '')
        replace('main.js', '    encryptor: safeStorage,', '    encryptor: require("electron").safeStorage,')
    replace('main.js', 'const partitionFor = (hostId) => `persist:host:${hostId}`;',
            'const partitionFor = (hostId) => `cs-memory:host:${hostId}`;\n'
            'const adoptPartition = "cs-memory:adopt";')
    replace('main.js', 'session.fromPartition("persist:adopt")', 'session.fromPartition(adoptPartition)')
    replace('main.js', 'partition: "persist:adopt",', 'partition: adoptPartition,')
    replace('main.js', 'csRelease.configure();',
            'csRelease.configure((home, name) => {\n'
            '  const desktop = require("node:path").join(home, "desktop");\n'
            '  require("node:fs").mkdirSync(desktop, { mode: 0o700, recursive: true });\n'
            '  app.setName(name);\n'
            '  app.setPath("userData", desktop);\n'
            '  app.setPath("sessionData", require("node:path").join(desktop, "session"));\n'
            '});\n'
            'if (process.env.CS_LOCAL_MODE !== "1") throw Error("This desktop distribution requires local mode");\n'
            'const scratchSession = require("node:path").join(app.getPath("userData"), "local-session-data");\n'
            'require("node:fs").mkdirSync(scratchSession, { mode: 0o700, recursive: true });\n'
            'app.setPath("sessionData", scratchSession);')
    if b'const localRegistryOnly = ' in files['main.js']:
        return
    replace('main.js', '  const sealKey = loadOrCreateSealKey({',
            '  const localRegistryOnly = process.env.CS_LOCAL_MODE === "1";\n'
            '  const sealKey = localRegistryOnly ? null : loadOrCreateSealKey({')
    replace('main.js', '    sealKey,\n    log:', '    sealKey,\n    localOnly: localRegistryOnly,\n    log:')
    replace('hosts.js', '    this._file = opts.file;',
            '    this._file = opts.file;\n    this._localOnly = opts.localOnly === true;')
    replace('hosts.js', '  load() {\n',
            '  load() {\n    if (this._localOnly) return this.registry;\n')
    replace('hosts.js', '  save() {\n',
            '  save() {\n    if (this._localOnly) {\n'
            '      this.emit("registry", this.registry);\n      return;\n    }\n')



SUBMIT_SCRIPT = r'''(() => {
  const current = new URL(location.href);
  const nonce = current.searchParams.get('nonce');
  if (!nonce) return false;
  const endpoint = new URL('./api/auth/nonce', current);
  const forms = Array.from(document.forms).filter(form =>
    form.method.toLowerCase() === 'post' && form.action === endpoint.href &&
    form.querySelector('input[type="hidden"][name="nonce"]')?.value === nonce);
  if (forms.length !== 1) return false;
  const form = forms[0];
  if (form.dataset.operonShellSubmitted) return false;
  form.dataset.operonShellSubmitted = '1';
  form.requestSubmit();
  return true;
})()'''


def patch_entry(files):
    name = 'main.js'
    text = files[name].decode()

    def once(old, new):
        nonlocal text
        if text.count(old) != 1:
            raise RuntimeError(f'Unexpected desktop source at {old!r}')
        text = text.replace(old, new, 1)

    once('  SIGNIN_FORM_AUTOSUBMIT_JS,\n', '')
    once('function mountAdoptPage(url) {',
         f'const localSessionAutosubmit = {json.dumps(SUBMIT_SCRIPT)};\n\nfunction mountAdoptPage(url) {{')
    once('  popouts.host(adoptView.webContents, adoptConn && adoptConn.origin);\n  const wc = adoptView.webContents;\n',
         '  popouts.host(adoptView.webContents, adoptConn && adoptConn.origin);\n  const wc = adoptView.webContents;\n'
         '  const adoptOrigin = new URL(url).origin;\n'
         '  let submittedLocalSession = false;\n')
    once('    if (/[?&]nonce=/.test(u)) {\n'
         '      void wc\n'
         '        .executeJavaScript(SIGNIN_FORM_AUTOSUBMIT_JS, true)\n'
         '        .catch(() => {});',
         '    const current = new URL(u || "about:blank");\n'
         '    if (current.origin !== adoptOrigin || !allowedOrigins.has(adoptOrigin)) return;\n'
         '    if (current.searchParams.has("nonce")) {\n'
         '      void wc.executeJavaScript(localSessionAutosubmit, true).catch(() => {});')
    once('    if (httpResponseCode !== 401 && httpResponseCode !== 403) return;\n'
         '    if (!ATTACH.attach || !attachEntrySettled) return;',
         '    const arrived = new URL(navUrl);\n'
         '    const isLocal = arrived.origin === adoptOrigin && allowedOrigins.has(adoptOrigin);\n'
         '    const isExchange = arrived.pathname.endsWith("/api/auth/nonce");\n'
         '    if (httpResponseCode === 200 && isLocal && isExchange) submittedLocalSession = true;\n'
         '    if (httpResponseCode === 200 && submittedLocalSession && isLocal && !isExchange &&\n'
         '        !arrived.searchParams.has("nonce")) {\n'
         '      submittedLocalSession = false;\n'
         '      console.log("[shell] local session opened the workspace");\n'
         '    }\n'
         '    if (httpResponseCode !== 401 && httpResponseCode !== 403) return;\n'
         '    if (!ATTACH.attach || !attachEntrySettled) return;')
    once('  const html = renderScreen("strip", stripModel(detection));',
         '  const model = stripModel(detection);\n'
         '  if (process.env.CS_LOCAL_MODE === "1" && model.mode === "service") return;\n'
         '  const html = renderScreen("strip", model);')
    files[name] = text.encode()


def build(source, app, base, model, isolated_home):
    current = isolated_home is not None
    source_id = bundle.official(source, manager=current)
    bundle.copy(source, app)
    if bundle.official(app, manager=current) != source_id:
        raise ValueError("Source changed during copy")
    original = (app / bundle.CLI).read_bytes()
    binary, web = bundle.cli_payload(original, current)
    files, old_header = asar_read((app / bundle.ASAR).read_bytes())
    info = plistlib.loads((app / bundle.PLIST).read_bytes())
    seal = info["ElectronAsarIntegrity"]["Resources/app.asar"]
    if seal["hash"] != patches.sha(old_header):
        raise ValueError("Source ASAR integrity mismatch")
    desktop(files)
    patch_hosts(files)
    patch_entry(files)
    asar, header = asar_pack(files)
    if asar_read(asar)[0] != files:
        raise ValueError("ASAR round trip failed")

    for name, data in files.items():
        if name.endswith((".js", ".cjs")):
            bundle.run("node", "--check", input=data)

    seal["hash"] = patches.sha(header)
    (app / bundle.ASAR).write_bytes(asar)
    (app / bundle.PLIST).write_bytes(plistlib.dumps(info))
    bundle.write_runtime(app, binary, web)
    fuse = app / FRAMEWORK_BINARY
    expected_framework = FRAMEWORK_HASH[current]
    if bundle.digest(fuse) != expected_framework:
        raise ValueError("Source desktop framework fingerprint mismatch")
    frame = bytearray(fuse.read_bytes())
    offset = 161811340 if current else 150552600
    wire = b"\x01\x09010011001"
    if frame[offset:offset + len(wire)] != wire:
        raise ValueError("Unexpected Electron fuse wire")
    # Native cookie sessions are now memory-only. Keep every other fuse.
    frame[offset + 3] = ord("0")
    fuse.write_bytes(frame)

    # Relink the Electron suite under one ad-hoc identity, then restore the
    # hardened runtime on the standalone CLI before resealing the outer bundle.
    bundle.run(*bundle.SIGN, "--deep", app)
    bundle.run(*bundle.SIGN, "--options", "runtime", app / bundle.CLI)
    cli_hash = bundle.digest(app / bundle.CLI)
    config = {"schema": 1, "baseURL": base, "model": model, "cliSHA256": cli_hash}
    if isolated_home is not None:
        config["isolatedHome"] = str(bundle.validate_isolated_home(isolated_home))
    bundle.write_config(app, config)
    result = bundle.sign(app, "0.1.76" if current else "0.1.75")
    bundle.verify_bun(original, binary, (app / bundle.CLI).read_bytes())
    if result["cli"] != cli_hash or bundle.official(source, manager=current) != source_id:
        raise ValueError("Source or patched executable changed during build")
    return result


def isolated_copy(app, target, home):
    bundle.isolated_copy(app, target, home, entries=(bundle.CLI, bundle.ASAR, FRAMEWORK_BINARY))


def smoke_test(app, home, lock, folder, env):
    with (folder / "desktop.log").open("w+b") as log:
        desktop = subprocess.Popen([app / DESKTOP], env=env, cwd=home,
                                   stdout=log, stderr=log, start_new_session=True)
        try:
            def signed_in():
                log.seek(0)
                return b"local session opened the workspace" in log.read()
            deadline = time.monotonic() + (60 if lock is None else 25)
            while not signed_in():
                if desktop.poll() is not None:
                    log.seek(0)
                    detail = log.read().decode(errors="replace")
                    detail = re.sub(r"(?i)(nonce=)[^&\s]+", r"\1[redacted]", detail)
                    raise RuntimeError(f"Isolated desktop exited before reaching the workspace ({desktop.returncode})"
                                       + (f": {detail[-1400:].strip()}" if detail else ""))
                if time.monotonic() >= deadline:
                    raise RuntimeError("Timed out waiting for native desktop nonce exchange")
                time.sleep(0.3)
            actual, _ = native.status(home / ".claude-science", app)
            if lock is not None and actual != lock:
                raise ValueError("Native desktop did not reuse the isolated daemon")
            return actual
        finally:
            if desktop.poll() is None:
                desktop.terminate()
                try:
                    desktop.wait(8)
                except subprocess.TimeoutExpired:
                    desktop.kill()
                    desktop.wait(5)
