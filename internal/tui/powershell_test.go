package tui

import (
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestPSLines(t *testing.T) {
	out := []byte("C:\\Users\\Adem\\Downloads\\foto ğüş.png\r\n\r\nC:\\tmp\\b.pdf\r\n")
	want := []string{`C:\Users\Adem\Downloads\foto ğüş.png`, `C:\tmp\b.pdf`}
	if got := psLines(out); !reflect.DeepEqual(got, want) {
		t.Errorf("psLines = %q, want %q", got, want)
	}
	if got := psLines(nil); got != nil {
		t.Errorf("psLines(nil) = %q", got)
	}
}

// The scripts must switch PowerShell's output to UTF-8 before printing paths, or names with ç, ş, ğ come out in the
// console's code page.
func TestPSScriptsWriteUTF8(t *testing.T) {
	for name, script := range map[string]string{
		"files": psClipboardFiles, "image": psClipboardImage, "pick": psPickFiles,
	} {
		if !strings.HasPrefix(script, psPrelude) || !strings.Contains(psPrelude, "UTF8") {
			t.Errorf("%s doesn't start with the UTF-8 prelude", name)
		}
	}
}

func TestPSEncode(t *testing.T) {
	// powershell -EncodedCommand takes base64 of UTF-16LE: "dir ğ" is 64 00 69 00 72 00 20 00 1f 01.
	if got := psEncode("dir ğ"); got != "ZABpAHIAIAAfAQ==" {
		t.Errorf("psEncode = %s", got)
	}
}

// On Windows: the script survives the trip (non-ASCII included), the environment reaches it and the output is UTF-8.
func TestPowerShellRoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("needs Windows PowerShell")
	}
	out, err := powershell(psPrelude+"[Console]::Out.WriteLine('çğış ' + $env:TUIMESSENGER_TEST)", "TUIMESSENGER_TEST=ok")
	if err != nil {
		t.Fatal(err)
	}
	if got := psLines(out); len(got) != 1 || got[0] != "çğış ok" {
		t.Errorf("got %q, want [\"çğış ok\"]", got)
	}
}

func TestPowershellExe(t *testing.T) {
	t.Setenv("SystemRoot", filepath.Join("X:", "Win"))
	if got, want := powershellExe(), filepath.Join("X:", "Win", "System32", "WindowsPowerShell", "v1.0", "powershell.exe"); got != want {
		t.Errorf("powershellExe = %q, want %q", got, want)
	}
}
