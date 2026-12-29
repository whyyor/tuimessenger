package notification

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// toastHistory prints the notifications Windows holds for the app, each one's XML as base64 on a line.
const toastHistory = `$ErrorActionPreference = 'Stop'
[void][Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
foreach ($t in [Windows.UI.Notifications.ToastNotificationManager]::History.GetHistory($env:TOAST_APP_ID)) {
	[Console]::Out.WriteLine([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($t.Content.GetXml())))
}
`

// Sends real notifications and reads them back from Windows. Only with TUIMESSENGER_REAL_TOAST=1 (CI): they'd pop up
// on your desktop, and the app's real registration is needed.
func TestSendReachesWindows(t *testing.T) {
	if os.Getenv("TUIMESSENGER_REAL_TOAST") != "1" {
		t.Skip("set TUIMESSENGER_REAL_TOAST=1 to send real notifications")
	}
	if err := InstallNotifiers(); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	want := []string{
		"hello çğış 👋",
		fmt.Sprintf("$(New-Item -ItemType File '%s')", ran),
		`<&>"' ]]></text><text>x`,
	}
	// Each from its own thread: Windows' COM is set up per thread, and Go sends from whichever it likes.
	for i, text := range want {
		done := make(chan error)
		go func() {
			runtime.LockOSThread() // not unlocked: the next goroutine gets another thread
			done <- Send("tuimessenger test", text, i == 0, i == 1)
		}()
		if err := <-done; err != nil {
			t.Fatalf("sending %q: %v", text, err)
		}
	}

	var got []string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if got = shownTexts(t); !slices.ContainsFunc(want, func(s string) bool { return !slices.Contains(got, s) }) {
			break
		}
	}
	for _, text := range want {
		if !slices.Contains(got, text) {
			t.Errorf("Windows doesn't hold %q; it has %q", text, got)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a command in a message ran")
	}
}

// shownTexts is the second line (the message) of every notification Windows holds for the app.
func shownTexts(t *testing.T) []string {
	t.Helper()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", toastHistory)
	cmd.Env = append(os.Environ(), "TOAST_APP_ID="+appID)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("reading notifications back: %v\n%s", err, out)
	}
	var texts []string
	for _, line := range strings.Fields(string(out)) {
		doc, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			t.Fatalf("unexpected output %q", out)
		}
		var toast struct {
			Texts []string `xml:"visual>binding>text"`
		}
		if err := xml.Unmarshal(doc, &toast); err != nil {
			t.Fatalf("%v in %s", err, doc)
		}
		if len(toast.Texts) == 2 {
			texts = append(texts, toast.Texts[1])
		}
	}
	return texts
}
