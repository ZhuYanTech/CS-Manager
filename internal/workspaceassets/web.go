package workspaceassets

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	indexScript     = "index-hy9frvzd.js"
	panelScript     = "ControlPanelModal-eydnf6zm.js"
	projectScript   = "ProjectSettings-kkg1tokm.js"
	connectorScript = "CapabilitiesPage-ihqyxm3v.js"
)

func webFiles(data, picker []byte) (map[string][]byte, error) {
	web, err := unpackWeb(data)
	if err != nil {
		return nil, err
	}
	if err := replacePicker(web, picker); err != nil {
		return nil, err
	}
	if err := adaptModelUI(web); err != nil {
		return nil, err
	}
	key := "assets/" + indexScript
	text, err := applyNativeDownloads(string(web[key]))
	if err != nil {
		return nil, err
	}
	text, err = applyNativeSignIn(text)
	if err != nil {
		return nil, err
	}
	web[key] = []byte(text)
	return relabel(web)
}

// Both pinned distributions ship identical web assets. Only the native macOS
// web view needs a Finder picker and special handling for WKDownload.
func adaptModelUI(web map[string][]byte) error {
	for script, changes := range map[string][]edit{
		indexScript: {
			{`(t==null?void 0:t.authenticated)===!1){const i=e.pathname+e.search;`, `(t==null?void 0:t.authenticated)===!1&&t.api_mode!==!0){const i=e.pathname+e.search;`},
			{`if(e.settled)return((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"`, `if(e.settled)return e.auth?.api_mode===!0||((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"`},
			{`models_source:Ir(["last_good","fallback"])`, `models_source:Ir(["last_good","fallback","local_api"])`},
			{`model_list_source:Ws("selector")`, `model_list_source:Ir(["selector","local_api"])`},
			{`if(!e||e.model_list_source!=="selector")return null;`, `if(!e||!["selector","local_api"].includes(e.model_list_source))return null;`},
			{`defaultModelId:u}=e,d=Vw();f.useEffect(()=>{const h=xIe(`, `defaultModelId:u}=e,d=Vw(),localAPI=Wi()?.api_mode===true;f.useEffect(()=>{if(localAPI)return;const h=xIe(`},
			{`},[t,n,r,s,o,i,l,c,d,u])}`, `},[t,n,r,s,o,i,l,c,d,u,localAPI])}`},
		},
		panelScript: {
			{`Bt&&(Ke||Se||zt&&ut)&&e.jsxs(me,{title:"Account"`, `D?.api_mode?e.jsx(me,{title:"Local API",children:e.jsx(W,{label:"Model source",description:"Models are supplied by your local API."})}):Bt&&(Ke||Se||zt&&ut)&&e.jsxs(me,{title:"Account"`},
			{`label:"Default model",description:ot?`, `label:"Default model",description:!D?.api_mode&&ot?`},
		},
		projectScript: {
			{`if(!a)return v;const m=()=>_e();`, `if(!a)return v;if(a.api_mode)return n.jsxs(B.Root,{children:[n.jsx(B.Trigger,{render:n.jsx(W,{variant:"ghost",iconOnly:!0,size:s,icon:"Settings","aria-label":"Local API settings","data-testid":"account-menu-trigger"})}),n.jsxs(B.Popup,{side:t?"bottom":"top",align:"end",children:[n.jsx(B.Header,{children:"Local API"}),e&&n.jsx(B.Item,{icon:"Settings",onClick:e,children:"Settings"}),n.jsx(Be,{})]})]});const m=()=>_e();`},
		},
		connectorScript: {
			{`function Rd(){const t=pe("mcp","listConnectors")`, `function Rd(){const localMode=useConnectorAuth()?.api_mode===!0;const t=pe("mcp","listConnectors")`},
			{`e.jsx(Dd,{health:r})`, `e.jsx(Dd,{health:r,localMode})`},
			{`function Dd({health:t}){`, `function Dd({health:t,localMode}){if(localMode&&!t?.ok&&(t?.reason==="missing_scope"||t?.reason==="no_org"||t?.reason==="http_error"&&(t.status===401||t.status===403)))return t.servingStale?e.jsx("p",{className:"mb-4 text-footnote text-text-300","data-testid":"local-connector-directory-note",children:"Showing cached Claude directory connectors. The directory is currently unavailable, so this list may be out of date."}):null;`},
		},
	} {
		key := "assets/" + script
		text, err := rewrite(string(web[key]), changes...)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		if script == connectorScript {
			text = `import{cM as useConnectorAuth}from"./` + indexScript + "\";\n" + text
		}
		web[key] = []byte(text)
	}
	return nil
}

