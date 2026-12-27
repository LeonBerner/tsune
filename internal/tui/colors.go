package tui

import (
	"image/color"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

type ground int

const (
	unknownGround ground = iota
	darkGround
	lightGround
)

func rgbOf(one color.Color) ansi.RGBColor {
	r, g, b, _ := one.RGBA()
	return ansi.RGBColor{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8)}
}

func groundOf(answer tea.BackgroundColorMsg) ground {
	if answer.IsDark() {
		return darkGround
	}
	return lightGround
}

type palette struct{ needs, stopped, second, kit, added, removed ansi.Style }

// The own colors need a known ground, because each of them is hard to read on the other one.
func paletteOf(profile colorprofile.Profile, on ground) palette {
	switch {
	case profile == colorprofile.TrueColor && on == darkGround:
		return palette{needs: colored(0xffc24a), stopped: colored(0x9aa2b4), second: colored(0xa9aab2), added: colored(0x7ed38d), removed: colored(0xff8f88)}
	case profile == colorprofile.TrueColor && on == lightGround:
		return palette{needs: colored(0x8a5200), stopped: colored(0x5b6273), second: colored(0x5d5d66), added: colored(0x176b2e), removed: colored(0xb3261e)}
	}
	colors := palette{
		needs: ansi.NewStyle().ForegroundColor(ansi.Yellow), second: ansi.NewStyle().ForegroundColor(ansi.BrightBlack),
		added: ansi.NewStyle().ForegroundColor(ansi.Green), removed: ansi.NewStyle().ForegroundColor(ansi.Red),
	}
	switch {
	case profile < colorprofile.ANSI:
	case on == darkGround:
		colors.kit = ansi.NewStyle().ForegroundColor(ansi.BrightWhite)
	case on == lightGround:
		colors.kit = ansi.NewStyle().ForegroundColor(ansi.Black)
	}
	return colors
}

func colored(hex uint32) ansi.Style {
	return ansi.NewStyle().ForegroundColor(ansi.RGBColor{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex)})
}

func bold(style ansi.Style) ansi.Style { return append(ansi.NewStyle().Bold(), style...) }

// painted leaves a text with no style alone, because the library closes also an empty style.
func painted(style ansi.Style, text string) string {
	if len(style) == 0 || text == "" {
		return text
	}
	return style.Styled(text)
}
