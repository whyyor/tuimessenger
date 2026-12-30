package server

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestLogWriterHidesSignalBackupKey(t *testing.T) {
	var out bytes.Buffer
	log := zerolog.New(LogWriter(&out, true)).With().Str("network", "signal").Logger()
	log.Info().Any("backup_info", map[string]string{"mediaRootBackupKey": "s3cret"}).Msg("Received backup info")
	line := out.String()
	if strings.Contains(line, "s3cret") || strings.Contains(line, "backup_info") {
		t.Errorf("the key is in the log: %s", line)
	}
	if !strings.Contains(line, "Received backup info") || !strings.Contains(line, "network=signal") {
		t.Errorf("the rest of the line should stay: %s", line)
	}
}
