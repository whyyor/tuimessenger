package config

import "testing"

func TestRetiredPreferenceIsNotAMistake(t *testing.T) {
	if _, problems := ParseUserFile([]byte("preferences:\n  disable_show_urls: true\n"), t.TempDir()); len(problems) > 0 {
		t.Errorf("problems: %v", problems)
	}
}
