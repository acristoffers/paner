package theme

import (
	"errors"

	"github.com/charmbracelet/lipgloss"
)

type Theme struct {
	Name                string
	Handle              string
	Background          lipgloss.Color
	Foreground          lipgloss.Color
	Accent              lipgloss.Color
	Secondary           lipgloss.Color
	SelectionBackground lipgloss.Color
	// Status colors, from the theme's palette.
	Green lipgloss.Color
	Red   lipgloss.Color
	Blue  lipgloss.Color
}

var AvailableThemeHandles = []string{
	"ayu-dark",
	"catppuccin",
	"cobalt2",
	"dracula",
	"dracula-pro",
	"github-dark",
	"gruvbox-dark",
	"gruvbox-light",
	"material-palenight",
	"monokai",
	"night-owl",
	"nord",
	"oceanic-next",
	"one-dark",
	"one-light",
	"papercolor-dark",
	"papercolor-light",
	"solarized-dark",
	"solarized-light",
	"synthwave",
	"tokyo-night",
	"tomorrow-night",
}

var AvailableThemes = []Theme{
	AyuDarkTheme,
	Cobalt2Theme,
	CatppuccinTheme,
	DraculaProTheme,
	DraculaTheme,
	GitHubDarkTheme,
	GruvboxDarkTheme,
	GruvboxLightTheme,
	MaterialPalenightTheme,
	MonokaiTheme,
	NightOwlTheme,
	NordTheme,
	OceanicNextTheme,
	OneDarkTheme,
	OneLightTheme,
	PaperColorDarkTheme,
	PaperColorLightTheme,
	SolarizedDarkTheme,
	SolarizedLightTheme,
	Synthwave84Theme,
	TokyoNightTheme,
	TomorrowNightTheme,
}

func ThemeForName(name string) (Theme, error) {
	switch name {
	case "ayu-dark":
		return AyuDarkTheme, nil
	case "cobalt2":
		return Cobalt2Theme, nil
	case "catppuccin":
		return CatppuccinTheme, nil
	case "dracula":
		return DraculaTheme, nil
	case "dracula-pro":
		return DraculaProTheme, nil
	case "github-dark":
		return GitHubDarkTheme, nil
	case "gruvbox-dark":
		return GruvboxDarkTheme, nil
	case "gruvbox-light":
		return GruvboxLightTheme, nil
	case "material-palenight":
		return MaterialPalenightTheme, nil
	case "monokai":
		return MonokaiTheme, nil
	case "night-owl":
		return NightOwlTheme, nil
	case "nord":
		return NordTheme, nil
	case "oceanic-next":
		return OceanicNextTheme, nil
	case "one-dark":
		return OneDarkTheme, nil
	case "one-light":
		return OneLightTheme, nil
	case "papercolor-dark":
		return PaperColorDarkTheme, nil
	case "papercolor-light":
		return PaperColorLightTheme, nil
	case "solarized-dark":
		return SolarizedDarkTheme, nil
	case "solarized-light":
		return SolarizedLightTheme, nil
	case "synthwave":
		return Synthwave84Theme, nil
	case "tokyo-night":
		return TokyoNightTheme, nil
	case "tomorrow-night":
		return TomorrowNightTheme, nil
	}
	return Theme{}, errors.New("Theme not found")
}

var DraculaTheme = Theme{
	Name:                "Dracula",
	Handle:              "dracula",
	Background:          lipgloss.Color("#282A36"),
	Foreground:          lipgloss.Color("#E3E3DE"),
	Accent:              lipgloss.Color("#50FA7B"),
	Secondary:           lipgloss.Color("#FFB86C"),
	SelectionBackground: lipgloss.Color("#BD93F9"),
	Green:               lipgloss.Color("#50FA7B"),
	Red:                 lipgloss.Color("#FF5555"),
	Blue:                lipgloss.Color("#BD93F9"),
}

