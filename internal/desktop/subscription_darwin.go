package desktop

import (
	"context"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
)

func chatGPTApps() []string {
	// Find also checks standard install locations if Launch Services is unavailable.
	apps, _ := listMacApps()
	var paths []string
	for _, app := range apps {
		if app.ID == "com.openai.codex" || app.ID == "com.openai.chat" {
			paths = append(paths, app.Path)
		}
	}
	return paths
}

var newMacSubscription = func() *subscriptionSource {
	return &subscriptionSource{
		scan: func(ctx context.Context) (chatgpt.Catalog, error) {
			return chatgpt.Discover(ctx, chatGPTApps())
		},
	}
}
