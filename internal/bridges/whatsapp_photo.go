package bridges

import (
	"context"
	"crypto/sha256"

	"go.mau.fi/mautrix-whatsapp/pkg/waid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// WhatsAppGroupPhoto is a link to a group's current photo, downloaded when opened. The bridge makes these for people but
// not for groups.
func WhatsAppGroupPhoto(ctx context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal) (*bridgev2.Avatar, error) {
	jid, err := waid.ParsePortalID(portal.ID)
	if err != nil {
		return nil, err
	}
	avatarID := waid.MakeRandomAvatarID()
	mediaID := waid.MakeAvatarMediaID(jid, avatarID, login.ID, portal.RoomType == database.RoomTypeSpace)
	mxc, err := portal.Bridge.Matrix.GenerateContentURI(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	return &bridgev2.Avatar{ID: networkid.AvatarID(avatarID), MXC: mxc, Hash: sha256.Sum256([]byte(avatarID))}, nil
}
