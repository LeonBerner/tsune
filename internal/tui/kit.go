package tui

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

// Four characters of a drawing, two above two, fill one place on the screen. The shades say how much of it is Kit.
// An "o" is only in the open eyes, and a "-" only in the closed ones.
type drawing struct {
	columns, lines int
	picture        string
}

var largeKit = drawing{28, 12, `
                                ░▒▓██▓░
                              ░▓███████▒
 ░▒▓▓▓▒░                    ░▓██████████░
▒████████▓▒                ▒████████████▓
▓███████████▓▒           ░███████████████
███████████████▒        ▒████████████████▒▒▒▒░░
▓████████████████▒░▒▒▒▒▓████████████████████████▒
▒████████████████████████████████████████████████▓
 ████████████████████████████████████████████▓░░░
 ░██████████████████████████████████████████████▓▒░
  ▒█████████████████████████████████████████████████▒░
   ▒██████████████████████████████████████████████████▓
    ▒██████████████████████████████████████████████████▓
    ░████████████████████████oooo███████████████▒░░░▒▒▒░
   ░█████████-    ███████████    -███████████████▒
  ▒███████████oooo█████████████████████████████████▒
 ▒██████████████████████████████████████████████████▒
  ▓██████████████████████████████████████████████████
    ░░░▒▒▓███████████████████████████████████▒▒▒▓████▒
           ░▒▓█████████     █████████████████░    ▒██░
              ░▒███████     ██▓▒▒▓▓██████████░
                  ▒▒▓█████▓▒▒        ░▒██████
                                        ████▒
                                        ░█▓░
`}

var smallKit = drawing{14, 6, `
               ░▓██▒
▒██▓▒         ▓█████░
██████▓▒    ▒███████▒░░
▓████████▓▓▓████████████▒
░██████████████████████▓░
 ▒████████████████████████▓░
  ▓█████████████████████▓▓▓▒
 ▒████-  -████-  -███████▒
░█████████████████████████▒
   ░░▒▓████   ████████▓░▒█▓
       ░▒▓███▓▒░░▒▒███▒
                    ▓▓
`}

const (
	besideKit    = "   "
	headlineLine = 2

	leastLinesForLargeKit = 24
	// The longest line beside Kit is "99 jobs wait for your answer".
	leastWidthForSmallKit = 49

	whole = 4
)

func (s state) allDone() bool {
	return s.inbox.List != nil && int(s.inbox.List.GetTotal()) == s.settledInList() && s.inbox.LostSince.IsZero()
}

func (s state) belowKit(lines []string) []string {
	if s.height < leastLinesForLargeKit || s.columns() < largeKit.columns || 1+largeKit.lines+len(lines) > s.room() {
		return lines
	}
	return slices.Concat([]string{""}, s.indented(nil, s.kit(largeKit)...), lines)
}

func (s state) hasSmallKit() bool {
	return !s.reads && !s.readsOutput() && !s.help && !s.kitLeft && !s.browses()
}

// hasRoomForSmallKit is true if Kit takes only empty lines, and also while the screen shows no Kit.
func (s state) hasRoomForSmallKit() bool {
	if s.open == nil || s.browses() || s.width < leastWidthForSmallKit {
		return false
	}
	s.above = 0
	with, without := s, s
	with.kitLeft, without.kitLeft = false, true
	lines := with.jobScreen(time.Time{})
	return len(lines) <= with.room() && slices.Equal(lines, without.jobScreen(time.Time{}))
}

func (s state) headLines() int {
	if s.hasSmallKit() {
		return smallKit.lines
	}
	return 1
}

func (s state) head(at time.Time) []string {
	if !s.hasSmallKit() {
		return []string{s.firstLine(at)}
	}
	line := s.headline(at)
	lines := s.indented(nil, s.kit(smallKit)...)
	columns := s.columns() - smallKit.columns - len(besideKit)
	beside := slices.DeleteFunc([][]part{line.short, line.count, line.right}, func(parts []part) bool { return len(parts) == 0 })
	for i, parts := range beside {
		lines[headlineLine+i] += besideKit + drawn(cutParts(parts, columns))
	}
	return lines
}

