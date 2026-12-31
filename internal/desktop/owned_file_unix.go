//go:build linux || darwin

package desktop

import "github.com/ZhuYanTech/CS-Manager/internal/ownedfile"

func subscriptionOutput(path string) ([]byte, error) { return ownedfile.Read(path, 8<<20, false) }
