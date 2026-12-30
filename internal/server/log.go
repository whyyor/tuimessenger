package server

import (
	"io"
	"time"

	"github.com/rs/zerolog"
)

// LogWriter formats the backend's log lines. People paste this log into bug reports, so fields with secrets are left out.
func LogWriter(out io.Writer, noColor bool) zerolog.ConsoleWriter {
	return zerolog.ConsoleWriter{Out: out, TimeFormat: time.TimeOnly, NoColor: noColor,
		// mautrix-signal logs this when a phone is linked, media backup key included.
		FieldsExclude: []string{"backup_info"}}
}
