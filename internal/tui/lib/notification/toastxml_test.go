package notification

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestToastXMLKeepsTextPlain(t *testing.T) {
	evil := []string{
		`$(Start-Process calc)`,
		"line\n\"@\nStart-Process calc\n@\"",
		`]]><action activationType="protocol" arguments="file:///C:/x.exe" content="x"/><text><![CDATA[`,
		`</text></binding></visual><actions><action content="x" arguments="y"/></actions><visual><binding><text>`,
		`<&>"' \x00\x1b[31m`,
		"çğış 👋🏽 日本",
	}
	for _, s := range evil {
		doc := toastXML("from "+s, s, true, true)
		var parsed struct {
			Duration string   `xml:"duration,attr"`
			Texts    []string `xml:"visual>binding>text"`
			Actions  []string `xml:"actions>action"`
			Audio    struct {
				Src string `xml:"src,attr"`
			} `xml:"audio"`
		}
		if err := xml.Unmarshal([]byte(doc), &parsed); err != nil {
			t.Fatalf("%q: not valid XML: %v\n%s", s, err, doc)
		}
		if len(parsed.Texts) != 2 || len(parsed.Actions) != 0 || strings.Contains(doc, "<action") {
			t.Errorf("%q: text changed the toast's structure:\n%s", s, doc)
		}
		if want := strings.ToValidUTF8(strings.Map(xmlSafe, s), ""); parsed.Texts[1] != want {
			t.Errorf("%q: text not kept as is: %q", s, parsed.Texts[1])
		}
		if i := strings.IndexFunc(doc, func(r rune) bool { return r > 0x7e }); i >= 0 {
			t.Errorf("%q: not all ASCII, Windows would get it cut short: %q", s, doc[i:])
		}
		if parsed.Duration != "long" || parsed.Audio.Src != "ms-winsoundevent:Notification.IM" {
			t.Errorf("critical/sound lost: %s", doc)
		}
	}
}

func TestToastXMLOptions(t *testing.T) {
	doc := toastXML("", "hi", false, false)
	if !strings.Contains(doc, `duration="short"`) || !strings.Contains(doc, `<audio silent="true"/>`) {
		t.Errorf("want short and silent: %s", doc)
	}
	if strings.Count(doc, "<text>") != 1 {
		t.Errorf("empty title should be left out: %s", doc)
	}
}

// xmlSafe is what xml.EscapeText does to characters XML can't hold.
func xmlSafe(r rune) rune {
	if r == 0 || r == 0x1b {
		return '\uFFFD'
	}
	return r
}
