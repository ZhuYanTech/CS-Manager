package desktop

func (w *window) setMode(mode int) {
	w.workspaceMode, w.homeTask = mode, activity{}
	if mode == localWorkspaceMode && w.path != "" {
		w.selectSource()
	}
}
