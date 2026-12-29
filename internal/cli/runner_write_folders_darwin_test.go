package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestExchangeHelper(t *testing.T) {
	from, to := os.Getenv("TSUNE_EXCHANGE_FROM"), os.Getenv("TSUNE_EXCHANGE_TO")
	if from == "" {
		t.Skip("helper process")
	}
	if err := unix.RenamexNp(from, to, unix.RENAME_SWAP); err != nil {
		os.Stdout.WriteString("refused: " + err.Error() + "\n")
	}
	os.Exit(0)
}

func TestAWriteFolderStaysTheSameWhenAStepExchangesItOrUsesAnotherCase(t *testing.T) {
	program, err := filepath.EvalSymlinks(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for name, step := range map[string]string{
		"an exchange":  "ln -s $ANOTHER link; TSUNE_EXCHANGE_FROM=link TSUNE_EXCHANGE_TO=$FOLDER/work '" + program + "' -test.run='^TestExchangeHelper$'",
		"another case": "rm -rf $FOLDER/WORK; ln -s $ANOTHER $FOLDER/Work",
		"another name": "rm -rf " + "/System/Volumes/Data$FOLDER/work; ln -s $ANOTHER /System/Volumes/Data$FOLDER/work",
	} {
		t.Run(name, func(t *testing.T) {
			n := newNamedFolders(t, []string{filepath.Dir(program)}, []string{"work"})
			n.make(t, "work")
			n.staysNamed(t, n.mustStart(t), "sandbox.write", "work", step)
		})
	}
}

func TestAStepUsesAWriteFolderThatWasNotThereWhenTheRunnerStarted(t *testing.T) {
	n := newNamedFolders(t, nil, []string{"work"})
	for range 2 {
		if output := n.run(t, n.mustStart(t), "mkdir -p $FOLDER/work && echo kept > $FOLDER/work/file && cat $FOLDER/work/file"); output != "kept\n" {
			t.Fatalf("the step wrote %q", output)
		}
	}
}

func TestAWriteFolderBelowALinkOfMacOSWorksAfterEachStart(t *testing.T) {
	folder, err := os.MkdirTemp("/tmp", "tsune-write")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	n := newNamedFolders(t, nil, []string{folder})
	for range 2 {
		if output := n.run(t, n.mustStart(t), "echo kept > "+folder+"/file && cat "+folder+"/file"); strings.TrimSpace(output) != "kept" {
			t.Fatalf("the step wrote %q", output)
		}
	}
}
