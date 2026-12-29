package notification

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// toastXML is the toast's XML, with title and text escaped so they stay plain text. All of it is
// ASCII: go-ole measures strings in runes where Windows counts UTF-16 units, so each emoji would cut a character off
// the end.
func toastXML(title, text string, critical, sound bool) string {
	var b strings.Builder
	duration := "short"
	if critical {
		duration = "long"
	}
	b.WriteString(`<toast duration="` + duration + `"><visual><binding template="ToastGeneric">`)
	for _, line := range []string{title, text} {
		if line == "" {
			continue
		}
		b.WriteString("<text>")
		writePlain(&b, line)
		b.WriteString("</text>")
	}
	b.WriteString("</binding></visual>")
	if sound {
		b.WriteString(`<audio src="ms-winsoundevent:Notification.IM"/>`)
	} else {
		b.WriteString(`<audio silent="true"/>`)
	}
	b.WriteString("</toast>")
	return b.String()
}

// writePlain writes text escaped for XML, with everything outside ASCII as character references.
func writePlain(b *strings.Builder, text string) {
	var escaped strings.Builder
	_ = xml.EscapeText(&escaped, []byte(text))
	for _, r := range escaped.String() {
		if r < 0x80 {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(b, "&#x%X;", r)
		}
	}
}
