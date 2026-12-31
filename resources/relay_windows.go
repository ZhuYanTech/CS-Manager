package resources

import "embed"

// The tracked README keeps ordinary builds usable before make wsl-relay
// has generated the Linux executable for Windows distribution.
//
//go:embed wsl
var wslResources embed.FS

func WSLRelay() ([]byte, error) {
	return wslResources.ReadFile("wsl/manager-relay-linux-amd64")
}
