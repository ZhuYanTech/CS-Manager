'use strict';
// Loaded only by the pinned candidate's explicit CS_LOCAL_MODE=1 branches.
function active() {
  if (process.env.CS_LOCAL_MODE !== '1') throw Error('Local API mode is disabled');
  const url = new URL(process.env.CS_LOCAL_BASE_URL);
  if (process.env.CS_LOCAL_BASE_URL !== url.origin || url.protocol !== 'http:' || !['127.0.0.1', '[::1]'].includes(url.hostname)) {
    throw Error('Candidate requires the verified loopback API');
  }
  return url.origin;
}
// Only the already validated local nonce interstitial embeds this script.
// Keep the native one-use nonce POST and the browser's own cookie/CSRF session.
const NONCE_SCRIPT = '<script>document.addEventListener("DOMContentLoaded",()=>{const u=new URL(location.href),n=u.searchParams.get("nonce"),f=document.querySelectorAll("#op-signin form");if(u.protocol!=="http:"||!["localhost","127.0.0.1","[::1]"].includes(u.hostname)||u.pathname!=="/"||!n||f.length!==1)return;const x=f[0],h=x.querySelectorAll("input[type=hidden][name=nonce]"),d=x.querySelectorAll("input[type=hidden][name=dest]");if(x.method!=="post"||x.action!==new URL("/api/auth/nonce",u).href||h.length!==1||h[0].value!==n||d.length!==1||x.dataset.operonShellSubmitted)return;x.dataset.operonShellSubmitted="1";x.requestSubmit()},{once:true})</script>';
function nonceScript() { active(); return NONCE_SCRIPT; }
module.exports = {nonceScript};
