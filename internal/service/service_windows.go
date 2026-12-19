package service

// Supported reports whether this system has a background service.
const Supported = false

func filePath() (string, error) { return "", ErrUnsupported }

// Install isn't available on Windows yet.
func Install(Spec) error { return ErrUnsupported }

// Start isn't available on Windows yet.
func Start() error { return ErrUnsupported }

// Uninstall has nothing to remove on Windows.
func Uninstall() error { return nil }

// Status describes the service in one line.
func Status() string { return "not available on Windows" }

// Hint has nothing to add on Windows.
func Hint() string { return "" }
