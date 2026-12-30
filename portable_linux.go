package main

import (
	"context"
	"net/http"
	"os/exec"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace"
	"github.com/ZhuYanTech/CS-Manager/resources/workspace"
)

func openPortable(ctx context.Context, source, model, provider string, models http.Handler) (portableSession, error) {
	return linuxworkspace.Open(ctx, source, model, provider, workspace.Bootstrap, workspace.Adapter, models)
}

func stopPortable(ctx context.Context, _ string) error { return linuxworkspace.Stop(ctx) }

func openBrowser(target string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xdg-open", target)
	cmd.WaitDelay = time.Second
	return cmd.Run()
}