func cutParts(parts []part, columns int) (fit []part) {
	for _, one := range parts {
		one.text = cut(one.text, columns)
		columns -= termtext.Width(one.text)
		fit = append(fit, one)
	}
	return fit
}

func (d drawing) shades(open bool) (shades [][]int) {
	shadeOf := map[rune]int{'░': 1, '▒': 2, '▓': 3, '█': whole, 'o': whole, '-': whole}
	shadeOf[map[bool]rune{true: 'o', false: '-'}[open]] = 0
	for line := range strings.SplitSeq(strings.Trim(d.picture, "\n"), "\n") {
		row := make([]int, 0, 2*d.columns)
		for _, r := range line {
			row = append(row, shadeOf[r])
		}
		shades = append(shades, append(row, make([]int, 2*d.columns-len(row))...))
	}
	return shades
}

func (s state) kit(d drawing) (lines []string) {
	shades, soft := d.shades(!s.allDone()), s.profile == colorprofile.TrueColor && s.ground != unknownGround
	for y := range d.lines {
		var line strings.Builder
		for x := range d.columns {
			place := [4]int{shades[2*y][2*x], shades[2*y][2*x+1], shades[2*y+1][2*x], shades[2*y+1][2*x+1]}
			if soft {
				line.WriteString(s.softPlace(place, float64(x)/float64(d.columns), float64(y)/float64(d.lines)))
			} else {
				line.WriteString(painted(s.palette().kit, string(quarters[inPlace(place, whole/2)])))
			}
		}
		lines = append(lines, line.String())
	}
	return lines
}

var quarters = []rune(" ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█")

// inPlace has one bit for each quarter that is at least this dark, and it is the index in quarters.
func inPlace(place [4]int, least int) (set int) {
	for i, shade := range place {
		if shade >= least {
			set |= 1 << i
		}
	}
	return set
}

// softPlace gives a place its two best colors, because a character has only two.
func (s state) softPlace(place [4]int, across, down float64) string {
	best, inside, outside := 0, 0.0, 0.0
	least := math.Inf(1)
	for shade := 1; shade <= whole; shade++ {
		set := inPlace(place, shade)
		if set == 0 {
			break
		}
		in, out, off := means(place, set)
		if off < least {
			best, inside, outside, least = set, in, out, off
		}
	}
	if best == 0 {
		return " "
	}
	style := ansi.NewStyle().ForegroundColor(s.shaded(inside, across, down))
	if outside > 0 {
		style = style.BackgroundColor(s.shaded(outside, across, down))
	}
	return style.Styled(string(quarters[best]))
}

func means(place [4]int, set int) (in, out, off float64) {
	sums, counts := [2]float64{}, [2]float64{}
	for i, shade := range place {
		sums[set>>i&1] += float64(shade)
		counts[set>>i&1]++
	}
	in, out = sums[1]/max(counts[1], 1), sums[0]/max(counts[0], 1)
	for i, shade := range place {
		mean := out
		if set>>i&1 == 1 {
			mean = in
		}
		off += (float64(shade) - mean) * (float64(shade) - mean)
	}
	return in, out, off
}

// shaded has the light at the top left, and mixes an edge with the background of the terminal.
func (s state) shaded(shade, across, down float64) ansi.RGBColor {
	from, to := ansi.RGBColor{R: 255, G: 255, B: 255}, ansi.RGBColor{R: 214, G: 216, B: 224}
	if s.ground == lightGround {
		from, to = ansi.RGBColor{R: 40, G: 41, B: 46}, ansi.RGBColor{R: 82, G: 84, B: 92}
	}
	lit := mixed(from, to, min(max((0.35*across+0.65*down-0.35)/0.65, 0), 1))
	return mixed(s.behind, lit, shade/whole)
}

func mixed(from, to ansi.RGBColor, share float64) ansi.RGBColor {
	mix := func(from, to uint8) uint8 { return uint8(math.Round(float64(from)*(1-share) + float64(to)*share)) }
	return ansi.RGBColor{R: mix(from.R, to.R), G: mix(from.G, to.G), B: mix(from.B, to.B)}
}
