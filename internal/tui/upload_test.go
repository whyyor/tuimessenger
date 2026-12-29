package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"go.mau.fi/mauview"

	"github.com/whyyor/tuimessenger/internal/hicli/cmdspec"
)

func TestSplitShellWords(t *testing.T) {
	old := backslashEscapes
	backslashEscapes = true
	defer func() { backslashEscapes = old }()
	got := splitShellWords(`/a/My\ File.pdf '/b/c d.png' "/e/f g.zip" /h`)
	want := []string{"/a/My File.pdf", "/b/c d.png", "/e/f g.zip", "/h"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDroppedFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("drops escaped the Unix way; Windows paths are full of backslashes")
	}
	dir := t.TempDir()
	pdf := filepath.Join(dir, "My Report.pdf")
	zip := filepath.Join(dir, "a.zip")
	for _, p := range []string{pdf, zip} {
		if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	escaped := filepath.Join(dir, `My\ Report.pdf`)
	if got := droppedFiles(escaped + " " + zip); !slices.Equal(got, []string{pdf, zip}) {
		t.Errorf("two dropped files: %q", got)
	}
	if got := droppedFiles(pdf); !slices.Equal(got, []string{pdf}) {
		t.Errorf("unescaped path with a space: %q", got)
	}
	if got := droppedFiles("hello " + zip); got != nil {
		t.Errorf("ordinary text must not count as files: %q", got)
	}
	if got := droppedFiles(dir); got != nil {
		t.Errorf("a folder is not a file: %q", got)
	}
}

type fakePaste struct {
	mauview.PasteEvent
	text string
}

func (f fakePaste) Text() string { return f.text }

func TestPastedPathBecomesChip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	view := &RoomView{input: mauview.NewInputArea()}
	view.OnPasteEvent(fakePaste{text: file})
	if got := view.Attachments(); len(got) != 1 || got[0].path != file || view.input.GetText() != "" {
		t.Errorf("chips %+v, text %q", got, view.input.GetText())
	}
}

func TestBareUploadParses(t *testing.T) {
	for _, cmd := range LocalCommands {
		if cmd.Command == CmdUpload {
			if parsed, err := cmd.ParseInput(cmdspec.FakeSender, cmdSigils, "/upload"); err != nil || parsed == nil {
				t.Fatalf("bare /upload: %v", err)
			}
			return
		}
	}
	t.Fatal("upload not registered")
}

// Windows Terminal drops paths with backslash separators, quoting those with spaces.
func TestSplitShellWordsWindows(t *testing.T) {
	old := backslashEscapes
	backslashEscapes = false
	defer func() { backslashEscapes = old }()
	got := splitShellWords(`"C:\Users\Adem\My Pictures\a b.png" C:\tmp\c.pdf`)
	want := []string{`C:\Users\Adem\My Pictures\a b.png`, `C:\tmp\c.pdf`}
	if !slices.Equal(got, want) {
		t.Errorf("splitShellWords = %q, want %q", got, want)
	}
	if got := cleanDroppedPath(`"C:\Users\Adem\a\ b.png"`); got != `C:\Users\Adem\a\ b.png` {
		t.Errorf("cleanDroppedPath = %q", got)
	}
	// An apostrophe is part of a Windows name, not a quote.
	got = splitShellWords(`C:\Users\O'Brien\a.png "C:\Users\O'Brien\My Pics\b.png" C:\x\it's.pdf`)
	want = []string{`C:\Users\O'Brien\a.png`, `C:\Users\O'Brien\My Pics\b.png`, `C:\x\it's.pdf`}
	if !slices.Equal(got, want) {
		t.Errorf("splitShellWords = %q, want %q", got, want)
	}
	if got := cleanDroppedPath(`C:\x\'quoted'.png`); got != `C:\x\'quoted'.png` {
		t.Errorf("cleanDroppedPath = %q", got)
	}
}
