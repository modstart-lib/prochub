package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// linuxTrayProbe isolates the OS calls used to detect the desktop's light/dark
// appearance so the decision table can be tested without a live desktop.
type linuxTrayProbe struct {
	getenv    func(string) string
	homeDir   func() (string, error)
	readFile  func(string) ([]byte, error)
	gsettings func(schema, key string) string
}

func defaultLinuxTrayProbe() linuxTrayProbe {
	return linuxTrayProbe{
		getenv:    os.Getenv,
		homeDir:   os.UserHomeDir,
		readFile:  os.ReadFile,
		gsettings: gsettingsGet,
	}
}

// gsettingsGet runs gsettings with a short timeout so a broken dconf/dbus
// session can never delay the tray icon from appearing.
func gsettingsGet(schema, key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gsettings", "get", schema, key).Output()
	if err != nil {
		return ""
	}
	return strings.Trim(strings.TrimSpace(string(out)), "'\"")
}

// detectLinuxDarkTrayTheme reports whether the desktop panel is dark, so the
// tray should use the light glyph. The tray icon lives on the desktop panel,
// not inside the app window, so it follows the desktop appearance rather than
// ProcHub's own theme setting.
func detectLinuxDarkTrayTheme() bool {
	return detectLinuxDarkTrayThemeFrom(defaultLinuxTrayProbe())
}

func detectLinuxDarkTrayThemeFrom(p linuxTrayProbe) bool {
	if dark, ok := parseGTKTheme(p.getenv("GTK_THEME")); ok {
		return dark
	}

	desktop := strings.ToLower(p.getenv("XDG_CURRENT_DESKTOP"))

	// KDE Plasma panels follow the desktop color scheme stored in kdeglobals
	// (or the XDG config directory when overridden).
	if strings.Contains(desktop, "kde") || strings.Contains(desktop, "plasma") {
		if dark, ok := kdeDarkTheme(p); ok {
			return dark
		}
	}

	// GNOME Shell keeps its top panel dark in both its light and dark styles,
	// so the light glyph is the visible choice there. GTK_THEME above is the
	// explicit per-user override when someone really wants the opposite.
	if strings.Contains(desktop, "gnome") || strings.Contains(desktop, "unity") {
		return true
	}

	// Standard GTK preference on desktops such as XFCE, MATE, Cinnamon and
	// Budgie. "default" carries no preference, so fall through to the
	// configured GTK theme name.
	if scheme := strings.ToLower(p.gsettings("org.gnome.desktop.interface", "color-scheme")); scheme != "" {
		if strings.Contains(scheme, "prefer-dark") {
			return true
		}
		if strings.Contains(scheme, "prefer-light") {
			return false
		}
	}

	for _, schema := range []string{
		"org.gnome.desktop.interface",
		"org.cinnamon.desktop.interface",
		"org.mate.interface",
	} {
		if dark, ok := parseGTKTheme(p.gsettings(schema, "gtk-theme")); ok {
			return dark
		}
	}

	if dark, ok := xfceDarkTheme(p); ok {
		return dark
	}

	// Fall back to KDE's config even if XDG_CURRENT_DESKTOP is missing (for
	// example under some session managers).
	if dark, ok := kdeDarkTheme(p); ok {
		return dark
	}

	// Conservative default: light panel with the dark glyph, matching the
	// historical icon and most default desktop themes.
	return false
}

// parseGTKTheme accepts the forms used by GTK_THEME and gtk-theme:
// "Adwaita", "Adwaita-dark", "Adwaita:dark".
func parseGTKTheme(theme string) (dark bool, ok bool) {
	theme = strings.Trim(strings.TrimSpace(theme), "'\"")
	if theme == "" {
		return false, false
	}
	return strings.Contains(strings.ToLower(theme), "dark"), true
}

// parseDarkLightName only classifies names that explicitly carry a variant
// word, so ambiguous names such as "Breeze" fall through to other signals.
func parseDarkLightName(name string) (dark bool, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case lower == "":
		return false, false
	case strings.Contains(lower, "dark"):
		return true, true
	case strings.Contains(lower, "light"):
		return false, true
	default:
		return false, false
	}
}

func kdeDarkTheme(p linuxTrayProbe) (bool, bool) {
	path := configFilePath(p, "kdeglobals")
	if path == "" {
		return false, false
	}
	data, err := p.readFile(path)
	if err != nil {
		return false, false
	}
	sections := parseINI(string(data))
	for _, entry := range []struct{ section, key string }{
		{"General", "ColorScheme"},
		{"KDE", "LookAndFeelPackage"},
	} {
		if dark, ok := parseDarkLightName(sections[entry.section][entry.key]); ok {
			return dark, true
		}
	}
	for _, section := range []string{"Colors:Window", "Colors:View"} {
		if r, g, b, ok := parseRGB(sections[section]["BackgroundNormal"]); ok {
			// Rec. 601 luma; config values are 0-255.
			luma := (299*r + 587*g + 114*b) / 1000
			return luma < 128, true
		}
	}
	return false, false
}

func xfceDarkTheme(p linuxTrayProbe) (bool, bool) {
	path := configFilePath(p, filepath.Join("xfce4", "xfconf", "xfce-perchannel-xml", "xsettings.xml"))
	if path == "" {
		return false, false
	}
	data, err := p.readFile(path)
	if err != nil {
		return false, false
	}
	text := string(data)
	const marker = `name="ThemeName"`
	idx := strings.Index(text, marker)
	if idx < 0 {
		return false, false
	}
	rest := text[idx:]
	if end := strings.Index(rest, "</property>"); end >= 0 {
		rest = rest[:end]
	}
	valueIdx := strings.Index(rest, `value="`)
	if valueIdx < 0 {
		return false, false
	}
	rest = rest[valueIdx+len(`value="`):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return false, false
	}
	theme := strings.TrimSpace(rest[:end])
	if theme == "" {
		return false, false
	}
	return strings.Contains(strings.ToLower(theme), "dark"), true
}

func configFilePath(p linuxTrayProbe, rel string) string {
	if xdg := strings.TrimSpace(p.getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, rel)
	}
	home, err := p.homeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", rel)
}

func parseINI(data string) map[string]map[string]string {
	sections := make(map[string]map[string]string)
	section := ""
	for _, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			if sections[section] == nil {
				sections[section] = make(map[string]string)
			}
			continue
		}
		if section == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		sections[section][strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return sections
}

func parseRGB(value string) (r, g, b int, ok bool) {
	parts := strings.Split(strings.TrimSpace(value), ",")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	channels := make([]int, 3)
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return 0, 0, 0, false
		}
		channels[i] = n
	}
	return channels[0], channels[1], channels[2], true
}
