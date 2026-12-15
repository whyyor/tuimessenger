package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeYAML(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tuimessenger.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readYAML(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Nested keys are set, renamed and deleted; everything else, comments included, stays as it was.
func TestNestedKeys(t *testing.T) {
	path := writeYAML(t, `# my settings
theme: tokyonight
profiles:
  # for the day job
  work: {networks: [slack]}
`)
	if err := SetStringsAt(path, []string{"profiles", "work", "networks"}, []string{"slack", "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	if err := SetStringsAt(path, []string{"profiles", "family", "networks"}, []string{"whatsapp"}); err != nil {
		t.Fatal(err)
	}
	got := readYAML(t, path)
	for _, want := range []string{"# my settings", "theme: tokyonight", "# for the day job", "networks: [slack, whatsapp]", "family:\n    networks: [whatsapp]"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	if err := RenameKey(path, []string{"profiles", "work"}, "office"); err != nil {
		t.Fatal(err)
	}
	got = readYAML(t, path)
	if !strings.Contains(got, "office:") || strings.Contains(got, "work:") || !strings.Contains(got, "# for the day job") {
		t.Errorf("renamed, comment kept:\n%s", got)
	}
	if strings.Index(got, "office") > strings.Index(got, "family") {
		t.Errorf("renaming keeps the place:\n%s", got)
	}

	if err := DeleteKey(path, []string{"profiles", "office"}); err != nil {
		t.Fatal(err)
	}
	if got = readYAML(t, path); strings.Contains(got, "office") || !strings.Contains(got, "family") {
		t.Errorf("deleted one:\n%s", got)
	}
	// The last one: the empty profiles section goes too; the rest stays.
	if err := DeleteKey(path, []string{"profiles", "family"}); err != nil {
		t.Fatal(err)
	}
	if got = readYAML(t, path); strings.Contains(got, "profiles") || !strings.Contains(got, "theme: tokyonight") {
		t.Errorf("empty section removed, the rest kept:\n%s", got)
	}

	// Missing keys aren't errors, and a missing file is created.
	if err := DeleteKey(path, []string{"profiles", "nope"}); err != nil {
		t.Error(err)
	}
	if err := RenameKey(path, []string{"profiles", "nope"}, "x"); err != nil {
		t.Error(err)
	}
	fresh := filepath.Join(t.TempDir(), "new.yaml")
	if err := SetStringsAt(fresh, []string{"profiles", "work", "networks"}, []string{"slack"}); err != nil || !strings.Contains(readYAML(t, fresh), "work:") {
		t.Errorf("a new file: %v", err)
	}
}

// SetBoolAt writes a nested bool, creating the sections, and replaces an existing value.
func TestSetBoolAt(t *testing.T) {
	path := writeYAML(t, "# mine\nprofiles:\n  work: {networks: [slack]}\n")
	if err := SetBoolAt(path, []string{"profiles", "work", "mute_others"}, true); err != nil {
		t.Fatal(err)
	}
	if got := readYAML(t, path); !strings.Contains(got, "mute_others: true") || !strings.Contains(got, "# mine") {
		t.Errorf("set:\n%s", got)
	}
	if err := SetBoolAt(path, []string{"profiles", "work", "mute_others"}, false); err != nil {
		t.Fatal(err)
	}
	if got := readYAML(t, path); !strings.Contains(got, "mute_others: false") || strings.Count(got, "mute_others") != 1 {
		t.Errorf("replaced:\n%s", got)
	}
}
