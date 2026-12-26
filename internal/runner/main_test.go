package runner

import (
	"os"
	"testing"

	"github.com/LeonBerner/tsune/internal/porttest"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/splittest"
)

func TestMain(m *testing.M) {
	porttest.Refuse()
	folder, err := gittest.Offline()
	if err != nil {
		panic(err)
	}
	code := porttest.Code(splittest.Main(m), "")
	_ = os.RemoveAll(folder)
	os.Exit(code)
}
