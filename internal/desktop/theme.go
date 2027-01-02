package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/process"
	tk "modernc.org/tk9.0"
)

type palette struct{ paper, panel, ink, muted, rule, accent, wash, hover, danger string }

// Only the Tk thread reads or changes this palette.
var colors palette

func choosePalette(mode string, systemDark bool) {
	colors = palette{"#faf9f5", "#fffefa", "#172521", "#52655e", "#cbd6cf", "#155b47", "#e5eee8", "#c5e1d3", "#9c3827"}
	if mode == "dark" || mode != "light" && systemDark {
		colors = palette{"#111b19", "#192521", "#f6f5ee", "#bdcbc5", "#40534b", "#99e4c3", "#254237", "#345c4d", "#ffac9f"}
	}
}

func detectDark() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "reg.exe", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "/v", "AppsUseLightTheme")
		process.HideWindow(cmd)
	case "darwin":
		cmd = exec.CommandContext(ctx, "defaults", "read", "-g", "AppleInterfaceStyle")
	default:
		if theme := os.Getenv("GTK_THEME"); theme != "" {
			return strings.Contains(strings.ToLower(theme), "dark")
		}
		cmd = exec.CommandContext(ctx, "gsettings", "get", "org.gnome.desktop.interface", "color-scheme")
	}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	value := strings.TrimSpace(strings.ToLower(string(out)))
	if runtime.GOOS == "windows" {
		return strings.HasSuffix(value, "0x0")
	}
	return strings.Contains(value, "dark")
}

func applyPalette(gap int) {
	c := colors
	tk.StyleConfigure(".", tk.Background(c.paper), tk.Foreground(c.ink), tk.Bordercolor(c.rule), tk.Focuscolor(c.accent))
	tk.StyleConfigure("Pages.TNotebook", tk.Borderwidth(0), tk.Padding(0), tk.Bordercolor(c.paper), tk.Lightcolor(c.paper), tk.Darkcolor(c.paper))
	tk.StyleConfigure("Accent.TLabel", tk.Foreground(c.accent))
	tk.StyleConfigure("Muted.TLabel", tk.Foreground(c.muted))
	tk.StyleConfigure("Error.TLabel", tk.Foreground(c.danger))
	for _, field := range []string{"TEntry", "TCombobox"} {
		tk.StyleConfigure(field, tk.Padding(gap+2), tk.Fieldbackground(c.panel), tk.Foreground(c.ink))
		tk.StyleMap(field, tk.Bordercolor, "focus", c.accent)
	}
	tk.StyleConfigure("TButton", tk.Padding(fmt.Sprintf("%d %d", gap*2, gap)), tk.Background(c.wash), tk.Foreground(c.accent), tk.Bordercolor(c.rule), tk.Lightcolor(c.wash), tk.Darkcolor(c.wash))
	tk.StyleMap("TButton", tk.Background, "disabled", c.panel, "pressed", c.hover, "active", c.hover, tk.Foreground, "disabled", c.muted, tk.Bordercolor, "focus", c.accent)
	tk.StyleConfigure("Accent.TButton", tk.Background(c.accent), tk.Foreground(c.paper), tk.Bordercolor(c.accent), tk.Lightcolor(c.accent), tk.Darkcolor(c.accent), tk.Focuscolor(c.paper))
	tk.StyleMap("Accent.TButton", tk.Background, "disabled", c.wash, "pressed", c.ink, "active", c.ink, tk.Foreground, "disabled", c.muted, "active", c.paper)
	tk.StyleConfigure("TCheckbutton", tk.Indicatorcolor(c.panel))
	tk.StyleMap("TCheckbutton", tk.Background, "active", c.wash, tk.Indicatorcolor, "selected", "#addcc5")
	tk.StyleConfigure("Horizontal.TProgressbar", tk.Background(c.accent), tk.Troughcolor(c.wash), tk.Lightcolor(c.accent), tk.Darkcolor(c.accent), tk.Bordercolor(c.rule))
}
