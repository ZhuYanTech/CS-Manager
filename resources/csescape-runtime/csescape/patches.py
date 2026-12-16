"""Reviewed transforms for the pinned official 0.1.75 build."""
import hashlib, io, json, pathlib, struct, tarfile, zlib

SHA = '111b93ea9b258c9cf1935df00049e734a46485a3926fc315940962c84a1276eb'
BUN_START, JS_START, JS_END = 88227840, 88227848, 104999799
LOCAL = 'process.env.CS_LOCAL_MODE==="1"'
local = LOCAL
HELPER = 'Ft(process.env.CS_LOCAL_MODULE)'
changes = []
def sha(data): return hashlib.sha256(data).hexdigest()
def once(text, old, new):
    if text.count(old) != 1: raise ValueError(f'Expected exactly one match: {old[:100]!r}, got {text.count(old)}')
    return text.replace(old, new, 1)
def region(data, name, start, end, transform):
    if data.count(start.encode()) != 1 or data.count(end.encode()) != 1:
        raise ValueError(f'{name}: region anchors are not unique')
    a = data.index(start.encode()); b = data.index(end.encode(), a)
    if not JS_START <= a < b <= JS_END: raise ValueError(f'{name}: outside JS source')
    old = data[a:b]; new = transform(old.decode()).encode()
    if len(new) > len(old): raise ValueError(f'{name}: needs {len(new)-len(old)} additional bytes')
    new += b' ' * (len(old)-len(new))
    changes.append(dict(name=name, offset=a, size=len(old), before=sha(old), after=sha(new)))
    return data[:a] + new + data[b:]
def shorter_errors(text):
    # Only human-readable error messages, within an explicitly bounded function.
    messages = [
        'Model list unavailable (credential lookup failed). Showing defaults; retry shortly.',
        '[ops.system.models] the first list call got HTTP 401; the retry with a rotated token was accepted',
        'Not signed in, or your session has expired. Please sign out and sign in again.',
        'Choose the model the effort level applies to, or reset the model first and then set the effort.',
        "Your organization sets the default model, so it can't be changed here. You can still choose a model and reasoning effort for a single session.",
        "Your organization's model settings did not accept that selection; the model list has been refreshed \\u2014 choose again.",
        "Your organization's model settings didn't accept this change, so the selection was not saved. Sign in again and try once more.",
    ]
    for value in messages:
        literal = '"' + value + '"'
        count = text.count(literal)
        if count > 1: raise ValueError('Ambiguous error message')
        if count == 1: text = once(text, literal, '"Model settings unavailable"')
    return text

