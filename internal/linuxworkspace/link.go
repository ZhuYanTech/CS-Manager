package linuxworkspace

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var errURL = errors.New("无法获取有效的自定义模式一次性链接，请重试。")

// The pinned CLI emits a 32-byte nonce encoded as lowercase hexadecimal.
var linkPattern = regexp.MustCompile(`^http://(?:127\.0\.0\.1|localhost|\[::1\]):([0-9]+)/\?nonce=[0-9a-f]{64}$`)

// Validate the exact link on the desktop host as well. The Windows shell
// must never receive an arbitrary URI from the selected WSL distribution.
func ValidLink(raw string) bool {
	match := linkPattern.FindStringSubmatch(raw)
	if match == nil {
		return false
	}
	port, err := strconv.ParseUint(match[1], 10, 16)
	return err == nil && port > 0 && match[1] == strconv.FormatUint(port, 10)
}

func checkedURL(raw string, port int) (string, error) {
	var link string
	for _, field := range strings.Fields(raw) {
		if !strings.Contains(field, "://") {
			continue
		}
		match := linkPattern.FindStringSubmatch(field)
		if link != "" || port < 1 || port > 65535 || match == nil || match[1] != strconv.Itoa(port) {
			return "", errURL
		}
		link = field
	}
	if link == "" {
		return "", errURL
	}
	return link, nil
}
