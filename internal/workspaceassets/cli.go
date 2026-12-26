package workspaceassets

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"errors"
	"regexp"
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
		// Keep native credentials, org selection and auth/status intact. This pinned
		// build has no official entitlement for external inference: do not route a
		// request locally, or silently send a custom-workspace prompt upstream.
		insert(`if(!t)throw new hk("This build requires signing in with your Claude account. API keys are not supported.");`, `if(`+local+`)csRelease.denyCustomRoute();`),
		insert(`async function Vln(e,t){`, `if(`+local+`)csRelease.denyCustomRoute();`),
		insert(`async function _$i(e,t){`, `if(`+local+`)csRelease.denyCustomRoute();`),
		insert(`function MVd(){`, `if(`+local+`)return process.env.CS_LOCAL_WEB_DIST;`),
		insert(`e.get("/api/preferences/host-home",{preHandler:mN},()=>({path:FNn.homedir()})),`, local+`&&e.post("/api/preferences/choose-folder",{preHandler:mN},csRelease.pickFolder),`),
		edit{script, `${` + local + `?` + helper + ".nonceScript():`" + script + "`}"},
		edit{`oLt=aLt.homedir();`, `oLt=` + local + `?process.env.CS_LOCAL_HOME:aLt.homedir();`},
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
		insert(`async executeRequest(e){`, `if(`+local+`)csRelease.denyCustomRoute();`),
		insert(`if(c==="/daemon/shutdown"&&i.method==="POST"){`, `if(`+local+`){l(409,{ok:false});return}`),
		edit{`function TVe(e){return e.ctx?.services?.gateway?.active_frames?.count?.()??0}`, `function TVe(e){return e.ctx?.services?.gateway?.active_frames?.count?.()??(` + local + `?null:0)}`},
		edit{`function wyo(e){return e.ctx?.services?.gateway?.active_frames?.getRootFrameIds?.().length??0}`, `function wyo(e){return e.ctx?.services?.gateway?.active_frames?.getRootFrameIds?.().length??(` + local + `?null:0)}`},
	)
	if err != nil {
		return "", err
	}
	return compactEntry(entry)
}

// Reclaim space losslessly from one static string literal. The original entry
// slot and all native authentication and organization diagnostics stay intact.
func compactEntry(source string) (string, error) {
	var edits []edit
	literal := regexp.MustCompile("enc=`(def _operon_unpack[^`$\\\\]+)`").FindAllStringSubmatch(source, 2)
	if len(literal) != 1 {
		return "", errors.New("未找到唯一的静态解包脚本")
	}
	var compressed bytes.Buffer
	w := zlib.NewWriter(&compressed)
	if _, err := w.Write([]byte(literal[0][1])); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	packed := base64.StdEncoding.EncodeToString(compressed.Bytes())
	edits = append(edits, edit{literal[0][0], `enc=Ft("node:zlib").inflateSync(Buffer.from("` + packed + `","base64")).toString()`})
	return rewrite(source, edits...)
}
