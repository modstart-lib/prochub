//go:build !darwin && !windows && !linux

package platform

import "fyne.io/systray"

// applyTrayIcon uses the generic monochrome glyph on other Unix platforms.
func (t *TrayManager) applyTrayIcon() {
	systray.SetIcon(t.trayIcon)
	t.logSystem("Tray icon: default glyph")
}
