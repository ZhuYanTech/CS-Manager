package workspaceassets

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
)

func cliSource(source string) (string, error) {
	const (
		local  = `process.env.CS_LOCAL_MODE==="1"`
		helper = `Ft(process.env.CS_LOCAL_MODULE)`
		script = `<script>(async()=>{try{var r=await fetch(${Cul(sNt(e,t,"/api/me"))},{credentials:"same-origin",cache:"no-store"});if(r.ok){var a=document.getElementById("op-authed");var f=document.getElementById("op-signin");if(a)a.hidden=false;if(f)f.hidden=true;}}catch(e){}})();</script>`
	)
	entry, err := rewrite(source,
		// The daemon still checks the browser's nonce, session cookie and Origin.
		insert(`Ft=import.meta.require;`, `const csRelease=Ft(Ft("path").resolve(process.execPath,"../../release-bootstrap.cjs"));csRelease.configure();`),
		insert(`function U2(e,t){`, `if(`+local+`)return `+helper+`.client(mHn,De);`),
		edit{`async resolve(e,t,n){if(this.tokenStore`, `async resolve(e,t,n){if(` + local + `)return{source:"local_api"};if(this.tokenStore`},
		insert(`s=n?.toLowerCase();`, `if(`+local+`)return `+helper+`.models(De(),t,Fr);`),
		insert(`let{user:n,model:r,effort:o}=ln(v1s.extend({user:Cn}),t);`, `if(`+local+`)return `+helper+`.selection(De(),t,Fr);`),
		insert(`function KA(e,t,n,r,o){`, `if(`+local+`)return `+helper+`.defaultModel(De());`),
		insert(`e.get("/api/auth/status",async(n)=>{`, `if(`+local+`)return `+helper+`.status(e,n);`),
		insert(`function MVd(){`, `if(`+local+`)return process.env.CS_LOCAL_WEB_DIST;`),
		insert(`e.get("/api/preferences/host-home",{preHandler:mN},()=>({path:FNn.homedir()})),`, local+`&&e.post("/api/preferences/choose-folder",{preHandler:mN},csRelease.pickFolder),`),
		edit{script, `${` + local + `?` + helper + ".nonceScript():`" + script + "`}"},
		edit{`oLt=aLt.homedir();`, `oLt=` + local + `?process.env.CS_LOCAL_HOME:aLt.homedir();`},

		edit{`_effectiveEffort(){let e=this.state.effort??void 0`, `_effectiveEffort(){let e=this.state.effort??(` + local + `?` + helper + `.defaultEffort(De()):void 0)`},
		edit{`models_source:Uo(["last_good","fallback"])`, `models_source:Uo(["last_good","fallback","local_api"])`},
		edit{`model_list_source:bc("selector")`, `model_list_source:Uo(["selector","local_api"])`},
		insert(`function sE(e,t){`, `if(`+local+`&&!BVl(e??""))return 8192;`),

		// The macOS read policy normally protects only os.homedir(), which
		// points at Manager's private HOME. Keep the native path checks, rule
		// encoder and profile limits for both trees, without aliasing them.
		insert(`t.value="sandbox-init";try{await Y2a()`, `;await csRelease.validateSandbox(Nx)`),
		edit{`i.some((kt)=>be.resolved.startsWith(kt+"/"))`, `[csRelease.accountHome,...i].some((kt)=>be.resolved.startsWith(kt+"/"))`},
		edit{`i.some((Ze)=>Se.startsWith(Ze+"/"))`, `[csRelease.accountHome,...i].some((Ze)=>Se.startsWith(Ze+"/"))`},
		edit{`for(let E of e.homeDenySpellings){`, `for(let [E,csReads,csLinks] of csRelease.readHomes(e)){`},
		edit{`for(let A of e.homeReadReallows){let N=`, `for(let A of csReads){let N=`},
		edit{`for(let A of e.homeReadLinkFaces){let N=`, `for(let A of csLinks){let N=`},

		// Local workspaces skip automatic environment setup and upstream updates.
		insert(`function YNn(e){`, `if(`+local+`)return;`),
		edit{`v.startSkeletonProvisioning(),ZIn(`, `(` + local + `||v.startSkeletonProvisioning()),ZIn(`},
		insert(`async ensureDefaultEnvironments(e){`, `if(`+local+`)return;`),
		edit{`supportsLocal(){return!0}supportsBundled(){return!0}`, `supportsLocal(){return!0}supportsBundled(){return!(` + local + `)}`},
		edit{`let ee=q.update.auto_update;if(L)q.update.auto_update=!1;`, `csRelease.validateServe(q,U,v,A);let ee=q.update.auto_update&&!(` + local + `);if(L||` + local + `)q.update.auto_update=!1;`},
		edit{`noAutoUpdate:L,autoUpdateInConfig:ee,`, `noAutoUpdate:L||` + local + `,autoUpdateInConfig:ee,`},
		edit{`Ne(_e);let qe=async(Ot,xe=!0)`, `if(` + local + `)throw Error("Existing daemon has a different build");Ne(_e);let qe=async(Ot,xe=!0)`},
		edit{`:x?8765:void 0,T=process.argv.includes("--port")`, `:x&&process.env.CS_LOCAL_MODE!=="1"?8765:void 0,T=process.argv.includes("--port")`},

		// Retain native encryption and key creation, with a verified private home.
		edit{`function dbo(e,t=Yfl(Or.join(e,"encryption.key")),n=[])`, `function dbo(e,t=csRelease.fileKeysOnly(e)?null:Yfl(Or.join(e,"encryption.key")),n=[])`},
		insert(`if(o.every((x)=>c(x,y[x])))return g(y);`, `csRelease.requireFreshKeys(e);`),

		// The Manager owns the authenticated shutdown session. Keep the daemon's
		// generation, activity and dispatch guards in place while it drains.
		edit{`if(!await ag(e)){if(zk())`, `if(` + local + `)throw Error("Stop this workspace from CS Manager");if(!await ag(e)){if(zk())`},
		insert(`e.post("/daemon/shutdown",async(n,r)=>{`, `if(`+local+`&&(n.headers["x-release-generation"]!==t.started_at||!csRelease.beginShutdown(e.ctx?.services?.gateway?.active_frames)))return r.code(409).send({ok:false});`),
		insert(`dispatch(e){`, `if(`+local+`)csRelease.checkDispatch();`),
		edit{`class Owr{_frames=new Map;register(e,t,n,r,o){let s=new Date`, `class Owr{_frames=new Map;register(e,t,n,r,o){if(` + local + `)csRelease.checkDispatch();let s=new Date`},
		insert(`async executeRequest(e){`, `if(`+local+`)return csRelease.execute(()=>cD(this.services.providers,()=>`+helper+`.withFrameModel(e.model,De(),()=>this._executeRequestInner(e))));`),
		insert(`if(c==="/daemon/shutdown"&&i.method==="POST"){`, `if(`+local+`){l(409,{ok:false});return}`),
		edit{`function TVe(e){return e.ctx?.services?.gateway?.active_frames?.count?.()??0}`, `function TVe(e){return e.ctx?.services?.gateway?.active_frames?.count?.()??(` + local + `?null:0)}`},
		edit{`function wyo(e){return e.ctx?.services?.gateway?.active_frames?.getRootFrameIds?.().length??0}`, `function wyo(e){return e.ctx?.services?.gateway?.active_frames?.getRootFrameIds?.().length??(` + local + `?null:0)}`},
	)
	if err != nil {
		return "", err
	}
	return compactEntry(entry)
}

