// Package workspace contains the same model adapter for all desktop hosts.
package workspace

import _ "embed"

//go:embed release-bootstrap.cjs
var Bootstrap []byte

//go:embed local-runtime.cjs
var Adapter []byte

//go:embed folder-picker.js
var FolderPicker []byte