def patch_cli(data):
    changes.clear()
    if sha(data) != SHA: raise ValueError('Unrecognized CLI; refusing to patch')
    if data[JS_START:JS_START+20] != b'#!/usr/bin/env bun\n/': raise ValueError('Bun JS boundary mismatch')
    def client(t):
        t = once(t, 'if(!t)throw new ak("This build requires signing in with your Claude account. API keys are not supported.");',
                 f'if({LOCAL})return {HELPER}.client(SYn);if(!t)throw new ak("Sign in required");')
        return once(t, '"No Anthropic credential provided (apiKey/authToken arg, or ANTHROPIC_API_KEY / ANTHROPIC_AUTH_TOKEN env)"', '"No credential provided"')
    data = region(data, 'API client without dummy credentials', 'function I2(e,t){', 'function CVl(e)', client)
    def resolver(t):
        t = once(t, 'async resolve(e,t,n){', f'async resolve(e,t,n){{if({LOCAL})return{{source:"local_api"}};')
        return once(t, '"No credentials available for Anthropic API. Please sign in with your Claude account."', '"Sign in required"')
    data = region(data, 'credential resolver explicit local branch', 'async resolve(e,t,n){if(this.tokenStore', 'onBearerRejected(e){this._lastRejectedOauthToken=e}', resolver)
    def models(t):
        t = once(t, 's=n?.toLowerCase();', f's=n?.toLowerCase();if({LOCAL})return {HELPER}.models(Ge(),t);')
        return shorter_errors(t)
    data = region(data, 'local model catalog', 'async function Ban(e,t){', 'function i_t(){', models)
    def selection(t):
        t = once(t, 'let{user:n,model:r,effort:o}=ln(NTs.extend({user:Cn}),t);', f'let{{user:n,model:r,effort:o}}=ln(NTs.extend({{user:Cn}}),t);if({LOCAL})return {HELPER}.selection(Ge(),t,Fr);')
        return shorter_errors(t)
    data = region(data, 'local persistent model selection', 'async function lFi(e,t){', 'async function cFi(e,t){', selection)
    def default(t):
        t = once(t, 'function DA(e,t,n,r,o){', f'function DA(e,t,n,r,o){{if({LOCAL})return {HELPER}.defaultModel(Ge());')
        t = once(t, 'if(s5l(e,t,n))return{model:s,replaced:i};if(!/opus/i.test(s))return{model:s,replaced:i};return{model:f3t,replaced:i}', 'return{model:s5l(e,t,n)||!/opus/i.test(s)?s:f3t,replaced:i}')
        # a5l is an empty function in this exact source; remove its no-op call.
        t = once(t, 'let{model:s,replaced:i}=i5l(e,t,n),l=(r?dBo(r,s,o):null)?.id??s;if(i!==null&&l===s)a5l(i);return l', 'let{model:s}=i5l(e,t,n);return(r?dBo(r,s,o):null)?.id??s')
        return t
    data = region(data, 'session model default', 'function DA(e,t,n,r,o){', 'function a5l(e){', default)
    def status(t):
        t = once(t, 'async(n)=>{', f'async(n)=>{{if({LOCAL})return {HELPER}.status(e,n);')
        # d is a literal false in the original handler: reclaim only dead WIF code.
        return once(t, 'if(d){let x=!1;if(e.ctx.db)x=await new KB(e.ctx.db).hasApiKey(e.getUser(n).user_id).catch(()=>!1);m=!x&&!u,g=!x&&u}', '')
    data = region(data, 'truthful API auth status', 'e.get("/api/auth/status",', 'e.get("/api/auth/organizations",', status)
    def web(t):
        t = once(t, 'function YBd(){', 'function YBd(){if('+LOCAL+')return process.env.CS_LOCAL_WEB_DIST;')
        start = t.index('throw Error(`Assets directory not found.')
        end = t.index(')}function $Bd', start)
        message = t[start:end]
        return once(t, message, 'throw Error("Assets directory not found"')
    data = region(data, 'candidate UI asset directory', 'function Yh(e){', 'function HBd(){', web)
    def instance_root(t):
        t = once(t, 'Da=Ea.join(szt,".claude-science")', 'Da=Ea.join('+LOCAL+'?process.env.CS_LOCAL_HOME:szt,".claude-science")')
        a = t.index('azo="write the path in single quotes,')
        b = t.index(',lzo,czo,', a)
        return once(t, t[a:b], 'azo="Use an absolute path"')
    data = region(data, 'inherit isolated auth and config root', 'var szt,x$n=', 'H1o=new Map;', instance_root)
    data = region(data, 'disable native app updater in candidate daemon', 'autoUpdateInConfig:te,', 'dangerouslySkipApprovals:j,', lambda t: once(t, 'autoUpdateInConfig:te,', 'autoUpdateInConfig:!1,'))
    def effort(t):
        t = once(t, 'this.state.effort??void 0', f'this.state.effort??({LOCAL}?{HELPER}.defaultEffort(Ge()):void 0)')
        a = t.index('console.warn(`')
        b = t.index('`)', a) + 2
        return t[:a] + 'console.warn("Unsupported effort")' + t[b:]
    data = region(data, 'persistent effort fallback preserves explicit effort', '_effectiveEffort(){', '_servedSelectorForRun=void 0;', effort)
    def model_schema(t):
        t = once(t, 'models_source:Wo(["last_good","fallback"])', 'models_source:Wo(["last_good","fallback","local_api"])')
        t = once(t, 'model_list_source:fc("selector")', 'model_list_source:Wo(["selector","local_api"])')
        return once(t, '"Choose the model the effort level applies to, or reset the model first and then set the effort."', '"Choose a model before setting effort."')
    data = region(data, 'local model source response contract', 'uep=pt({models:ql(ir(yTt))', 'pep=pt({default_model_id:', model_schema)
    return data

def unpack_web_files(original, offset):
    inflater = zlib.decompressobj(31)
    archive = inflater.decompress(original[offset:])
    if not inflater.eof: raise ValueError('Truncated embedded assets')
    result = {}
    with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
        for member in tar:
            prefix = './web-dist/'
            if not member.name.startswith(prefix) or not member.isfile(): continue
            rel = member.name[len(prefix):]
            if '..' in pathlib.PurePosixPath(rel).parts: raise ValueError('Unsafe archive path')
            if rel in result: raise ValueError('Duplicate embedded web asset')
            result[rel] = tar.extractfile(member).read()
    return result