var MonokaiTheme = Theme{
	Name:                "Monokai",
	Handle:              "monokai",
	Background:          lipgloss.Color("#272822"),
	Foreground:          lipgloss.Color("#F8F8F2"),
	Accent:              lipgloss.Color("#A6E22E"),
	Secondary:           lipgloss.Color("#FD971F"),
	SelectionBackground: lipgloss.Color("#49483E"),
	Green:               lipgloss.Color("#A6E22E"),
	Red:                 lipgloss.Color("#F92672"),
	Blue:                lipgloss.Color("#66D9EF"),
}

var SolarizedDarkTheme = Theme{
	Name:                "Solarized Dark",
	Handle:              "solarized-dark",
	Background:          lipgloss.Color("#002B36"),
	Foreground:          lipgloss.Color("#839496"),
	Accent:              lipgloss.Color("#268BD2"),
	Secondary:           lipgloss.Color("#2AA198"),
	SelectionBackground: lipgloss.Color("#073642"),
	Green:               lipgloss.Color("#859900"),
	Red:                 lipgloss.Color("#DC322F"),
	Blue:                lipgloss.Color("#268BD2"),
}

var SolarizedLightTheme = Theme{
	Name:                "Solarized Light",
	Handle:              "solarized-light",
	Background:          lipgloss.Color("#FDF6E3"),
	Foreground:          lipgloss.Color("#657B83"),
	Accent:              lipgloss.Color("#268BD2"),
	Secondary:           lipgloss.Color("#2AA198"),
	SelectionBackground: lipgloss.Color("#EEE8D5"),
	Green:               lipgloss.Color("#859900"),
	Red:                 lipgloss.Color("#DC322F"),
	Blue:                lipgloss.Color("#268BD2"),
}

var NordTheme = Theme{
	Name:                "Nord",
	Handle:              "nord",
	Background:          lipgloss.Color("#2E3440"),
	Foreground:          lipgloss.Color("#D8DEE9"),
	Accent:              lipgloss.Color("#88C0D0"),
	Secondary:           lipgloss.Color("#81A1C1"),
	SelectionBackground: lipgloss.Color("#4C566A"),
	Green:               lipgloss.Color("#A3BE8C"),
	Red:                 lipgloss.Color("#BF616A"),
	Blue:                lipgloss.Color("#81A1C1"),
}

var GruvboxDarkTheme = Theme{
	Name:                "Gruvbox Dark",
	Handle:              "gruvbox-dark",
	Background:          lipgloss.Color("#282828"),
	Foreground:          lipgloss.Color("#EBDBB2"),
	Accent:              lipgloss.Color("#FABD2F"),
	Secondary:           lipgloss.Color("#FE8019"),
	SelectionBackground: lipgloss.Color("#3C3836"),
	Green:               lipgloss.Color("#B8BB26"),
	Red:                 lipgloss.Color("#FB4934"),
	Blue:                lipgloss.Color("#83A598"),
}

var GruvboxLightTheme = Theme{
	Name:                "Gruvbox Light",
	Handle:              "gruvbox-light",
	Background:          lipgloss.Color("#FBF1C7"),
	Foreground:          lipgloss.Color("#3C3836"),
	Accent:              lipgloss.Color("#FABD2F"),
	Secondary:           lipgloss.Color("#FE8019"),
	SelectionBackground: lipgloss.Color("#EBDBB2"),
	Green:               lipgloss.Color("#79740E"),
	Red:                 lipgloss.Color("#9D0006"),
	Blue:                lipgloss.Color("#076678"),
}

var TomorrowNightTheme = Theme{
	Name:                "Tomorrow Night",
	Handle:              "tomorrow-night",
	Background:          lipgloss.Color("#1D1F21"),
	Foreground:          lipgloss.Color("#C5C8C6"),
	Accent:              lipgloss.Color("#81A2BE"),
	Secondary:           lipgloss.Color("#F0C674"),
	SelectionBackground: lipgloss.Color("#373B41"),
	Green:               lipgloss.Color("#B5BD68"),
	Red:                 lipgloss.Color("#CC6666"),
	Blue:                lipgloss.Color("#81A2BE"),
}

