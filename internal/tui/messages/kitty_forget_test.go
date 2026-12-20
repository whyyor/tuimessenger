package messages

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// After mpv or yazi had the terminal, images are sent again: never placed without data, as if the terminal still
// had them (that left blank boxes).
func TestForgetKittyImagesSendsAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("keeps the fake tty open, which Windows won't let TempDir delete")
	}
	out, err := os.Create(filepath.Join(t.TempDir(), "tty"))
	if err != nil {
		t.Fatal(err)
	}
	kittyTTYOnce.Do(func() { kittyTTY = out })
	if kittyTTY != out {
		t.Skip("the kitty tty was already opened by another test")
	}
	png := []byte("not-really-a-png")
	img := kittyImageFor("mxc://test/forget")
	if !kittyEnsurePlaced(img, png, 4, 2) || !kittyTransmitted("mxc://test/forget") {
		t.Fatal("first placement didn't send the image")
	}
	ForgetKittyImages()
	if kittyTransmitted("mxc://test/forget") {
		t.Fatal("still marked as sent after ForgetKittyImages")
	}
	if kittyEnsurePlaced(img, nil, 4, 2) || kittyTransmitted("mxc://test/forget") {
		t.Fatal("placed without data after the terminal lost it")
	}
	if !kittyEnsurePlaced(img, png, 4, 2) {
		t.Fatal("couldn't send it again")
	}
	data, _ := os.ReadFile(out.Name())
	if n := strings.Count(string(data), "a=t,"); n != 2 {
		t.Fatalf("image sent %d times, want 2", n)
	}
}
