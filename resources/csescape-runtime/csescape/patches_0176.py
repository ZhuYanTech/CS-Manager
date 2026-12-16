"""Reviewed transforms for the pinned official macOS arm64 0.1.76 bundle."""
import base64
from pathlib import Path
import re
import zlib

from .patches import LOCAL, once, sha, shorter_errors, unpack_web_files

SHA = 'a19b46594710cb3d00192d3a66100d546f6e8d8638675d7b77001f94118494e2'
JS_START, JS_END = 88227848, 105110352
HELPER = 'Ft(process.env.CS_LOCAL_MODULE)'


def cli_source(original):
    if sha(original) != SHA:
        raise ValueError('Unrecognized 0.1.76 CLI; refusing to patch')
    if original[JS_START:JS_START + 20] != b'#!/usr/bin/env bun\n/' or original[JS_END:JS_END + 8] != b'\x00// @bun':
        raise ValueError('0.1.76 Bun JS boundary mismatch')
    text = original[JS_START:JS_END].decode()

    def replace(old, new):
        nonlocal text
        text = once(text, old, new)

    def insert(anchor, code):
        replace(anchor, anchor + code)

    # Route inference and model settings locally; the daemon still authenticates
    # the browser with its native nonce, session cookie and Origin checks.
    loader = 'Ft(Ft("path").resolve(process.execPath,"../../release-bootstrap.cjs"))'
    insert('Ft=import.meta.require;', f'const csRelease={loader};csRelease.configure();')
    insert('function U2(e,t){', f'if({LOCAL})return {HELPER}.client(mHn,De);')
    replace('async resolve(e,t,n){if(this.tokenStore',
            f'async resolve(e,t,n){{if({LOCAL})return{{source:"local_api"}};if(this.tokenStore')
    insert('s=n?.toLowerCase();', f'if({LOCAL})return {HELPER}.models(De(),t,Fr);')
    insert('let{user:n,model:r,effort:o}=ln(v1s.extend({user:Cn}),t);',
           f'if({LOCAL})return {HELPER}.selection(De(),t,Fr);')
    insert('function KA(e,t,n,r,o){', f'if({LOCAL})return {HELPER}.defaultModel(De());')
    insert('e.get("/api/auth/status",async(n)=>{', f'if({LOCAL})return {HELPER}.status(e,n);')
    insert('function MVd(){', f'if({LOCAL})return process.env.CS_LOCAL_WEB_DIST;')
    # Select a path without enumerating or granting it. Reuse the host-home
    # endpoint's origin check as well as the daemon's normal POST protections.
    insert('e.get("/api/preferences/host-home",{preHandler:mN},()=>({path:FNn.homedir()})),',
           f'{LOCAL}&&e.post("/api/preferences/choose-folder",{{preHandler:mN}},csRelease.pickFolder),')
    # A browser opened from this isolated candidate must complete its normal
    # one-use nonce POST without making the user click an account-like button.
    # The existing interstitial already has a same-origin script; keep all
    # native nonce, cookie and CSRF checks and submit only its exact form.
    # Keep the upstream account check for nonlocal sessions. The local branch
    # renders a small exact-form validator from the candidate's bundled module.
    script = '<script>(async()=>{try{var r=await fetch(${Cul(sNt(e,t,"/api/me"))},{credentials:"same-origin",cache:"no-store"});if(r.ok){var a=document.getElementById("op-authed");var f=document.getElementById("op-signin");if(a)a.hidden=false;if(f)f.hidden=true;}}catch(e){}})();</script>'
    replace(script, '${process.env.CS_LOCAL_MODE==="1"?'
            + HELPER + '.nonceScript():`' + script + '`}')
    replace('oLt=aLt.homedir();', f'oLt={LOCAL}?process.env.CS_LOCAL_HOME:aLt.homedir();')
    replace('_effectiveEffort(){let e=this.state.effort??void 0',
            f'_effectiveEffort(){{let e=this.state.effort??({LOCAL}?{HELPER}.defaultEffort(De()):void 0)')
    replace('models_source:Uo(["last_good","fallback"])', 'models_source:Uo(["last_good","fallback","local_api"])')
    replace('model_list_source:bc("selector")', 'model_list_source:Uo(["selector","local_api"])')
    insert('function sE(e,t){', f'if({LOCAL}&&!BVl(e??""))return 8192;')
    # Skip automatic package probes and environment provisioning in local API
    # mode. Bundled connectors otherwise create their own environment even when
    # the shared environment startup and first-turn provisioning are disabled.
    insert('function YNn(e){', f'if({LOCAL})return;')
    replace('v.startSkeletonProvisioning(),ZIn(', f'({LOCAL}||v.startSkeletonProvisioning()),ZIn(')
    insert('async ensureDefaultEnvironments(e){', f'if({LOCAL})return;')
    replace('supportsLocal(){return!0}supportsBundled(){return!0}',
            f'supportsLocal(){{return!0}}supportsBundled(){{return!({LOCAL})}}')

    # Disable the upstream updater in the candidate and permit only its own
    # private, token-protected loopback daemon. Do not allow legacy takeovers.
    replace('let ee=q.update.auto_update;if(L)q.update.auto_update=!1;',
            f'csRelease.validateServe(q,U,v,A);let ee=q.update.auto_update&&!({LOCAL});if(L||{LOCAL})q.update.auto_update=!1;')
    replace('noAutoUpdate:L,autoUpdateInConfig:ee,', f'noAutoUpdate:L||{LOCAL},autoUpdateInConfig:ee,')
    replace('Ne(_e);let qe=async(Ot,xe=!0)',
            f'if({LOCAL})throw Error("Existing daemon has a different build");Ne(_e);let qe=async(Ot,xe=!0)')
    replace(':x?8765:void 0,T=process.argv.includes("--port")',
            ':x&&process.env.CS_LOCAL_MODE!=="1"?8765:void 0,T=process.argv.includes("--port")')
    # Retain native encryption, parsing and creation. Omit the optional
    # Keychain mirror for a verified Manager home as well as the smoke home.
    replace('function dbo(e,t=Yfl(Or.join(e,"encryption.key")),n=[])',
            'function dbo(e,t=csRelease.fileKeysOnly(e)?null:Yfl(Or.join(e,"encryption.key")),n=[])')
    insert('if(o.every((x)=>c(x,y[x])))return g(y);', 'csRelease.requireFreshKeys(e);')

    # Preserve generation checks and stop only an idle authenticated daemon.
    replace('if(!await ag(e)){if(zk())',
            f'if({LOCAL})return csRelease.stop(e,De().data_dir,async(p,m)=>m==="POST"?csRelease.shutdownSession(e,De().data_dir):F$("http://127.0.0.1:"+e.port,p,{{method:m,headers:CMn(await AMn(e)),redirect:"error",signal:AbortSignal.timeout(3000)}}));if(!await ag(e)){{if(zk())')
    insert('e.post("/daemon/shutdown",async(n,r)=>{',
           f'if({LOCAL}&&(n.headers["x-release-generation"]!==t.started_at||!csRelease.beginShutdown(e.ctx?.services?.gateway?.active_frames)))return r.code(409).send({{ok:false}});')
    insert('dispatch(e){', f'if({LOCAL})csRelease.checkDispatch();')
    replace('class Owr{_frames=new Map;register(e,t,n,r,o){let s=new Date',
            f'class Owr{{_frames=new Map;register(e,t,n,r,o){{if({LOCAL})csRelease.checkDispatch();let s=new Date')
    insert('async executeRequest(e){',
           f'if({LOCAL})return csRelease.execute(()=>cD(this.services.providers,()=>{HELPER}.withFrameModel(e.model,De(),()=>this._executeRequestInner(e))));')
    insert('if(c==="/daemon/shutdown"&&i.method==="POST"){', f'if({LOCAL}){{l(409,{{ok:false}});return}}')
    for old in ('function TVe(e){return e.ctx?.services?.gateway?.active_frames?.count?.()??0}',
                'function wyo(e){return e.ctx?.services?.gateway?.active_frames?.getRootFrameIds?.().length??0}'):
        replace(old, old.replace('??0', f'??({LOCAL}?null:0)'))

    # Re-encode the same static helper and shorten UI-only errors to fit the
    # original Bun entry slot without relocating any native section or assets.
    for start, end in (('async function Vln(e,t){', 'function tyt(){'),
                       ('async function _$i(e,t){', 'async function y$i(e,t){')):
        a, b = text.index(start), text.index(end)
        replace(text[a:b], shorter_errors(text[a:b]))
    literal, = re.findall(r'enc=`(def _operon_unpack[^`$\\]+)`', text)
    packed = base64.b64encode(zlib.compress(literal.encode())).decode()
    replace('enc=`' + literal + '`', 'enc=Ft("node:zlib").inflateSync(Buffer.from("' + packed + '","base64")).toString()')
    payload = text.encode()
    if len(payload) > JS_END - JS_START:
        raise ValueError(f'0.1.76 Bun JS exceeds its original slot by {len(payload) - (JS_END - JS_START)} bytes')
    return original[:JS_START] + payload.ljust(JS_END - JS_START) + original[JS_END:]


