package notification

import (
	"encoding/xml"
	"strings"
)

// toastXML is the toast's XML, with title and text escaped so they stay plain text.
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
		_ = xml.EscapeText(&b, []byte(line))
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
