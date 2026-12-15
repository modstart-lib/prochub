//go:build linux

package platform

import "fyne.io/systray"

// applyTrayIcon selects the glyph that contrasts with the desktop panel. The
// StatusNotifierItem icon is a plain pixmap (fyne.io/systray ignores template
// icon bytes on Linux), so the desktop panel cannot recolour it for us.
func (t *TrayManager) applyTrayIcon() {
	icon := t.trayIcon
	description := "light panel (dark glyph)"
	if detectLinuxDarkTrayTheme() {
		if len(t.trayIconWhite) > 0 {
			icon = t.trayIconWhite
			description = "dark panel (light glyph)"
		} else {
			description = "dark panel (white glyph missing, falling back to dark glyph)"
		}
	}
	systray.SetIcon(icon)
	t.logSystem("Tray icon: %s", description)
}
