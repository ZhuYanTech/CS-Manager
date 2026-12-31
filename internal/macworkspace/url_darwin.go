package macworkspace

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

func CheckWindowURL(raw string, port int) (string, error) {
	invalid := errors.New("本地实例未返回匹配监听地址的工作区链接")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || strings.ContainsAny(raw, "\\\"'<> \r\n\t") {
		return "", invalid
	}
	p := ":" + strconv.Itoa(port)
	switch u.Host {
	case "127.0.0.1" + p, "localhost" + p, "[::1]" + p:
		return raw, nil
	}
	return "", invalid
}

func CheckLocalURL(raw string, port int) (string, error) {
	target, err := CheckWindowURL(raw, port)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(target)
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || (u.Path != "" && u.Path != "/") || u.Fragment != "" ||
		len(query) != 1 || len(query["nonce"]) != 1 || query.Get("nonce") == "" {
		return "", errors.New("工作区未返回有效的一次性打开链接")
	}
	return target, nil
}
