package theme

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestBuiltinThemes(t *testing.T) {
	if len(AvailableThemes) != len(AvailableThemeHandles) {
		t.Errorf("%d themes but %d handles", len(AvailableThemes), len(AvailableThemeHandles))
	}
	for _, handle := range AvailableThemeHandles {
		th, err := ThemeForName(handle)
		if err != nil {
			t.Errorf("%s: %v", handle, err)
			continue
		}
		if th.Handle != handle {
			t.Errorf("%s resolves to %s", handle, th.Handle)
		}
		for name, color := range map[string]string{
			"background": string(th.Background), "foreground": string(th.Foreground),
			"accent": string(th.Accent), "secondary": string(th.Secondary),
			"selection": string(th.SelectionBackground),
			"green":     string(th.Green), "red": string(th.Red), "blue": string(th.Blue),
		} {
			if color == "" {
				t.Errorf("%s has no %s color", handle, name)
			}
		}
	}
	if _, err := ThemeForName("nope"); err == nil {
		t.Error("unknown theme resolved")
	}
}

func TestThemeFileDefaults(t *testing.T) {
	// A theme file written for tmux-tui, without status colors.
	var th Theme
	err := yaml.Unmarshal([]byte(`
name: Mine
handle: mine
background: '#000000'
foreground: '#FFFFFF'
accent: '#00FF00'
secondary: '#FF8800'
selectionbackground: '#333333'
red: '#AA0000'
`), &th)
	if err != nil {
		t.Fatal(err)
	}
	th = th.WithDefaults()
	if th.Green != "2" || th.Blue != "4" || th.Red != "#AA0000" || th.Foreground != "#FFFFFF" {
		t.Errorf("theme with defaults = %+v", th)
	}
}

func TestSelectionForeground(t *testing.T) {
	// Dracula selects in light purple: text in the dark background color.
	if got := DraculaTheme.SelectionForeground(); got != DraculaTheme.Background {
		t.Errorf("dracula: %s", got)
	}
	// Catppuccin selects in dark gray: text in the light foreground color.
	if got := CatppuccinTheme.SelectionForeground(); got != CatppuccinTheme.Foreground {
		t.Errorf("catppuccin: %s", got)
	}
	// Colors that are not #rrggbb keep the old behavior.
	ansi := Theme{Foreground: "7", Background: "0", SelectionBackground: "4"}
	if got := ansi.SelectionForeground(); got != "0" {
		t.Errorf("ANSI colors: %s", got)
	}
}
