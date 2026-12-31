package workspaceassets

// Select the existing paste button on the native window's normal login page.
// In 0.1.76 P chooses the redirect button and z enables the paste flow.
// Keep the official redirect for organization reauth and error recovery.
func applyNativeSignIn(text string) (string, error) {
	const original = `const{redirect:P,paste:z}=eit(window.location.hostname),`
	const patched = `const{redirect:csRedirect,paste:z}=eit(window.location.hostname),` +
		`P=csRedirect&&!(z&&!O&&!n&&!e.has("auth_error")&&!e.has("error")&&/(?:^|\s)CSManagerWorkspace\/1(?=\s|$)/.test(navigator.userAgent)),`
	return rewrite(text, edit{original, patched})
}
