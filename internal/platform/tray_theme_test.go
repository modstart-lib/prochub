package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// newTestProbe builds a linuxTrayProbe backed by in-memory env/files/settings.
func newTestProbe(env map[string]string, files map[string]string, settings map[string]string) linuxTrayProbe {
	return linuxTrayProbe{
		getenv: func(key string) string { return env[key] },
		homeDir: func() (string, error) {
			return env["HOME"], nil
		},
		readFile: func(path string) ([]byte, error) {
			if content, ok := files[path]; ok {
				return []byte(content), nil
			}
			return nil, os.ErrNotExist
		},
		gsettings: func(schema, key string) string {
			return settings[schema+"|"+key]
		},
	}
}

func TestDetectLinuxDarkTrayThemeGTKEnv(t *testing.T) {
	for _, tc := range []struct {
		theme string
		want  bool
	}{
		{"Adwaita:dark", true},
		{"Adwaita-dark", true},
		{"Adwaita", false},
		{"HighContrastInverse", false},
	} {
		probe := newTestProbe(map[string]string{"GTK_THEME": tc.theme}, nil, nil)
		if got := detectLinuxDarkTrayThemeFrom(probe); got != tc.want {
			t.Errorf("GTK_THEME=%q: got dark=%v, want %v", tc.theme, got, tc.want)
		}
	}
}

func TestDetectLinuxDarkTrayThemeDesktopRules(t *testing.T) {
	// GNOME Shell's top panel is dark even in light mode; an explicit
	// GTK_THEME still wins over the desktop heuristic.
	probe := newTestProbe(map[string]string{"XDG_CURRENT_DESKTOP": "ubuntu:GNOME"}, nil, nil)
	if !detectLinuxDarkTrayThemeFrom(probe) {
		t.Error("GNOME top panel should use the light glyph")
	}
	probe = newTestProbe(map[string]string{
		"XDG_CURRENT_DESKTOP": "ubuntu:GNOME",
		"GTK_THEME":           "Adwaita",
	}, nil, nil)
	if detectLinuxDarkTrayThemeFrom(probe) {
		t.Error("explicit light GTK_THEME should override the GNOME heuristic")
	}
}

func TestDetectLinuxDarkTrayThemeKDE(t *testing.T) {
	configDir := filepath.Join("/tmp", "xdg-config")
	path := filepath.Join(configDir, "kdeglobals")
	env := map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "XDG_CONFIG_HOME": configDir}

	for _, tc := range []struct {
		name    string
		content string
		want    bool
	}{
		{"dark scheme", "[General]\nColorScheme=BreezeDark\n", true},
		{"light scheme", "[General]\nColorScheme=BreezeLight\n", false},
		{"dark background", "[Colors:Window]\nBackgroundNormal=30,30,45\n", true},
		{"light background", "[Colors:Window]\nBackgroundNormal=239,240,241\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := newTestProbe(env, map[string]string{path: tc.content}, nil)
			if got := detectLinuxDarkTrayThemeFrom(probe); got != tc.want {
				t.Errorf("got dark=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestDetectLinuxDarkTrayThemeGSettings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings map[string]string
		want     bool
	}{
		{
			"prefer dark",
			map[string]string{"org.gnome.desktop.interface|color-scheme": "prefer-dark"},
			true,
		},
		{
			"prefer light",
			map[string]string{"org.gnome.desktop.interface|color-scheme": "prefer-light"},
			false,
		},
		{
			"default plus dark theme",
			map[string]string{
				"org.gnome.desktop.interface|color-scheme": "default",
				"org.gnome.desktop.interface|gtk-theme":    "Yaru-dark",
			},
			true,
		},
		{
			"default plus light theme",
			map[string]string{
				"org.gnome.desktop.interface|color-scheme": "default",
				"org.gnome.desktop.interface|gtk-theme":    "Yaru",
			},
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := newTestProbe(map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}, nil, tc.settings)
			if got := detectLinuxDarkTrayThemeFrom(probe); got != tc.want {
				t.Errorf("got dark=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestDetectLinuxDarkTrayThemeXFCE(t *testing.T) {
	configDir := filepath.Join("/tmp", "xdg-config")
	path := filepath.Join(configDir, "xfce4", "xfconf", "xfce-perchannel-xml", "xsettings.xml")
	env := map[string]string{"XDG_CURRENT_DESKTOP": "XFCE", "XDG_CONFIG_HOME": configDir}

	for _, tc := range []struct {
		name    string
		content string
		want    bool
	}{
		{
			"dark theme",
			`<property name="ThemeName" type="string" value="Greybird-dark"/>`,
			true,
		},
		{
			"light theme",
			`<property name="ThemeName" type="string" value="Greybird"/>`,
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := newTestProbe(env, map[string]string{path: tc.content}, nil)
			if got := detectLinuxDarkTrayThemeFrom(probe); got != tc.want {
				t.Errorf("got dark=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestDetectLinuxDarkTrayThemeFallback(t *testing.T) {
	probe := newTestProbe(map[string]string{}, nil, nil)
	if detectLinuxDarkTrayThemeFrom(probe) {
		t.Error("unknown desktop should default to the light-panel dark glyph")
	}
}