var OneDarkTheme = Theme{
	Name:                "One Dark",
	Handle:              "one-dark",
	Background:          lipgloss.Color("#282C34"),
	Foreground:          lipgloss.Color("#ABB2BF"),
	Accent:              lipgloss.Color("#61AFEF"),
	Secondary:           lipgloss.Color("#E06C75"),
	SelectionBackground: lipgloss.Color("#3E4451"),
	Green:               lipgloss.Color("#98C379"),
	Red:                 lipgloss.Color("#E06C75"),
	Blue:                lipgloss.Color("#61AFEF"),
}

var OneLightTheme = Theme{
	Name:                "One Light",
	Handle:              "one-light",
	Background:          lipgloss.Color("#FAFAFA"),
	Foreground:          lipgloss.Color("#383A42"),
	Accent:              lipgloss.Color("#61AFEF"),
	Secondary:           lipgloss.Color("#E06C75"),
	SelectionBackground: lipgloss.Color("#E5E5E6"),
	Green:               lipgloss.Color("#50A14F"),
	Red:                 lipgloss.Color("#E45649"),
	Blue:                lipgloss.Color("#4078F2"),
}

var OceanicNextTheme = Theme{
	Name:                "Oceanic Next",
	Handle:              "oceanic-next",
	Background:          lipgloss.Color("#1B2B34"),
	Foreground:          lipgloss.Color("#D8DEE9"),
	Accent:              lipgloss.Color("#6699CC"),
	Secondary:           lipgloss.Color("#EC5f67"),
	SelectionBackground: lipgloss.Color("#343D46"),
	Green:               lipgloss.Color("#99C794"),
	Red:                 lipgloss.Color("#EC5F67"),
	Blue:                lipgloss.Color("#6699CC"),
}

var DraculaProTheme = Theme{
	Name:                "Dracula Pro",
	Handle:              "dracula-pro",
	Background:          lipgloss.Color("#1E1F29"),
	Foreground:          lipgloss.Color("#F8F8F2"),
	Accent:              lipgloss.Color("#BD93F9"),
	Secondary:           lipgloss.Color("#FF79C6"),
	SelectionBackground: lipgloss.Color("#44475A"),
	Green:               lipgloss.Color("#8AFF80"),
	Red:                 lipgloss.Color("#FF9580"),
	Blue:                lipgloss.Color("#9580FF"),
}

var AyuDarkTheme = Theme{
	Name:                "Ayu Dark",
	Handle:              "ayu-dark",
	Background:          lipgloss.Color("#0F1419"),
	Foreground:          lipgloss.Color("#E6E1CF"),
	Accent:              lipgloss.Color("#39BAE6"),
	Secondary:           lipgloss.Color("#FF8F40"),
	SelectionBackground: lipgloss.Color("#273747"),
	Green:               lipgloss.Color("#AAD94C"),
	Red:                 lipgloss.Color("#F07178"),
	Blue:                lipgloss.Color("#59C2FF"),
}

var NightOwlTheme = Theme{
	Name:                "Night Owl",
	Handle:              "night-owl",
	Background:          lipgloss.Color("#011627"),
	Foreground:          lipgloss.Color("#D6DEEB"),
	Accent:              lipgloss.Color("#82AAFF"),
	Secondary:           lipgloss.Color("#7E57C2"),
	SelectionBackground: lipgloss.Color("#5F7E97"),
	Green:               lipgloss.Color("#22DA6E"),
	Red:                 lipgloss.Color("#EF5350"),
	Blue:                lipgloss.Color("#82AAFF"),
}

var MaterialPalenightTheme = Theme{
	Name:                "Material Palenight",
	Handle:              "material-palenight",
	Background:          lipgloss.Color("#292D3E"),
	Foreground:          lipgloss.Color("#BFC7D5"),
	Accent:              lipgloss.Color("#82AAFF"),
	Secondary:           lipgloss.Color("#C792EA"),
	SelectionBackground: lipgloss.Color("#444267"),
	Green:               lipgloss.Color("#C3E88D"),
	Red:                 lipgloss.Color("#F07178"),
	Blue:                lipgloss.Color("#82AAFF"),
}

