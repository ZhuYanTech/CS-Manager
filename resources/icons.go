// Package resources embeds desktop assets shared by the manager builds.
package resources

import _ "embed"

//go:embed icon.png
var ManagerIcon []byte

// Original ic08 PNG from the official 0.1.76 macOS application's electron.icns.
//
//go:embed science.png
var ScienceIcon []byte

//go:embed magpie.png
var MagpieIcon []byte

//go:embed chatgpt.png
var ChatGPTIcon []byte
