//go:build darwin

package platform

import "fyne.io/systray"

// applyTrayIcon marks the glyph as a macOS template image, so the system menu
// bar renders it black on a light bar and white on a dark bar (including
// translucent/vibrant bars) instead of leaving a fixed dark glyph behind.
func (t *TrayManager) applyTrayIcon() {
	systray.SetTemplateIcon(t.trayIcon, t.trayIcon)
	t.logSystem("Tray icon: macOS template image")
}
