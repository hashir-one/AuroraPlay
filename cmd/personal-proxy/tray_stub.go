//go:build !windows

package main

type trayCallbacks struct {
	DriveLetter      func() string
	PendingDrafts    func() int
	IsSyncPaused     func() bool
	ToggleSyncPaused func()
	IsAutostart      func() bool
	ToggleAutostart  func()
	Quit             func()
}

type trayController struct{}

func startTrayController(_ trayCallbacks) *trayController { return &trayController{} }
func (t *trayController) Stop()                           {}
func (t *trayController) Notify(_, _ string)              {}