def web_files(original):
    result = unpack_web_files(original, 106683238)
    key = 'assets/index-TYvijd1Q.js'; t = result[key].decode()
    t = once(t, '(t==null?void 0:t.authenticated)===!1){const i=e.pathname+e.search;', '(t==null?void 0:t.authenticated)===!1&&t.api_mode!==!0){const i=e.pathname+e.search;')
    t = once(t, 'if(e.settled)return((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"', 'if(e.settled)return e.auth?.api_mode===!0||((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"')
    result[key] = t.encode()
    key = 'assets/ControlPanelModal-BzK2HQRr.js'; t = result[key].decode()
    t = once(t, 'Bt&&(Ke||Se||zt&&ut)&&', '(Bt||D?.api_mode)&&(Ke||Se||zt&&ut||D?.api_mode)&&')
    t = once(t, 'title:"Account",children:[Ke&&', 'title:"Account",children:[D?.api_mode&&e.jsx(G,{label:"Local API",description:"Models are supplied by your local API."}),Ke&&')
    t = once(t, 'control:e.jsx(M,{variant:"secondary",size:"sm",icon:"Logout",', 'control:D?.api_mode?null:e.jsx(M,{variant:"secondary",size:"sm",icon:"Logout",')
    t = once(t, 'e.jsx(Ts,{open:jn,title:"Sign out?",', '!D?.api_mode&&e.jsx(Ts,{open:jn,title:"Sign out?",')
    result[key] = t.encode()
    key = 'assets/index-TYvijd1Q.js'; t = result[key].decode()
    t = once(t, 'models_source:Pr(["last_good","fallback"])', 'models_source:Pr(["last_good","fallback","local_api"])')
    t = once(t, 'model_list_source:Fs("selector")', 'model_list_source:Pr(["selector","local_api"])')
    t = once(t, 'if(!e||e.model_list_source!=="selector")return null;', 'if(!e||!["selector","local_api"].includes(e.model_list_source))return null;')
    t = once(t, 'f.useEffect(()=>{const h=l3e({allModels:t,loading:n,fetchError:r,authError:s,deadModels:d});', 'f.useEffect(()=>{if(t.some(m=>m.id&&!/^(claude-|anthropic\/claude-)/.test(m.id)))return;const h=l3e({allModels:t,loading:n,fetchError:r,authError:s,deadModels:d});')
    result[key] = t.encode()
    key = 'assets/ProjectSettings-DWqrPMwL.js'; t = result[key].decode()
    t = once(t, 'if(!a)return v;const m=()=>_e();', 'if(!a)return v;if(a.api_mode)return n.jsxs(M.Root,{children:[n.jsx(M.Trigger,{render:n.jsx(W,{variant:"ghost",iconOnly:!0,size:s,icon:"Settings","aria-label":"Local API settings","data-testid":"account-menu-trigger"})}),n.jsxs(M.Popup,{side:t?"bottom":"top",align:"end",children:[n.jsx(M.Header,{children:"Local API"}),e&&n.jsx(M.Item,{icon:"Settings",onClick:e,children:"Settings"}),n.jsx(Me,{})]})]});const m=()=>_e();')
    result[key] = t.encode()
    return result

def bun_section(data):
    if struct.unpack_from('<I',data,0)[0] != 0xfeedfacf: raise ValueError('Expected arm64 Mach-O')
    cursor = 32
    found = []
    for _ in range(struct.unpack_from('<I',data,16)[0]):
        cmd, size = struct.unpack_from('<II',data,cursor)
        if cmd == 0x19:
            for i in range(struct.unpack_from('<I',data,cursor+64)[0]):
                section = cursor+72+80*i
                name, segment = struct.unpack_from('<16s16s',data,section)
                if name.rstrip(b'\0') == b'__bun' and segment.rstrip(b'\0') == b'__BUN':
                    length, offset = struct.unpack_from('<QI',data,section+40)
                    found.append((offset,length))
        cursor += size
    if len(found) != 1 or found[0][0] != BUN_START: raise ValueError('Bun section layout mismatch')
    return found[0]


