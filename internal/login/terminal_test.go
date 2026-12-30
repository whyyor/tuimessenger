package login

import (
	"testing"

	"go.mau.fi/util/l10n"
	"maunium.net/go/mautrix/bridgev2"
)

func TestOptionList(t *testing.T) {
	got := optionList([]bridgev2.LoginInputOption{{Value: "sms", Label: l10n.Unlocalized("Text message")}, {Value: "app", Label: l10n.Unlocalized("app")}})
	if want := "sms (Text message), app"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