// Reclaim space only in two bounded groups of UI messages and one static
// string literal. The original entry slot and all native offsets stay fixed.
func compactEntry(source string) (string, error) {
	var edits []edit
	for _, bounds := range [][2]string{
		{`async function Vln(e,t){`, `function tyt(){`},
		{`async function _$i(e,t){`, `async function y$i(e,t){`},
	} {
		start, end := strings.Index(source, bounds[0]), strings.Index(source, bounds[1])
		if start < 0 || end <= start {
			return "", errors.New("模型设置函数边界不匹配")
		}
		region := source[start:end]
		for _, message := range []string{
			`"Model list unavailable (credential lookup failed). Showing defaults; retry shortly."`,
			`"[ops.system.models] the first list call got HTTP 401; the retry with a rotated token was accepted"`,
			`"Not signed in, or your session has expired. Please sign out and sign in again."`,
			`"Choose the model the effort level applies to, or reset the model first and then set the effort."`,
			`"Your organization sets the default model, so it can't be changed here. You can still choose a model and reasoning effort for a single session."`,
			`"Your organization's model settings did not accept that selection; the model list has been refreshed \u2014 choose again."`,
			`"Your organization's model settings didn't accept this change, so the selection was not saved. Sign in again and try once more."`,
		} {
			if strings.Count(region, message) > 1 {
				return "", errors.New("模型设置错误消息重复")
			}
			region = strings.Replace(region, message, `"Model settings unavailable"`, 1)
		}
		edits = append(edits, edit{source[start:end], region})
	}
	unpacker, err := packUnpacker(source, "enc", "Ft")
	if err != nil {
		return "", err
	}
	return rewrite(source, append(edits, unpacker)...)
}

// The generated variable names differ across Bun targets, but the unpacker
// itself must remain a single plain string without escapes or interpolation.
func packUnpacker(source, variable, require string) (edit, error) {
	literal := regexp.MustCompile(regexp.QuoteMeta(variable)+"=`(def _operon_unpack[^`$\\\\]+)`").FindAllStringSubmatch(source, 2)
	if len(literal) != 1 {
		return edit{}, errors.New("未找到唯一的静态解包脚本")
	}
	var compressed bytes.Buffer
	w := zlib.NewWriter(&compressed)
	if _, err := w.Write([]byte(literal[0][1])); err != nil {
		return edit{}, err
	}
	if err := w.Close(); err != nil {
		return edit{}, err
	}
	packed := base64.StdEncoding.EncodeToString(compressed.Bytes())
	return edit{literal[0][0], variable + "=" + require + `("node:zlib").inflateSync(Buffer.from("` + packed + `","base64")).toString()`}, nil
}
