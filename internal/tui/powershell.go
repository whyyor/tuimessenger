package tui

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// Windows counterparts of the macOS and Linux pieces (Finder dialog / zenity, pasteboard / wl-paste and xclip): Windows
// PowerShell, which comes with every Windows, and the .NET clipboard and file dialog. The scripts write UTF-8, so
// paths with non-ASCII names (ç, ş, ğ, …) come through whatever the console's code page.

const psPrelude = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
`

// psClipboardFiles lists files copied in Explorer (Ctrl+C), one path per line.
const psClipboardFiles = psPrelude + `foreach ($p in [System.Windows.Forms.Clipboard]::GetFileDropList()) { [Console]::Out.WriteLine($p) }
`

// psClipboardImage saves a copied image (a screenshot from Win+Shift+S, an image copied in a browser) as PNG to
// $env:TUIMESSENGER_CLIPBOARD_OUT; exit code 3 means the clipboard holds no image.
const psClipboardImage = psPrelude + `Add-Type -AssemblyName System.Drawing
$img = [System.Windows.Forms.Clipboard]::GetImage()
if ($img -eq $null) { exit 3 }
$img.Save($env:TUIMESSENGER_CLIPBOARD_OUT, [System.Drawing.Imaging.ImageFormat]::Png)
`

// psPickFiles opens the file dialog over the terminal (a topmost owner keeps it from opening behind it), starting in
// Downloads, and prints the chosen files one per line; nothing when cancelled.
const psPickFiles = psPrelude + `$owner = New-Object System.Windows.Forms.Form -Property @{ TopMost = $true }
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Multiselect = $true
$d.Title = 'Send to chat'
$downloads = Join-Path ([Environment]::GetFolderPath('UserProfile')) 'Downloads'
if (Test-Path $downloads) { $d.InitialDirectory = $downloads }
if ($d.ShowDialog($owner) -eq [System.Windows.Forms.DialogResult]::OK) {
	foreach ($p in $d.FileNames) { [Console]::Out.WriteLine($p) }
}
`

// psEncode is a script as -EncodedCommand takes it: base64 of UTF-16LE. Unlike -Command, no quoting can mangle it on
// its way through the Windows command line.
func psEncode(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, 2*len(units))
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2*i:], u)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// powershell runs a script with Windows PowerShell (STA, which the clipboard and dialogs need) and returns stdout;
// stderr stays out of the screen (it's in the *exec.ExitError).
var powershell = func(script string, env ...string) ([]byte, error) {
	cmd := exec.Command(powershellExe(), "-NoProfile", "-NonInteractive", "-STA", "-EncodedCommand", psEncode(script))
	cmd.Env = append(os.Environ(), env...)
	return cmd.Output()
}

// powershellExe is Windows PowerShell where Windows keeps it, not whatever powershell.exe comes first on PATH.
func powershellExe() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}

// psLines splits PowerShell's output into non-empty lines (it ends them with \r\n).
func psLines(out []byte) []string {
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// windowsClipboardFiles returns the files copied in Explorer.
func windowsClipboardFiles() []string {
	out, err := powershell(psClipboardFiles)
	if err != nil {
		return nil
	}
	var paths []string
	for _, p := range psLines(out) {
		if isFile(p) {
			paths = append(paths, p)
		}
	}
	return paths
}

// windowsClipboardPNG returns a copied image as PNG; empty when the clipboard holds no image.
func windowsClipboardPNG() ([]byte, error) {
	dir := filepath.Join(os.TempDir(), "tuimessenger-attach")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	tmp := filepath.Join(dir, "clipboard-"+time.Now().Format("150405.000000")+".png")
	defer os.Remove(tmp)
	if _, err := powershell(psClipboardImage, "TUIMESSENGER_CLIPBOARD_OUT="+tmp); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
			return nil, nil
		}
		return nil, err
	}
	return os.ReadFile(tmp)
}

// pickFilesWindows is the Windows file dialog; nil with no error means cancelled.
func pickFilesWindows() ([]string, error) {
	out, err := powershell(psPickFiles)
	if err != nil {
		return nil, err
	}
	return psLines(out), nil
}
