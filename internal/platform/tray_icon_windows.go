//go:build windows

package platform

import "fyne.io/systray"

// applyTrayIcon uses the coloured ICO with multiple sizes on Windows.
func (t *TrayManager) applyTrayIcon() {
	systray.SetIcon(t.trayIconWindows)
	t.logSystem("Tray icon: Windows ICO")
}
