package desktop

import (
	"context"
	"net/http"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace"
	"github.com/ZhuYanTech/CS-Manager/resources/workspace"
)

func openPortable(ctx context.Context, source, model, provider string, models http.Handler) (portableSession, error) {
	return linuxworkspace.Open(ctx, source, model, provider, workspace.Bootstrap, workspace.Adapter, models)
}

func stopPortable(ctx context.Context, _ string) error { return linuxworkspace.Stop(ctx) }
