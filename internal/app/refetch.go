package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/bridges"
	"github.com/whyyor/tuimessenger/internal/media"
)

// maxPhotoOwners is how many people sharing one lost photo (e.g. a network's grey default) are asked for at once.
const maxPhotoOwners = 20

// RefetchPhoto gets a profile photo from its network again when our copy of it is gone: bridges only download a photo
// when it changes, so they never would. os.ErrNotExist if it isn't anyone's photo or the network has none.
func (a *App) RefetchPhoto(ctx context.Context, mediaID string) (*os.File, string, error) {
	found, err, _ := a.refetches.Do(mediaID, func() (any, error) {
		a.refetchLock.Lock() // one at a time, to go easy on the networks
		defer a.refetchLock.Unlock()
		return a.refetchPhoto(ctx, mediaID)
	})
	if err != nil {
		return nil, "", err
	}
	newID := found.(string)
	if media.IsDirect(newID) {
		return a.FetchMedia(ctx, newID, nil)
	}
	file, err := a.media.Open(newID)
	return file, "", err
}

// refetchPhoto returns the media ID the photo has now: the same one if it hasn't changed.
func (a *App) refetchPhoto(ctx context.Context, mediaID string) (string, error) {
	uri := id.ContentURI{Homeserver: a.opts.ServerName, FileID: mediaID}.CUString()
	var updated []id.ContentURIString
	var errs []error
	for _, br := range a.allBridges() {
		owners, err := photoOwners(ctx, br, uri)
		if err != nil {
			return "", err
		}
		for _, refetch := range a.photoRefetchers(br, owners) {
			newURI, err := refetch(ctx)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if a.mediaStored(mediaID) {
				return mediaID, nil
			}
			updated = append(updated, newURI)
		}
	}
	// With several owners we can't tell whose photo was asked for. Their chats get the new links on their own.
	if len(updated) == 1 && len(errs) == 0 && updated[0] != "" {
		parsed, err := updated[0].Parse()
		return parsed.FileID, err
	}
	if len(errs) > 0 {
		return "", fmt.Errorf("couldn't get a lost profile photo again: %w", errors.Join(errs...))
	}
	return "", os.ErrNotExist
}

