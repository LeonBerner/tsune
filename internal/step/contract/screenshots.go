package contract

import (
	"fmt"
	"regexp"
	"unicode/utf8"
)

const (
	maxScreens         = 10
	maxScreenNameRunes = 80
)

// A screenshot's name goes into a branch's tree and a URL as it is.
var screenshotFile = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,95}\.png$`)

// Screen is one screen a change touched. Light and Dark are file names in
// ScreenshotsDir, taken after the change. BeforeLight and BeforeDark, both or
// neither, are the screen at the commit the change starts from: a screen
// without them is new.
type Screen struct {
	Name        string `json:"name"`
	Light       string `json:"light"`
	Dark        string `json:"dark"`
	BeforeLight string `json:"before_light,omitempty"`
	BeforeDark  string `json:"before_dark,omitempty"`
}

func (screen Screen) Files() []string {
	if screen.BeforeLight == "" {
		return []string{screen.Light, screen.Dark}
	}
	return []string{screen.Light, screen.Dark, screen.BeforeLight, screen.BeforeDark}
}

func CheckScreens(screens []Screen) error {
	if len(screens) > maxScreens {
		return fmt.Errorf("route.json lists more than %d screens", maxScreens)
	}
	seen := map[string]bool{}
	for i, screen := range screens {
		if screen.Name == "" {
			return fmt.Errorf("route.json screen %d has no name", i+1)
		}
		if utf8.RuneCountInString(screen.Name) > maxScreenNameRunes {
			return fmt.Errorf("route.json screen %d has a name longer than %d characters", i+1, maxScreenNameRunes)
		}
		if (screen.BeforeLight == "") != (screen.BeforeDark == "") {
			return fmt.Errorf("route.json screen %d has a before_light or a before_dark without the other", i+1)
		}
		for _, file := range screen.Files() {
			if !screenshotFile.MatchString(file) {
				return fmt.Errorf("route.json screen %d names the screenshot %q, which is not a PNG file name such as jobs-light.png", i+1, file)
			}
			if seen[file] {
				return fmt.Errorf("route.json names the screenshot %q twice", file)
			}
			seen[file] = true
		}
	}
	return nil
}
