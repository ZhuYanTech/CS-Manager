// Package chatgpt talks to the local, signed Codex app server over private
// pipes. Account management and all credentials stay with the official client.
package chatgpt

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
)

type rpcClient interface {
	call(method string, params any, result any) error
}

var (
	errProtocol = errors.New("ChatGPT 内置服务未正常响应，请更新应用后重试。")
	errRequest  = errors.New("ChatGPT 未接受此请求，请检查登录状态和模型权限。")
)

type message struct {
	ID     *int
	Method string
	Result json.RawMessage
	Error  json.RawMessage
}

// One outstanding request at a time. A dedicated server exits after each
// catalog refresh. Never return raw server messages (including error details).
type server struct {
	in  *bufio.Scanner
	out *json.Encoder
	id  int
}

func connect(r io.Reader, w io.Writer) (*server, error) {
	s := &server{in: bufio.NewScanner(io.LimitReader(r, 16<<20)), out: json.NewEncoder(w)}
	s.in.Buffer(nil, 2<<20)
	init := map[string]any{
		"clientInfo":   map[string]string{"name": "cs_manager", "title": "CS Manager", "version": "1.0"},
		"capabilities": map[string]bool{"experimentalApi": true},
	}
	var hello struct{ UserAgent string }
	if s.call("initialize", init, &hello) != nil || hello.UserAgent == "" ||
		s.out.Encode(map[string]string{"method": "initialized"}) != nil {
		return nil, errProtocol
	}
	return s, nil
}

func (s *server) call(method string, params any, result any) error {
	// Keep discovery read-only even if another caller is added later.
	switch method {
	case "initialize", "model/list", "account/rateLimits/read":
	case "account/read":
		flags, ok := params.(map[string]bool)
		if refresh, present := flags["refreshToken"]; !ok || !present || refresh || len(flags) != 1 {
			return errProtocol
		}
	default:
		return errProtocol
	}
	s.id++
	if s.out.Encode(map[string]any{"id": s.id, "method": method, "params": params}) != nil {
		return errProtocol
	}
	for {
		var m message
		if !s.in.Scan() || json.Unmarshal(s.in.Bytes(), &m) != nil || (m.ID == nil && m.Method == "") {
			return errProtocol
		}
		if m.ID == nil {
			continue
		}
		if *m.ID != s.id || m.Method != "" {
			// In particular, never approve server-initiated requests.
			return errProtocol
		}
		if m.Error != nil {
			return errRequest
		}
		if json.Unmarshal(m.Result, result) != nil {
			return errProtocol
		}
		return nil
	}
}