var TokyoNightTheme = Theme{
	Name:                "Tokyo Night",
	Handle:              "tokyo-night",
	Background:          lipgloss.Color("#1A1B26"),
	Foreground:          lipgloss.Color("#C0CAF5"),
	Accent:              lipgloss.Color("#7AA2F7"),
	Secondary:           lipgloss.Color("#F7768E"),
	SelectionBackground: lipgloss.Color("#33467C"),
	Green:               lipgloss.Color("#9ECE6A"),
	Red:                 lipgloss.Color("#F7768E"),
	Blue:                lipgloss.Color("#7AA2F7"),
}

var Synthwave84Theme = Theme{
	Name:                "Synthwave '84",
	Handle:              "synthwave",
	Background:          lipgloss.Color("#2B213A"),
	Foreground:          lipgloss.Color("#F92AAD"),
	Accent:              lipgloss.Color("#FF6C7A"),
	Secondary:           lipgloss.Color("#F4F99D"),
	SelectionBackground: lipgloss.Color("#3E2A43"),
	Green:               lipgloss.Color("#72F1B8"),
	Red:                 lipgloss.Color("#FE4450"),
	Blue:                lipgloss.Color("#36F9F6"),
}

var Cobalt2Theme = Theme{
	Name:                "Cobalt2",
	Handle:              "cobalt2",
	Background:          lipgloss.Color("#193549"),
	Foreground:          lipgloss.Color("#FFFFFF"),
	Accent:              lipgloss.Color("#FF9D00"),
	Secondary:           lipgloss.Color("#FF0000"),
	SelectionBackground: lipgloss.Color("#1D3B53"),
	Green:               lipgloss.Color("#3AD900"),
	Red:                 lipgloss.Color("#FF628C"),
	Blue:                lipgloss.Color("#0088FF"),
}

var PaperColorDarkTheme = Theme{
	Name:                "PaperColor Dark",
	Handle:              "papercolor-dark",
	Background:          lipgloss.Color("#1C1C1C"),
	Foreground:          lipgloss.Color("#EEEEEE"),
	Accent:              lipgloss.Color("#87AF5F"),
	Secondary:           lipgloss.Color("#D7875F"),
	SelectionBackground: lipgloss.Color("#3A3A3A"),
	Green:               lipgloss.Color("#5FAF00"),
	Red:                 lipgloss.Color("#AF005F"),
	Blue:                lipgloss.Color("#5FAFD7"),
}

var PaperColorLightTheme = Theme{
	Name:                "PaperColor Light",
	Handle:              "papercolor-light",
	Background:          lipgloss.Color("#EEEEEE"),
	Foreground:          lipgloss.Color("#1C1C1C"),
	Accent:              lipgloss.Color("#5F875F"),
	Secondary:           lipgloss.Color("#AF5F5F"),
	SelectionBackground: lipgloss.Color("#D7D7D7"),
	Green:               lipgloss.Color("#008700"),
	Red:                 lipgloss.Color("#AF0000"),
	Blue:                lipgloss.Color("#005FAF"),
}

var GitHubDarkTheme = Theme{
	Name:                "GitHub Dark",
	Handle:              "github-dark",
	Background:          lipgloss.Color("#0D1117"),
	Foreground:          lipgloss.Color("#C9D1D9"),
	Accent:              lipgloss.Color("#58A6FF"),
	Secondary:           lipgloss.Color("#F85149"),
	SelectionBackground: lipgloss.Color("#30363D"),
	Green:               lipgloss.Color("#3FB950"),
	Red:                 lipgloss.Color("#F85149"),
	Blue:                lipgloss.Color("#58A6FF"),
}

var CatppuccinTheme = Theme{
	Name:                "Catppuccin",
	Handle:              "catppuccin",
	Background:          lipgloss.Color("#1e1e2e"),
	Foreground:          lipgloss.Color("#cdd6f4"),
	Accent:              lipgloss.Color("#cba6f7"),
	Secondary:           lipgloss.Color("#f38ba8"),
	SelectionBackground: lipgloss.Color("#44475A"),
	Green:               lipgloss.Color("#A6E3A1"),
	Red:                 lipgloss.Color("#F38BA8"),
	Blue:                lipgloss.Color("#89B4FA"),
}
