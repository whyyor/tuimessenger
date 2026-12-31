package messages

import (
	"github.com/gdamore/tcell/v2"

	"github.com/whyyor/tuimessenger/internal/tui/messages/html"
)

// ToggleCard is what LinkAt returns for a card's "show more" and "show less".
const ToggleCard = html.ToggleCard

// linkProbe is a screen that only notes which link is drawn at one cell.
type linkProbe struct {
	measureScreen
	x, y        int
	link, found string
}

func (p *linkProbe) SetContent(x, y int, _ rune, _ []rune, _ tcell.Style) {
	if x == p.x && y == p.y {
		p.found = p.link
	}
}

func (p *linkProbe) SetCell(x, y int, style tcell.Style, _ ...rune) {
	p.SetContent(x, y, 0, nil, style)
}

// LinkAt returns the link drawn at a cell of the message, laid out at width: an address, ToggleCard or "".
func (msg *UIMessage) LinkAt(x, y, width int) string {
	hw, ok := msg.Renderer.(*HTMLMessage)
	if !ok {
		return ""
	}
	if msg.ReplyTo != nil {
		y -= msg.ReplyTo.Height() + 1
	}
	if x < 0 || y < 0 || y >= hw.Height() {
		return ""
	}
	probe := &linkProbe{measureScreen: measureScreen{w: width, h: hw.Height()}, x: x, y: y}
	hw.Root.Draw(probe, html.DrawContext{IsSelected: msg.IsSelected, Link: &probe.link})
	return probe.found
}

// ToggleCard opens or closes the message's cards; false if there's nothing to open.
func (msg *UIMessage) ToggleCard() bool {
	hw, ok := msg.Renderer.(*HTMLMessage)
	if !ok || !html.ToggleCards(hw.Root) {
		return false
	}
	msg.bufferedWidth = 0
	return true
}

// MainURL is the address to open or copy for the message: its card's, else the first in its text.
func (msg *UIMessage) MainURL() string {
	if hw, ok := msg.Renderer.(*HTMLMessage); ok {
		if url := html.CardURL(hw.Root); IsWebURL(url) {
			return url
		}
	}
	return FirstURL(msg.Renderer.PlainText())
}

// SetAccent sets the colour of the bar beside the message's quotes and cards.
func (msg *UIMessage) SetAccent(color tcell.Color) {
	if hw, ok := msg.Renderer.(*HTMLMessage); ok {
		hw.Accent = color
	}
}
