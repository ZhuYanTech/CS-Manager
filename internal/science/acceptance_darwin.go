//go:build e2e

package science

import (
	"errors"
	"net/http"
	"os"
)

// UseOfflineFeed blocks downloads in an isolated GUI test. A nonempty
// checks path records whether the app only requested the update manifest.
func UseOfflineFeed(checks string) {
	releaseHTTP.Transport = offlineAcceptanceTransport{checks: checks}
}

type offlineAcceptanceTransport struct{ checks string }

func (t offlineAcceptanceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.checks != "" {
		// Count only manifest attempts. Any attempt to fetch a binary must
		// fail the offline install test, even when a later fallback succeeds.
		mark := "F"
		if req.Method != http.MethodGet || req.URL.String() != releaseBase+"app-update-darwin-arm64.json" {
			mark = "X"
		}
		f, err := os.OpenFile(t.checks, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
		if err != nil {
			panic(err)
		}
		_, err = f.WriteString(mark)
		if err = errors.Join(err, f.Close()); err != nil {
			panic(err)
		}
	}
	return nil, errors.New("离线验收已关闭官方更新请求")
}
