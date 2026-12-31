//go:build !darwin

package science

func (s *State) Ready() bool {
	if s.WSLStage != "" {
		return s.WindowsReady()
	}
	return s.Installed.Version == Version
}
