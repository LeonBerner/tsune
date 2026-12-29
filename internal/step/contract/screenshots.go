package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf8"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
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

// ReadScreens gives no screens when the agent wrote no ScreenshotsFile.
func ReadScreens(control string) ([]Screen, error) {
	body, err := os.ReadFile(filepath.Join(control, ScreenshotsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// The error can reach a pull request, so it leaves out where the
	// control directory is.
	if pathErr := (*fs.PathError)(nil); errors.As(err, &pathErr) {
		return nil, fmt.Errorf("screenshots.json cannot be read: %w", pathErr.Err)
	}
	if err != nil {
		return nil, err
	}
	return parseScreens(body)
}

func parseScreens(body []byte) ([]Screen, error) {
	if len(body) > runnerv1.MaxControlFileBytes {
		return nil, fmt.Errorf("screenshots.json is larger than %d KiB", runnerv1.MaxControlFileBytes>>10)
	}
	var file struct {
		Screens []Screen `json:"screens"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("screenshots.json is not valid JSON: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("screenshots.json must hold one JSON object")
	}
	for i := range file.Screens {
		file.Screens[i].Name = OneLine(file.Screens[i].Name)
	}
	if err := CheckScreens(file.Screens); err != nil {
		return nil, err
	}
	return file.Screens, nil
}

func CheckScreens(screens []Screen) error {
	if len(screens) > maxScreens {
		return fmt.Errorf("screenshots.json lists more than %d screens", maxScreens)
	}
	seen := map[string]bool{}
	for i, screen := range screens {
		if screen.Name == "" {
			return fmt.Errorf("screenshots.json screen %d has no name", i+1)
		}
		if utf8.RuneCountInString(screen.Name) > maxScreenNameRunes {
			return fmt.Errorf("screenshots.json screen %d has a name longer than %d characters", i+1, maxScreenNameRunes)
		}
		if (screen.BeforeLight == "") != (screen.BeforeDark == "") {
			return fmt.Errorf("screenshots.json screen %d has a before_light or a before_dark without the other", i+1)
		}
		for _, file := range screen.Files() {
			if !screenshotFile.MatchString(file) {
				return fmt.Errorf("screenshots.json screen %d names the screenshot %q, which is not a PNG file name such as jobs-light.png", i+1, file)
			}
			if seen[file] {
				return fmt.Errorf("screenshots.json names the screenshot %q twice", file)
			}
			seen[file] = true
		}
	}
	return nil
}