func (a *App) mediaStored(mediaID string) bool {
	file, err := a.media.Open(mediaID)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

type owners struct {
	people []networkid.UserID
	groups []networkid.PortalKey
}

func photoOwners(ctx context.Context, br *bridgev2.Bridge, uri id.ContentURIString) (out owners, err error) {
	rows, err := br.DB.Query(ctx, `
		SELECT id, '', 0 FROM ghost WHERE bridge_id=$1 AND avatar_mxc=$2
		UNION ALL SELECT id, receiver, 1 FROM portal WHERE bridge_id=$1 AND avatar_mxc=$2 LIMIT $3
	`, br.ID, uri, maxPhotoOwners)
	if err != nil {
		return out, fmt.Errorf("failed to look up a photo's owner: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ownerID, receiver string
		var isGroup bool
		if err = rows.Scan(&ownerID, &receiver, &isGroup); err != nil {
			return out, err
		}
		if isGroup {
			out.groups = append(out.groups, networkid.PortalKey{ID: networkid.PortalID(ownerID), Receiver: networkid.UserLoginID(receiver)})
		} else {
			out.people = append(out.people, networkid.UserID(ownerID))
		}
	}
	return out, rows.Err()
}

// photoRefetchers has one function per owner; each returns the owner's link afterwards, "" without a photo.
func (a *App) photoRefetchers(br *bridgev2.Bridge, who owners) (out []func(context.Context) (id.ContentURIString, error)) {
	for _, userID := range who.people {
		out = append(out, func(ctx context.Context) (id.ContentURIString, error) {
			ghost, err := br.GetExistingGhostByID(ctx, userID)
			if err != nil || ghost == nil {
				return "", err
			}
			login := connectedLogin(br, "")
			if login == nil {
				return "", bridgev2.ErrNotLoggedIn
			}
			return a.refetchGhostPhoto(ctx, login, ghost)
		})
	}
	for _, key := range who.groups {
		out = append(out, func(ctx context.Context) (id.ContentURIString, error) {
			portal, err := br.GetExistingPortalByKey(ctx, key)
			if err != nil || portal == nil {
				return "", err
			}
			login := connectedLogin(br, key.Receiver)
			if login == nil {
				return "", bridgev2.ErrNotLoggedIn
			}
			return a.refetchGroupPhoto(ctx, login, portal)
		})
	}
	return out
}

// connectedLogin is a login that can reach the network; receiver is the one a chat belongs to, "" for any.
func connectedLogin(br *bridgev2.Bridge, receiver networkid.UserLoginID) *bridgev2.UserLogin {
	for _, login := range br.GetAllCachedUserLogins() {
		if (receiver == "" || login.ID == receiver) && login.Client != nil && login.Client.IsLoggedIn() {
			return login
		}
	}
	return nil
}

func (a *App) refetchGhostPhoto(ctx context.Context, login *bridgev2.UserLogin, ghost *bridgev2.Ghost) (id.ContentURIString, error) {
	info, err := askUserInfo(ctx, login, ghost)
	if err == nil && info == nil {
		info, err = askChatAbout(ctx, login, ghost)
	}
	if err != nil {
		return "", err
	} else if info == nil {
		return "", errors.New("the network said nothing about this person")
	}
	if avatar := info.Avatar; avatar != nil {
		if err = a.keepPhoto(ctx, avatar); err != nil {
			return "", err
		}
		// UpdateInfo would skip a photo whose ID we already have. Extra updates run under the ghost's lock.
		info.Avatar = nil
		info.ExtraUpdates = bridgev2.MergeExtraUpdaters(info.ExtraUpdates, func(ctx context.Context, ghost *bridgev2.Ghost) bool {
			ghost.AvatarSet = false
			return ghost.UpdateAvatar(ctx, avatar)
		})
	}
	ghost.UpdateInfo(ctx, info)
	return ghost.AvatarMXC, nil
}

// askUserInfo asks about someone as if we'd never met them, as networks don't answer (or only later) about people whose
// name they already gave us.
func askUserInfo(ctx context.Context, login *bridgev2.UserLogin, ghost *bridgev2.Ghost) (*bridgev2.UserInfo, error) {
	stranger := &bridgev2.Ghost{
		Ghost:  &database.Ghost{BridgeID: ghost.BridgeID, ID: ghost.ID},
		Bridge: ghost.Bridge,
		Intent: ghost.Intent,
	}
	if newMeta := ghost.Bridge.Network.GetDBMetaTypes().Ghost; newMeta != nil {
		stranger.Metadata = newMeta()
	}
	// Slack puts normal requests in a queue; this one it answers right away.
	if direct, ok := login.Client.(interface {
		GetUserInfoForMention(context.Context, *bridgev2.Ghost) (*bridgev2.UserInfo, error)
	}); ok {
		return direct.GetUserInfoForMention(ctx, stranger)
	}
	return login.Client.GetUserInfo(ctx, stranger)
}

// askChatAbout gets someone's profile from our chat with them: Instagram only sends it along with that.
func askChatAbout(ctx context.Context, login *bridgev2.UserLogin, ghost *bridgev2.Ghost) (*bridgev2.UserInfo, error) {
	portal, err := ghost.Bridge.GetDMPortal(ctx, login.ID, ghost.ID)
	if err != nil || portal == nil {
		return nil, err
	}
	chat, err := login.Client.GetChatInfo(ctx, portal)
	if err != nil || chat == nil || chat.Members == nil {
		return nil, err
	}
	return chat.Members.MemberMap[ghost.ID].UserInfo, nil
}

func (a *App) refetchGroupPhoto(ctx context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal) (id.ContentURIString, error) {
	var avatar *bridgev2.Avatar
	var err error
	if string(portal.Bridge.ID) == "whatsapp" {
		avatar, err = bridges.WhatsAppGroupPhoto(ctx, login, portal)
	} else {
		var info *bridgev2.ChatInfo
		if info, err = login.Client.GetChatInfo(ctx, portal); info != nil {
			avatar = info.Avatar
		}
	}
	if err != nil {
		return "", err
	} else if avatar == nil {
		return "", errors.New("the network said nothing about this group's photo")
	}
	if err = a.keepPhoto(ctx, avatar); err != nil {
		return "", err
	}
	portal.AvatarSet = false // else a photo whose ID we already have is skipped
	//lint:ignore SA1019 the only way to update just the photo, without a "changed the photo" line in the chat
	if portal.Internal().UpdateAvatar(ctx, avatar, nil, time.Time{}, true) {
		if err = portal.Save(ctx); err != nil {
			return "", err
		}
	}
	return portal.AvatarMXC, nil
}

// keepPhoto downloads a photo into our store before anything is changed, so a failed download changes nothing.
func (a *App) keepPhoto(ctx context.Context, avatar *bridgev2.Avatar) error {
	if avatar.Remove || avatar.MXC != "" || avatar.Get == nil {
		return nil
	}
	data, err := avatar.Get(ctx)
	if err != nil {
		return err
	}
	avatar.Get = func(context.Context) ([]byte, error) { return data, nil }
	_, err = a.media.Save(data)
	return err
}
