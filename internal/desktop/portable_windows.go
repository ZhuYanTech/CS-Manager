package desktop

import (
	"context"
	"net/http"

	"github.com/ZhuYanTech/CS-Manager/internal/hostrelay"
)

type wslProject struct {
	*hostrelay.Host
	cancel context.CancelFunc
}

func connectRelay(ctx context.Context, distro string, models http.Handler) (*wslProject, error) {
	// The WSL process outlives the startup timeout. Cancel it explicitly on
	// disconnect, or if opening the session fails.
	lifetime, cancel := context.WithCancel(context.Background())
	detach := context.AfterFunc(ctx, cancel)
	defer detach()
	cmd, err := relayCommand(lifetime, distro)
	if err != nil {
		cancel()
		return nil, err
	}
	host, err := hostrelay.Start(cmd, models)
	if err != nil {
		cancel()
		return nil, err
	}
	return &wslProject{host, cancel}, nil
}

func openPortable(ctx context.Context, distro, model, provider string, models http.Handler) (portableSession, error) {
	s, err := connectRelay(ctx, distro, models)
	if err != nil {
		return nil, err
	}
	if _, err = s.Call(ctx, hostrelay.Command{Action: "open", Model: model, Provider: provider}); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}
func (s *wslProject) URL(ctx context.Context) (string, error) {
	return s.Call(ctx, hostrelay.Command{Action: "url"})
}
func (s *wslProject) Stop(ctx context.Context) error {
	_, err := s.Call(ctx, hostrelay.Command{Action: "stop"})
	return err
}
func (s *wslProject) Close() { s.Host.Close(); s.cancel() }

func stopPortable(ctx context.Context, distro string) error {
	s, err := connectRelay(ctx, distro, http.NotFoundHandler())
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Stop(ctx)
}
