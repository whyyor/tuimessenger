package html

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"go.mau.fi/mauview"
)

// Colours of links and of small print (set by the UI theme).
var (
	LinkColor = tcell.NewHexColor(0x7e9cd8)
	DimColor  = tcell.NewHexColor(0x8a8a94)
)

// LinkEntity is a web link whose text isn't its address: the address isn't drawn, but it's in PlainText (copying,
// opening) and under the pointer.
type LinkEntity struct {
	*ContainerEntity
	URL string

	hideAddress bool // the bridge says the text is enough
}

func (le *LinkEntity) AdjustStyle(fn AdjustStyleFunc, reason AdjustStyleReason) Entity {
	le.ContainerEntity.AdjustStyle(fn, reason)
	return le
}

func (le *LinkEntity) Clone() Entity {
	return &LinkEntity{ContainerEntity: le.ContainerEntity.Clone().(*ContainerEntity), URL: le.URL, hideAddress: le.hideAddress}
}

func (le *LinkEntity) PlainText() string {
	text := le.ContainerEntity.PlainText()
	if le.hideAddress || strings.Contains(text, le.URL) {
		return text
	}
	return fmt.Sprintf("%s (%s)", text, le.URL)
}

func (le *LinkEntity) Draw(screen mauview.Screen, ctx DrawContext) {
	ctx.link(le.URL, func() { le.ContainerEntity.Draw(screen, ctx) })
}

// link runs draw with ctx.Link naming what is being drawn.
func (ctx DrawContext) link(url string, draw func()) {
	if ctx.Link != nil {
		*ctx.Link = url
		defer func() { *ctx.Link = "" }()
	}
	draw()
}
