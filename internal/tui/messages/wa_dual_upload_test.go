package messages

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"go.mau.fi/util/ptr"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
	"maunium.net/go/mautrix/event"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
)

func TestWhatsAppDualUploadIsNoise(t *testing.T) {
	encode := func(msg *waE2E.Message) string {
		data, _ := proto.Marshal(msg)
		return base64.StdEncoding.EncodeToString(data)
	}
	associated := func(assoc waE2E.MessageAssociation_AssociationType) string {
		return encode(&waE2E.Message{
			MessageContextInfo: &waE2E.MessageContextInfo{
				MessageAssociation: &waE2E.MessageAssociation{AssociationType: assoc.Enum()},
			},
			AssociatedChildMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
				VideoMessage: &waE2E.VideoMessage{Mimetype: ptr.Ptr("video/mp4")},
			}},
		})
	}
	evt := func(msgtype event.MessageType, data string) *database.Event {
		content := map[string]any{"msgtype": msgtype, "body": "Unknown message type, please view it on the WhatsApp app"}
		if data != "" {
			content[waUnsupportedDataKey] = data
		}
		raw, _ := json.Marshal(content)
		return &database.Event{Type: event.EventMessage.Type, Content: raw}
	}
	cases := []struct {
		name string
		evt  *database.Event
		want bool
	}{
		{"hevc status copy", evt(event.MsgNotice, associated(waE2E.MessageAssociation_HEVC_VIDEO_DUAL_UPLOAD)), true},
		{"original image copy", evt(event.MsgNotice, associated(waE2E.MessageAssociation_ORIGINAL_IMAGE_DUAL_UPLOAD)), true},
		{"other association", evt(event.MsgNotice, associated(waE2E.MessageAssociation_STATUS_POLL)), false},
		{"payment stays visible", evt(event.MsgNotice, encode(&waE2E.Message{SendPaymentMessage: &waE2E.SendPaymentMessage{}})), false},
		{"no raw data", evt(event.MsgNotice, ""), false},
		{"broken base64", evt(event.MsgNotice, "not base64!"), false},
		{"text, not notice", evt(event.MsgText, associated(waE2E.MessageAssociation_HEVC_VIDEO_DUAL_UPLOAD)), false},
	}
	for _, c := range cases {
		if got := isBridgeNoise(c.evt); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
