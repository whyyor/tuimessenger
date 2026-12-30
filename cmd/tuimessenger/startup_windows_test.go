package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These start the real tuimessenger.exe in a Windows pseudo console (what Windows Terminal uses) and use it like a
// person would. CI sets the two paths: the build users get, and one with the demo backend (-tags devdemo).
func startupExes(t *testing.T) (exe, demo string) {
	exe, demo = os.Getenv("TUIMESSENGER_EXE"), os.Getenv("TUIMESSENGER_DEMO_EXE")
	if exe == "" || demo == "" {
		t.Skip("TUIMESSENGER_EXE and TUIMESSENGER_DEMO_EXE aren't set")
	}
	return exe, demo
}

// A new user: choose a password, and the backend inside the app brings up the networks.
func TestStartupFirstRun(t *testing.T) {
	exe, _ := startupExes(t)
	c := startConsole(t, exe, "http://127.0.0.1:18108")
	c.waitFor("Complete setup")
	c.press("\r")
	c.waitFor("at least 8 characters")
	c.press("test-password\ttest-password\r")
	c.waitFor("WhatsApp")
	c.waitFor("not logged in")
	c.quit()
}

// Chats show up, one opens, and a message goes out; the second start is already logged in.
func TestStartupChats(t *testing.T) {
	exe, demo := startupExes(t)
	const addr = "127.0.0.1:18109"
	server := exec.Command(demo, "demo", "serve", "-data", t.TempDir(), "-media", t.TempDir(), "-listen", addr)
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			_ = server.Process.Kill()
			_ = server.Wait()
		}
	}
	defer stop()
	waitUntil(t, "the demo backend", func() bool {
		resp, err := http.Get("http://" + addr + "/_matrix/client/versions")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})

	c := startConsole(t, exe, "http://"+addr)
	c.waitFor("Complete setup")
	c.press("\r")
	c.waitFor("your tuimessenger password")
	c.press("demo-password\r")
	c.waitFor("Maya")
	c.waitFor("Networks")
	c.press("\x1b") // close the Networks panel
	time.Sleep(time.Second)
	c.openChat("Maya")
	c.press("hello-from-windows\r")
	c.waitFor("hello-from-windows")
	time.Sleep(2 * time.Second)
	c.quit()

	// Seeing it above can mean it was only typed; after a restart it comes from the saved chat.
	c = c.again()
	c.waitFor("Maya")
	c.openChat("Maya")
	c.waitFor("hello-from-windows")
	c.quit()
	stop()
}

type console struct {
	t                *testing.T
	exe, url         string
	dataDir, logDir  string
	pty              windows.Handle
	process          windows.Handle
	in               *os.File
	mu               sync.Mutex
	out              strings.Builder
	closed, finished bool
}

func startConsole(t *testing.T, exe, url string) *console {
	c := &console{t: t, exe: exe, url: url, dataDir: t.TempDir(), logDir: t.TempDir()}
	c.start()
	return c
}

// again starts the app once more with the same data.
func (c *console) again() *console {
	next := &console{t: c.t, exe: c.exe, url: c.url, dataDir: c.dataDir, logDir: c.logDir}
	next.start()
	return next
}

func (c *console) start() {
	t := c.t
	t.Helper()
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	var inR, inW, outR, outW windows.Handle
	must("input pipe", windows.CreatePipe(&inR, &inW, nil, 0))
	must("output pipe", windows.CreatePipe(&outR, &outW, nil, 0))
	must("pseudo console", windows.CreatePseudoConsole(windows.Coord{X: 120, Y: 34}, inR, outW, 0, &c.pty))
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	c.in = os.NewFile(uintptr(inW), "console input")
	output := os.NewFile(uintptr(outR), "console output")
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := output.Read(buf)
			c.mu.Lock()
			c.out.Write(buf[:n])
			c.mu.Unlock()
			if err != nil {
				_ = output.Close()
				return
			}
		}
	}()

	attrs, err := windows.NewProcThreadAttributeList(1)
	must("attributes", err)
	defer attrs.Delete()
	// The attribute's value is the handle itself, not a pointer to it.
	must("attributes", attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&c.pty)), unsafe.Sizeof(c.pty)))
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.Flags = windows.STARTF_USESTDHANDLES // none given: or the app would write to go test's own output
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{
		c.exe, "tui", "-data", c.dataDir, "-logs", c.logDir, "-server", c.url}))
	must("command line", err)
	var pi windows.ProcessInformation
	must("start tuimessenger.exe", windows.CreateProcess(nil, line, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &si.StartupInfo, &pi))
	_ = windows.CloseHandle(pi.Thread)
	c.process = pi.Process
	t.Cleanup(c.close)
}

