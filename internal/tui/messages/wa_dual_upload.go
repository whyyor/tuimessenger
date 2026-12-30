package messages

import (
	"encoding/base64"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
)

// waUnsupportedDataKey is where mautrix-whatsapp keeps the raw protobuf of a message it couldn't convert.
const waUnsupportedDataKey = "fi.mau.whatsapp.unsupported_message_data"

// waDualUploads are higher-quality copies WhatsApp sends right after a photo or video (statuses especially). The
// original is already shown; the bridge only turns some of them into edits, the rest arrive as "Unknown message type".
var waDualUploads = map[waE2E.MessageAssociation_AssociationType]bool{
	waE2E.MessageAssociation_HD_VIDEO_DUAL_UPLOAD:          true,
	waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD:          true,
	waE2E.MessageAssociation_HEVC_VIDEO_DUAL_UPLOAD:        true,
	waE2E.MessageAssociation_AV1_VIDEO_DUAL_UPLOAD:         true,
	waE2E.MessageAssociation_STREAMED_HD_VIDEO_DUAL_UPLOAD: true,
	waE2E.MessageAssociation_ORIGINAL_VIDEO_DUAL_UPLOAD:    true,
	waE2E.MessageAssociation_ORIGINAL_IMAGE_DUAL_UPLOAD:    true,
}

// isWhatsAppDualUpload reports whether evt is the bridge's placeholder for a duplicate-quality copy of a message.
func isWhatsAppDualUpload(evt *database.Event) bool {
	encoded, _ := evt.GetMautrixContent().Raw[waUnsupportedDataKey].(string)
	if encoded == "" {
		return false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	var msg waE2E.Message
	if proto.Unmarshal(data, &msg) != nil {
		return false
	}
	return waDualUploads[msg.GetMessageContextInfo().GetMessageAssociation().GetAssociationType()]
}
