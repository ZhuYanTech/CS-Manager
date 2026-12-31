package desktop

import (
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo/ui"
)

// Exercise both native panels inside the shared launcher even on a Mac.
func TestPortableLaunchPanelsFit(t *testing.T) {
	for _, panel := range []string{"windows", "linux", "linux-deps", "custom"} {
		t.Run(panel, func(t *testing.T) {
			running := true
			w := window{ready: true, path: "Ubuntu", npmStatus: "已是最新版本"}
			w.showUpdateStatus = true
			w.state.Installed.Version = science.Version
			w.state.WSLLinux = []string{"Ubuntu", "Debian"}
			w.state.WSL = []science.RuntimeInstall{{Distro: w.path, Version: science.Version, Running: &running}}
			w.state.Linux = &science.LinuxHost{Distro: "Ubuntu 24.04 LTS", ID: "ubuntu", Active: &running, Desktop: true}
			labels := []string{"打开网页端", "停止 CS 后台", "刷新状态"}
			switch panel {
			case "linux-deps":
				w.state.Linux.Missing = []string{"socat"}
				w.state.Linux.RuntimeError = strings.Repeat("无法连接后台。", 25)
				w.state.Linux.SandboxIssue = strings.Repeat("请检查运行环境。", 25)
				labels[0] = "安装系统依赖"
			case "custom":
				w.workspaceMode = localWorkspaceMode
				w.subscription = &subscriptionSource{}
				w.portable = &portableLauncher{session: &mockProject{}, target: "Debian", choice: modelPrefs{Model: strings.Repeat("long-model-id", 9)}}
				labels = []string{"重新打开", "停止自定义后台"}
			}
			view := func(c *ui.Context) {
				c.SetTheme(launcherTheme(c, w.workspaceMode == localWorkspaceMode))
				w.pageFrame(c, w.currentTab(), func() {
					w.launchFrame(c, func(launchSpacing) {
						switch panel {
						case "windows":
							w.distroPicker(c)
							w.wslView(c)
						case "custom":
							w.distroPicker(c)
							w.portableControls(c, w.path, true)
						default:
							w.linuxView(c)
						}
					})
				})
			}
			for _, size := range [][2]int{{620, 410}, {900, 660}} {
				screen := ui.NewTester(view, size[0], size[1])
				footer, ok := screen.Find(w.npmStatus)
				if !ok {
					t.Fatal("missing update status")
				}
				var prev ui.Rect
				for _, label := range labels {
					button, ok := screen.AccessByRole(ui.RoleButton, label)
					r := button.Bounds
					if !ok || button.Offscreen || r.X < prev.X+prev.W || r.X+r.W > float32(size[0]) || r.Y+r.H > footer.Y || r.H < 30 {
						t.Fatalf("%s at %v outside action row, footer %v", label, r, footer)
					}
					if prev.W != 0 && (r.W != prev.W || r.H != prev.H || r.Y != prev.Y) {
						t.Fatalf("%s at %v does not align with %v", label, r, prev)
					}
					prev = r
				}
			}
		})
	}
}
