package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"

	"github.com/whyyor/tuimessenger/internal/config"
)

// photoNetwork is a network's client that only knows photos: "" is none, and people it doesn't have are an error.
type photoNetwork struct {
	bridgev2.NetworkAPI
	photos map[string]string
	asked  int
}

func (n *photoNetwork) IsLoggedIn() bool { return true }
func (n *photoNetwork) Disconnect()      {}

func (n *photoNetwork) avatar(owner string) (*bridgev2.Avatar, error) {
	n.asked++
	photo, ok := n.photos[owner]
	if !ok {
		return nil, errors.New("offline")
	}
	// The same ID whatever the photo is: the bridge would think nothing changed.
	return &bridgev2.Avatar{ID: "same", Remove: photo == "", Get: func(context.Context) ([]byte, error) { return []byte(photo), nil }}, nil
}

func (n *photoNetwork) GetUserInfo(_ context.Context, ghost *bridgev2.Ghost) (*bridgev2.UserInfo, error) {
	if ghost.Name != "" || ghost.ID == "ivy" {
		return nil, nil // like Messenger, once we have their name, and Instagram, always
	}
	avatar, err := n.avatar(string(ghost.ID))
	return &bridgev2.UserInfo{Avatar: avatar}, err
}

func (n *photoNetwork) GetChatInfo(_ context.Context, portal *bridgev2.Portal) (*bridgev2.ChatInfo, error) {
	if portal.OtherUserID != "" {
		avatar, err := n.avatar(string(portal.OtherUserID))
		return &bridgev2.ChatInfo{Members: &bridgev2.ChatMemberList{MemberMap: bridgev2.ChatMemberMap{
			portal.OtherUserID: {UserInfo: &bridgev2.UserInfo{Avatar: avatar}},
		}}}, err
	}
	avatar, err := n.avatar(string(portal.ID))
	return &bridgev2.ChatInfo{Avatar: avatar}, err
}

func TestRefetchPhoto(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	owner := id.UserID("@you:tuimessenger.local")
	a, err := New(ctx, Options{Log: zerolog.Nop(), Config: &config.Config{}, DataDir: dir, Networks: []string{"instagram"},
		ServerName: "tuimessenger.local", Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Stop)
	br := a.Bridge("instagram")
	network := &photoNetwork{photos: map[string]string{}}
	user, err := br.GetUserByMXID(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	_, err = user.NewLogin(ctx, &database.UserLogin{ID: "me"}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error { login.Client = network; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	// person has a photo stored before the test, like everyone the bridge has met.
	person := func(name, photo string) *bridgev2.Ghost {
		ghost, err := br.GetGhostByID(ctx, networkid.UserID(name))
		if err != nil {
			t.Fatal(err)
		}
		ghost.UpdateInfo(ctx, &bridgev2.UserInfo{Name: &name, Avatar: &bridgev2.Avatar{ID: "same",
			Get: func(context.Context) ([]byte, error) { return []byte(photo), nil }}})
		return ghost
	}
	lose := func(uri id.ContentURIString) string {
		mediaID := uri.ParseOrIgnore().FileID
		if err := os.Remove(filepath.Join(dir, "media", mediaID)); err != nil {
			t.Fatal(err)
		}
		return mediaID
	}
	get := func(mediaID string) (string, error) {
		file, _, err := a.RefetchPhoto(ctx, mediaID)
		if err != nil {
			return "", err
		}
		defer file.Close()
		data, _ := io.ReadAll(file)
		return string(data), nil
	}

	maya := person("maya", "maya's photo")
	network.photos["maya"] = "maya's photo"
	link := maya.AvatarMXC
	if got, err := get(lose(link)); got != "maya's photo" || err != nil || maya.AvatarMXC != link {
		t.Errorf("unchanged: %q, %v, link %s", got, err, maya.AvatarMXC)
	}

	network.photos["maya"] = "a new one"
	if got, err := get(lose(link)); got != "a new one" || err != nil {
		t.Errorf("changed: %q, %v", got, err)
	}
	profile, _ := a.Store.GetProfile(ctx, maya.Intent.GetMXID())
	if maya.AvatarMXC == link || profile.AvatarURL != maya.AvatarMXC {
		t.Errorf("the chat gets the new link: %s, %s", maya.AvatarMXC, profile.AvatarURL)
	}
	saved, _ := br.DB.Ghost.GetByID(ctx, "maya")
	if saved.AvatarMXC != maya.AvatarMXC {
		t.Error("the new link is saved")
	}

	link = maya.AvatarMXC
	lost := lose(link)
	delete(network.photos, "maya")
	if _, err = get(lost); err == nil || errors.Is(err, os.ErrNotExist) || maya.AvatarMXC != link || !maya.AvatarSet {
		t.Errorf("a failed try changes nothing: %v, %s", err, maya.AvatarMXC)
	}
	network.photos["maya"] = ""
	if _, err = get(lost); !errors.Is(err, os.ErrNotExist) || maya.AvatarMXC != "" {
		t.Errorf("removed: %v, %s", err, maya.AvatarMXC)
	}

	// Two people with the same photo, and one changed theirs: nobody may get the other's.
	adam, zoe := person("adam", "grey"), person("zoe", "grey")
	network.photos["adam"], network.photos["zoe"] = "adam's own", "zoe's own"
	if got, err := get(lose(adam.AvatarMXC)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("whose photo is it? got %q, %v", got, err)
	}
	if adam.AvatarMXC == zoe.AvatarMXC {
		t.Error("both have their own now")
	}

	ivy := person("ivy", "ivy's photo")
	network.photos["ivy"] = "ivy's photo"
	lost = lose(ivy.AvatarMXC)
	if _, err = get(lost); err == nil {
		t.Error("nothing to ask without a chat")
	}
	dm, err := br.GetPortalByKey(ctx, networkid.PortalKey{ID: "chat with ivy", Receiver: "me"})
	if err != nil {
		t.Fatal(err)
	}
	dm.RoomType, dm.OtherUserID = database.RoomTypeDM, "ivy"
	if err = dm.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := get(lost); got != "ivy's photo" || err != nil {
		t.Errorf("from the chat with her: %q, %v", got, err)
	}

	group, err := br.GetPortalByKey(ctx, networkid.PortalKey{ID: "group", Receiver: "me"})
	if err != nil {
		t.Fatal(err)
	}
	group.MXID, group.AvatarID, group.AvatarSet = "!group:tuimessenger.local", "same", true
	groupPhoto, _ := a.media.Save([]byte("group"))
	group.AvatarMXC = id.ContentURI{Homeserver: "tuimessenger.local", FileID: groupPhoto}.CUString()
	if err = group.Save(ctx); err != nil {
		t.Fatal(err)
	}
	network.photos["group"] = "group 2"
	if got, err := get(lose(group.AvatarMXC)); got != "group 2" || err != nil {
		t.Errorf("group: %q, %v", got, err)
	}

	asked := network.asked
	if _, err = get(groupPhoto[1:] + "0"); !errors.Is(err, os.ErrNotExist) || network.asked != asked {
		t.Errorf("not a profile photo: %v", err)
	}
}