def cli_source(original):
    binary = patch_cli(original)
    # Recover only ASCII padding inserted by the reviewed candidate transforms.
    for row in sorted(changes, key=lambda x: -x['offset']):
        start = row['offset']; end = start + row['size']
        binary = binary[:start] + binary[start:end].rstrip(b' ') + binary[end:]
    a, b = JS_START, JS_END
    text = binary[a:len(binary)-(len(original)-b)].decode()
    text = once(text, '.models(Ge(),t);', '.models(Ge(),t,Fr);')
    loader = 'Ft(Ft("path").resolve(process.execPath,"../../release-bootstrap.cjs"))'
    text = once(text, 'Ft=import.meta.require;', f'Ft=import.meta.require;const csRelease={loader};csRelease.configure();')
    text = once(text, 'function tE(e,t){let n;', 'function tE(e,t){if('+local+'&&!h5l(e??""))return 8192;let n;')
    text = once(text, 'let D;Yvn(q);', 'csRelease.validateServe(q,j,k,A);let D;Yvn(q);')
    text = once(text, 'Ne(ye);let Ue=async', 'if('+local+')throw Error("Existing daemon has a different build");Ne(ye);let Ue=async')
    text = once(text, 'noAutoUpdate:z,autoUpdateInConfig:!1', f'noAutoUpdate:z||{local},autoUpdateInConfig:te&&process.env.CS_LOCAL_MODE!=="1"')
    text = once(text, 'if(!await rg(e)){if(Ak())', 'if('+local+')return csRelease.stop(e,Ge().data_dir,async(p,m)=>m==="POST"?csRelease.shutdownSession(e,Ge().data_dir):w$("http://127.0.0.1:"+e.port,p,{method:m,headers:XIn(await ZIn(e)),redirect:"error",signal:AbortSignal.timeout(3000)}));if(!await rg(e)){if(Ak())')
    text = once(text, ':x?8765:void 0,I=process.argv.includes("--port")', ':x&&process.env.CS_LOCAL_MODE!=="1"?8765:void 0,I=process.argv.includes("--port")')
    text = once(text, 'function A_o(e,t=All(Or.join(e,"encryption.key")),n=[])', 'function A_o(e,t=process.env.CS_RELEASE_VALIDATION_HOME?null:All(Or.join(e,"encryption.key")),n=[])')
    route = 'e.post("/daemon/shutdown",async(n,r)=>{'
    text = once(text, route, route + 'if('+local+'&&(n.headers["x-release-generation"]!==t.started_at||!csRelease.beginShutdown(e.ctx?.services?.gateway?.active_frames)))return r.code(409).send({ok:false});')
    text = once(text, 'headers:XIn(await ZIn(e)),redirect:"error"', 'headers:{...XIn(await ZIn(e)),"x-release-generation":e.started_at},redirect:"error"')
    for entry in ['dispatch(e){this.executeRequest', 'class y_r{_frames=new Map;register(e,t,n,r,o){let s=new Date']:
        prefix, tail = entry.rsplit('{', 1)
        text = once(text, entry, prefix+'{if('+local+')csRelease.checkDispatch();'+tail)
    entry = 'async executeRequest(e){return YF(this.services.providers,()=>this._executeRequestInner(e))}'
    text = once(text, entry, entry.replace('return YF', 'if('+local+')return csRelease.execute(()=>YF(this.services.providers,()=>this._executeRequestInner(e)));return YF'))
    staged = 'if(c==="/daemon/shutdown"&&i.method==="POST"){'
    text = once(text, staged, staged+'if('+local+'){l(409,{ok:false});return}')
    for name in ['LYe','Gmo']:
        begin = text.index('function '+name+'(e){'); end = text.index('}',begin)
        body = text[begin:end]; text = once(text, body, body.replace('??0','??('+local+'?null:0)'))
    # Re-encode one static ASCII template to keep the fixed native section size.
    import base64, re, zlib
    literal, = re.findall(r'vZl=`(def _operon_unpack[^`$\\\\]+)`', text)
    packed = base64.b64encode(zlib.compress(literal.encode())).decode()
    assert zlib.decompress(base64.b64decode(packed)).decode() == literal
    text = once(text, 'vZl=`'+literal+'`', 'vZl=Ft("node:zlib").inflateSync(Buffer.from("'+packed+'","base64")).toString()')
    payload = text.encode()
    if len(payload) > b-a: raise ValueError('Bun JS exceeds original slot')
    return original[:a] + payload.ljust(b-a) + original[b:]



NOTICE = 'Showing cached Claude directory connectors. The directory is currently unavailable, so this list may be out of date.'
GUARD = 'function Nd({health:t,localMode:s}){if(s&&!t?.ok&&(t?.reason==="missing_scope"||t?.reason==="no_org"||t?.reason==="http_error"&&(t.status===401||t.status===403)))return t.servingStale?e.jsx("p",{className:"mb-4 text-footnote text-text-300","data-testid":"local-connector-directory-note",children:' + json.dumps(NOTICE) + '}):null;return e.jsx(OriginalDirectoryNotice,{health:t})}function OriginalDirectoryNotice({health:t}){'


def patch_connectors(text, entry):
    anchors = ('function kd(){const t=', 'e.jsx(Nd,{health:r})', 'function Nd({health:t}){')
    if any(text.count(anchor) != 1 for anchor in anchors) or f'from"./{entry}"' not in text:
        raise RuntimeError('Unexpected connectors module')
    return (f'import{{cO as useConnectorAuth}}from"./{entry}";\n' + text
            .replace(anchors[0], 'function kd(){const connectorLocalMode=useConnectorAuth()?.api_mode===!0;const t=')
            .replace(anchors[1], 'e.jsx(Nd,{health:r,localMode:connectorLocalMode})')
            .replace(anchors[2], GUARD))