def web_files(original):
    web = unpack_web_files(original, 106799255)

    def patch(key, rows):
        text = web['assets/' + key].decode()
        for old, new in rows:
            text = once(text, old, new)
        web['assets/' + key] = text.encode()

    # Only the pre-grant dialog changes. Granted trees still use the native
    # directory browser and all mutations still go through hostAccess.
    main, = [name for name, data in web.items() if name.endswith('.js') and b'function Jtn({onClose:e})' in data]
    source = web[main].decode()
    start = source.index('function Jtn({onClose:e})')
    end = source.index('function enn({className:e})', start)
    picker = Path(__file__).with_name('folder-picker.js').read_text(encoding='utf-8')
    web[main] = once(source, source[start:end], picker).encode()

    patch('index-hy9frvzd.js', (
        ('(t==null?void 0:t.authenticated)===!1){const i=e.pathname+e.search;',
         '(t==null?void 0:t.authenticated)===!1&&t.api_mode!==!0){const i=e.pathname+e.search;'),
        ('if(e.settled)return((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"',
         'if(e.settled)return e.auth?.api_mode===!0||((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"'),
        ('models_source:Ir(["last_good","fallback"])', 'models_source:Ir(["last_good","fallback","local_api"])'),
        ('model_list_source:Ws("selector")', 'model_list_source:Ir(["selector","local_api"])'),
        ('if(!e||e.model_list_source!=="selector")return null;', 'if(!e||!["selector","local_api"].includes(e.model_list_source))return null;'),
        ('defaultModelId:u}=e,d=Vw();f.useEffect(()=>{const h=xIe(',
         'defaultModelId:u}=e,d=Vw(),localAPI=Wi()?.api_mode===true;f.useEffect(()=>{if(localAPI)return;const h=xIe('),
        ('},[t,n,r,s,o,i,l,c,d,u])}', '},[t,n,r,s,o,i,l,c,d,u,localAPI])}'),
    ))
    patch('ControlPanelModal-eydnf6zm.js', (
        ('Bt&&(Ke||Se||zt&&ut)&&e.jsxs(me,{title:"Account"',
         'D?.api_mode?e.jsx(me,{title:"Local API",children:e.jsx(W,{label:"Model source",description:"Models are supplied by your local API."})}):Bt&&(Ke||Se||zt&&ut)&&e.jsxs(me,{title:"Account"'),
        ('label:"Default model",description:ot?', 'label:"Default model",description:!D?.api_mode&&ot?'),
    ))
    patch('ProjectSettings-kkg1tokm.js', (
        ('if(!a)return v;const m=()=>_e();',
         'if(!a)return v;if(a.api_mode)return n.jsxs(B.Root,{children:[n.jsx(B.Trigger,{render:n.jsx(W,{variant:"ghost",iconOnly:!0,size:s,icon:"Settings","aria-label":"Local API settings","data-testid":"account-menu-trigger"})}),n.jsxs(B.Popup,{side:t?"bottom":"top",align:"end",children:[n.jsx(B.Header,{children:"Local API"}),e&&n.jsx(B.Item,{icon:"Settings",onClick:e,children:"Settings"}),n.jsx(Be,{})]})]});const m=()=>_e();'),
    ))
    connector = 'CapabilitiesPage-ihqyxm3v.js'
    patch(connector, (
        ('function Rd(){const t=pe("mcp","listConnectors")',
         'function Rd(){const localMode=useConnectorAuth()?.api_mode===!0;const t=pe("mcp","listConnectors")'),
        ('e.jsx(Dd,{health:r})', 'e.jsx(Dd,{health:r,localMode})'),
        ('function Dd({health:t}){',
         'function Dd({health:t,localMode}){if(localMode&&!t?.ok&&(t?.reason==="missing_scope"||t?.reason==="no_org"||t?.reason==="http_error"&&(t.status===401||t.status===403)))return t.servingStale?e.jsx("p",{className:"mb-4 text-footnote text-text-300","data-testid":"local-connector-directory-note",children:"Showing cached Claude directory connectors. The directory is currently unavailable, so this list may be out of date."}):null;'),
    ))
    key = 'assets/' + connector
    web[key] = b'import{cM as useConnectorAuth}from"./index-hy9frvzd.js";\n' + web[key]
    return web
