// The Windows package embeds this headless helper. Codex and the user's
// credentials always stay on the Windows side of the process pipes.
package main

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/hostrelay"
	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace"
	"github.com/ZhuYanTech/CS-Manager/resources/workspace"
)

func main() {
	var session *linuxworkspace.Session
	defer func() {
		if session != nil {
			session.Close()
		}
	}()
	hostrelay.Run(context.Background(), os.Stdin, os.Stdout, func(parent context.Context, cmd hostrelay.Command, models http.Handler) hostrelay.Reply {
		ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
		defer cancel()
		var err error
		var target string
		switch {
		case cmd.Action == "open" && session == nil:
			session, err = linuxworkspace.Open(ctx, "", cmd.Model, cmd.Provider, workspace.Bootstrap, workspace.Adapter, models)
		case cmd.Action == "url" && session != nil:
			target, err = session.URL(ctx)
		case cmd.Action == "stop":
			if session != nil {
				err = session.Stop(ctx)
			} else {
				err = linuxworkspace.Stop(ctx)
			}
		default:
			return hostrelay.Reply{Error: "自定义工作区状态已变化，请重新打开。"}
		}
		if err != nil {
			return hostrelay.Reply{Error: err.Error()}
		}
		return hostrelay.Reply{URL: target}
	})
}