func (c *console) close() {
	if c.closed {
		return
	}
	c.closed = true
	if !c.finished {
		_ = windows.TerminateProcess(c.process, 1)
		_, _ = windows.WaitForSingleObject(c.process, 5000)
	}
	windows.ClosePseudoConsole(c.pty)
	_ = c.in.Close()
	_ = windows.CloseHandle(c.process)
}

var (
	cursorForward = regexp.MustCompile(`\x1b\[\d*C`)
	escapes       = regexp.MustCompile(`\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1bP[^\x1b]*\x1b\\|\x1b\[[0-9;:?<=>]*[ -/]*[@-~]|\x1b[ -/]*[0-~]`)
)

// text is everything drawn so far, without colours and cursor moves.
func (c *console) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return escapes.ReplaceAllString(cursorForward.ReplaceAllString(c.out.String(), " "), "")
}

func (c *console) contains(want string) bool { return strings.Contains(c.text(), want) }

func (c *console) exited() bool {
	state, _ := windows.WaitForSingleObject(c.process, 0)
	return state == windows.WAIT_OBJECT_0
}

func (c *console) waitFor(want string) {
	c.t.Helper()
	deadline := time.Now().Add(time.Minute)
	for !c.contains(want) {
		if c.exited() {
			c.fail(fmt.Sprintf("it closed before showing %q", want))
		} else if time.Now().After(deadline) {
			c.fail(fmt.Sprintf("it never showed %q", want))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (c *console) press(keys string) {
	c.t.Helper()
	time.Sleep(300 * time.Millisecond) // let the screen that asked for them settle
	if _, err := c.in.WriteString(keys); err != nil {
		c.t.Fatal(err)
	}
}

// openChat finds a chat with Ctrl+K, which doesn't depend on what's unread.
func (c *console) openChat(name string) {
	c.t.Helper()
	c.press("\x0b")
	time.Sleep(time.Second)
	c.press(name)
	time.Sleep(time.Second)
	c.press("\r")
	time.Sleep(2 * time.Second)
}

// quit presses Ctrl+C (which first closes an open panel) until the app is gone, and checks that it left cleanly.
func (c *console) quit() {
	c.t.Helper()
	for i := 0; i < 5 && !c.exited(); i++ {
		c.press("\x03")
		_, _ = windows.WaitForSingleObject(c.process, 8000)
	}
	if !c.exited() {
		c.fail("Ctrl+C doesn't quit it")
	}
	c.finished = true
	var code uint32
	if err := windows.GetExitCodeProcess(c.process, &code); err != nil || code != 0 {
		c.fail(fmt.Sprintf("exit code %d (%v)", code, err))
	}
	if trace, _ := os.ReadFile(filepath.Join(c.logDir, "crash.log")); strings.Contains(string(trace), "goroutine ") {
		c.fail("it crashed")
	}
	c.close()
}

func (c *console) fail(why string) {
	c.t.Helper()
	for _, name := range []string{"crash.log", "client.log", "tuimessenger.log"} {
		if data, err := os.ReadFile(filepath.Join(c.logDir, name)); err == nil {
			c.t.Logf("== %s\n%s", name, tail(string(data), 3000))
		}
	}
	c.t.Fatalf("%s. Drawn so far:\n%s", why, tail(c.text(), 6000))
}

func tail(s string, n int) string { return s[max(0, len(s)-n):] }

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("gave up waiting for %s", what)
		}
	}
}
