package workspaceassets

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
)

// Windows prepares this same Linux executable for the selected WSL2 distro.
// Keep the source check and layout shared across hosts.
const (
	LinuxCLIHash  = "f13ccc0e22d92983f5fbf558360cd213cd8629694f00565aa09e281d03f058a0"
	linuxBunStart = 109068288
	linuxJSStart  = linuxBunStart + 8
	linuxJSEnd    = 125992755
	linuxWebStart = 127683031
)

// BuildLinux takes ownership of a private in-memory copy of the official
// 0.1.76 x86-64 CLI. Only the fixed entry slot is changed, after all checks.
// Never write the result over the official installation.
func BuildLinux(original []byte) ([]byte, map[string][]byte, error) {
	if len(original) <= linuxWebStart || fmt.Sprintf("%x", sha256.Sum256(original)) != LinuxCLIHash {
		return nil, nil, errors.New("Claude Science 0.1.76 Linux x64 CLI 指纹不匹配")
	}
	f, err := elf.NewFile(bytes.NewReader(original))
	if err != nil {
		return nil, nil, fmt.Errorf("读取 Linux CLI 失败: %w", err)
	}
	defer f.Close()
	bun := f.Section(".bun")
	if f.Class != elf.ELFCLASS64 || f.Machine != elf.EM_X86_64 || f.ByteOrder != binary.LittleEndian ||
		bun == nil || bun.Offset != linuxBunStart || bun.Size > uint64(len(original)-linuxBunStart) ||
		bun.Size != binary.LittleEndian.Uint64(original[linuxBunStart:])+8 || bun.Offset+bun.Size <= linuxWebStart ||
		!bytes.HasPrefix(original[linuxJSStart:], []byte("#!/usr/bin/env bun\n// @bun")) ||
		!bytes.HasPrefix(original[linuxJSEnd:], []byte("\x00// @bun")) {
		return nil, nil, errors.New("Linux CLI 的 Bun 段布局不匹配")
	}

	slot := original[linuxJSStart:linuxJSEnd]
	entry, err := linuxEntry(string(slot))
	if err != nil {
		return nil, nil, fmt.Errorf("构建 Linux 本机模型适配器失败: %w", err)
	}
	if len(entry) > len(slot) {
		return nil, nil, fmt.Errorf("Linux Bun 脚本超出原始空间 %d 字节", len(entry)-len(slot))
	}
	web, err := unpackWeb(original[linuxWebStart : bun.Offset+bun.Size])
	if err != nil {
		return nil, nil, err
	}
	if err := adaptModelUI(web); err != nil {
		return nil, nil, err
	}
	web, err = relabel(web)
	if err != nil {
		return nil, nil, err
	}
	copy(slot, entry)
	for i := len(entry); i < len(slot); i++ {
		slot[i] = ' '
	}
	return original, web, nil
}

// Linux has its own generated identifiers. Use literal, unique anchors for
// this one verified build. Keep native serve, url, status and stop handling,
// and leave session cookies, nonces, the sandbox and tool approvals intact.
func linuxEntry(source string) (string, error) {
	const (
		local  = `process.env.CS_LOCAL_MODE==="1"`
		helper = `Gt(process.env.CS_LOCAL_MODULE)`
		script = `<script>(async()=>{try{var r=await fetch(${ufl(ATt(e,t,"/api/me"))},{credentials:"same-origin",cache:"no-store"});if(r.ok){var a=document.getElementById("op-authed");var f=document.getElementById("op-signin");if(a)a.hidden=false;if(f)f.hidden=true;}}catch(e){}})();</script>`
	)
	unpacker, err := packUnpacker(source, "bnc", "Gt")
	if err != nil {
		return "", err
	}
	return rewrite(source,
		unpacker,
		insert(`Gt=import.meta.require;`, `const csRelease=Gt(Gt("path").resolve(process.execPath,"../../release-bootstrap.cjs"));csRelease.configure();`),
		insert(`function K3(e,t){`, `if(`+local+`)return `+helper+`.client(zYn,$e);`),
		edit{`async resolve(e,t,n){if(this.tokenStore`, `async resolve(e,t,n){if(` + local + `)return{source:"local_api"};if(this.tokenStore`},
		insert(`s=n?.toLowerCase();`, `if(`+local+`)return `+helper+`.models($e(),t,$r);`),
		insert(`let{user:n,model:r,effort:o}=cn(E1s.extend({user:An}),t);`, `if(`+local+`)return `+helper+`.selection($e(),t,$r);`),
		insert(`function HA(e,t,n,r,o){`, `if(`+local+`)return `+helper+`.defaultModel($e());`),
		edit{`_effectiveEffort(){let e=this.state.effort??void 0`, `_effectiveEffort(){let e=this.state.effort??(` + local + `?` + helper + `.defaultEffort($e()):void 0)`},
		edit{`models_source:Wo(["last_good","fallback"])`, `models_source:Wo(["last_good","fallback","local_api"])`},
		edit{`model_list_source:wc("selector")`, `model_list_source:Wo(["selector","local_api"])`},
		insert(`function iO(e,t){`, `if(`+local+`&&!pYl(e??""))return 8192;`),
		insert(`async executeRequest(e){`, `if(`+local+`)return p$(this.services.providers,()=>`+helper+`.withFrameModel(e.model,$e(),()=>this._executeRequestInner(e)));`),

		insert(`e.get("/api/auth/status",async(n)=>{`, `if(`+local+`)return `+helper+`.status(e,n);`),
		insert(`function KVd(){`, `if(`+local+`)return process.env.CS_LOCAL_WEB_DIST;`),
		edit{script, `${` + local + `?` + helper + ".nonceScript():`" + script + "`}"},
		edit{`ELt=ALt.homedir();`, `ELt=` + local + `?process.env.CS_LOCAL_HOME:ALt.homedir();`},

		// Use the private home and validate serve options before launch.
		edit{`function gbo(e,t=Lpl(Or.join(e,"encryption.key")),n=[])`, `function gbo(e,t=csRelease.fileKeysOnly(e)?null:Lpl(Or.join(e,"encryption.key")),n=[])`},
		insert(`if(o.every((x)=>c(x,y[x])))return g(y);`, `csRelease.requireFreshKeys(e);`),
		edit{`let ee=U.update.auto_update;if(L)U.update.auto_update=!1;`, `csRelease.validateServe(U,j,v,A);let ee=U.update.auto_update&&!(` + local + `);if(L||` + local + `)U.update.auto_update=!1;`},
		edit{`noAutoUpdate:L,autoUpdateInConfig:ee,`, `noAutoUpdate:L||` + local + `,autoUpdateInConfig:ee,`},
		insert(`function dNn(e){`, `if(`+local+`)return;`),
		edit{`v.startSkeletonProvisioning(),RPn(`, `(` + local + `||v.startSkeletonProvisioning()),RPn(`},
		insert(`async ensureDefaultEnvironments(e){`, `if(`+local+`)return;`),
		edit{`supportsLocal(){return!0}supportsBundled(){return!0}`, `supportsLocal(){return!0}supportsBundled(){return!(` + local + `)}`},
		edit{`Te(ge);let Ue=async(Et,xe=!0)`, `if(` + local + `)throw Error("Existing daemon has a different build");Te(ge);let Ue=async(Et,xe=!0)`},
		edit{`:x?8765:void 0,T=process.argv.includes("--port")`, `:x&&process.env.CS_LOCAL_MODE!=="1"?8765:void 0,T=process.argv.includes("--port")`},
	)
}