// WKDownload exposes only the initial URL. Fetch private files under the
// workspace origin without following redirects, then hand off a Blob URL.
func applyNativeDownloads(text string) (string, error) {
	const oldFetch = `credentials:"include",headers:ns()`
	const privateOptions = `mode:"same-origin",redirect:"error",credentials:"include"`
	const privateFetch = privateOptions + `,headers:ns()`
	const artifactFetch = `:this.getArtifactUrl(t),s=await fetch(r,{`
	const versionFetch = `:this.getVersionUrl(t),s=await fetch(r,{`
	const sessionBundleFetch = `Yv(s);return}const o=await fetch(s,{`
	const bundleFetch = `if(Zl.canAnchorDownload()){await this.anchorAuthPreflight(),Yv(n);return}const r=await fetch(n,{`
	const scriptBundleFetch = "ls(`/artifacts/${He(t)}/script-bundle`);" + bundleFetch
	const skillBundleFetch = "ls(`/skills/catalog/${He(t)}/download`);" + bundleFetch
	const bundlePost = `body:JSON.stringify(t),`
	const bundleEnd = `});if(ri(s),!s.ok){`
	const imageAction = `a.jsx("a",{href:u,...c.sha256?{target:"_blank",rel:"noreferrer"}:{download:nK(c.filename)},className:"text-accent-000 hover:underline",children:c.sha256?"Open file ↗":"Save file"})`
	const saveImage = `c.sha256?a.jsx("a",{href:u,target:"_blank",rel:"noreferrer",className:"text-accent-000 hover:underline",children:"Open file ↗"}):` +
		`a.jsx("button",{type:"button",className:"text-accent-000 hover:underline",children:"Save file",onClick:async event=>{` +
		`event.stopPropagation();` +
		`try{const response=await fetch(u,{` + privateFetch + `});ri(response);` +
		`if(!response.ok){Eu("Couldn’t save the file (HTTP "+response.status+"). Check that the file is still available and try again.");return}` +
		`dx(await response.blob(),c.filename)` +
		`}catch{Eu("Couldn’t save the file. Check that the workspace is running and try again.")}}})`
	return rewrite(text,
		edit{`static canAnchorDownload(){if(hI())return!1;const t=ku();if(t===""||t.startsWith("/")&&!t.startsWith("//"))return!0;try{return new URL(t).origin===window.location.origin}catch{return!1}}`,
			`static canAnchorDownload(){return!1}`},
		edit{artifactFetch + oldFetch, artifactFetch + privateFetch},
		edit{versionFetch + oldFetch, versionFetch + privateFetch},
		edit{sessionBundleFetch + oldFetch, sessionBundleFetch + privateFetch},
		edit{scriptBundleFetch + oldFetch, scriptBundleFetch + privateFetch},
		edit{skillBundleFetch + oldFetch, skillBundleFetch + privateFetch},
		// Retain El's CSRF handling for this POST.
		edit{bundlePost + `credentials:"include"` + bundleEnd, bundlePost + privateOptions + bundleEnd},
		edit{imageAction, saveImage},
	)
}

// Only the pre-grant dialog changes. Existing grants still use the native
// browser and all permission changes go through the original hostAccess API.
func replacePicker(web map[string][]byte, picker []byte) error {
	if !utf8.Valid(picker) || len(bytes.TrimSpace(picker)) == 0 {
		return errors.New("文件夹选择器脚本无效")
	}
	const start = `function Jtn({onClose:e})`
	const end = `function enn({className:e})`
	var main string
	for name, content := range web {
		if strings.HasSuffix(name, ".js") && bytes.Contains(content, []byte(start)) {
			if main != "" {
				return errors.New("多个 Web 脚本包含文件夹选择器")
			}
			main = name
		}
	}
	text := string(web[main])
	i := strings.Index(text, start)
	if i < 0 || strings.Count(text, start) != 1 {
		return errors.New("未找到唯一的文件夹选择器")
	}
	j := strings.Index(text[i:], end)
	if j < 0 {
		return errors.New("文件夹选择器边界不匹配")
	}
	updated, err := rewrite(text, edit{text[i : i+j], string(picker)})
	if err != nil {
		return err
	}
	web[main] = []byte(updated)
	return nil
}
