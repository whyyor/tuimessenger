package html

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"go.mau.fi/mauview"
	"golang.org/x/net/html"

	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

const (
	// ToggleCard is what DrawContext.Link says over a card's "show more".
	ToggleCard = "card:toggle"

	quoteBar      = '▎'
	quoteIndent   = 2
	cardMaxWidth  = 100
	cardTitleRows = 2
	cardBodyRows  = 2
	showMore      = "show more"
	showLess      = "show less"
	detailGap     = 2
)

// CardEntity is an app's post on Slack (GitHub, Jira…): its title, two lines of text and its details on one line,
// until it's opened.
type CardEntity struct {
	*BaseEntity
	Title, URL string
	Body       string
	Details    string
	// Full is the whole card.
	Full *ContainerEntity
	Open bool

	full        bool // what CalculateBuffer laid out
	title, body []string
	details     string
	more        bool
	richBody    bool // links or lists that only the whole card shows
}

func (ce *CardEntity) AdjustStyle(fn AdjustStyleFunc, reason AdjustStyleReason) Entity {
	ce.Style = fn(ce.Style)
	ce.Full.AdjustStyle(fn, reason)
	return ce
}

func (ce *CardEntity) Clone() Entity {
	clone := *ce
	clone.BaseEntity = ce.BaseEntity.Clone().(*BaseEntity)
	clone.Full = ce.Full.Clone().(*ContainerEntity)
	return &clone
}

func (ce *CardEntity) PlainText() string { return ce.Full.PlainText() }

func (ce *CardEntity) String() string { return "&html.CardEntity{" + ce.Full.String() + "},\n" }

func (ce *CardEntity) CalculateBuffer(width, startX int, ctx DrawContext) int {
	ce.BaseEntity.CalculateBuffer(width, startX, ctx)
	width = min(width, cardMaxWidth)
	inner := max(width-quoteIndent, 1)
	var cutTitle, cutBody bool
	ce.title, cutTitle = wrapRows(ce.Title, inner, cardTitleRows)
	ce.body, cutBody = wrapRows(ce.Body, inner, cardBodyRows)
	ce.more = cutTitle || cutBody || ce.richBody || runewidth.StringWidth(ce.Details) > inner
	room := inner
	if ce.more {
		room -= len(showMore) + detailGap
	}
	ce.details = ""
	if room > 0 {
		ce.details = runewidth.Truncate(ce.Details, room, "…")
	}
	ce.full = ce.Open || ctx.BareMessages
	if ce.full {
		ce.Full.CalculateBuffer(width, 0, ctx)
		ce.height = ce.Full.Height()
		if !ctx.BareMessages {
			ce.height++
		}
		return 0
	}
	ce.height = len(ce.title) + len(ce.body)
	if ce.more || ce.details != "" {
		ce.height++
	}
	return 0
}

func (ce *CardEntity) Draw(screen mauview.Screen, ctx DrawContext) {
	width, _ := screen.Size()
	width = min(width, cardMaxWidth)
	drawQuoteBar(screen, ce.height, ctx)
	dim, link := tcell.StyleDefault.Foreground(DimColor), tcell.StyleDefault.Foreground(LinkColor)
	line := func(text string, x, y int, style tcell.Style) {
		widget.WriteLine(screen, mauview.AlignLeft, text, x, y, max(width-x, 1), style)
	}
	toggle := func(text string, y int) {
		ctx.link(ToggleCard, func() { line(text, quoteIndent, y, link) })
	}
	if ce.full {
		h := ce.Full.Height()
		ce.Full.Draw(&mauview.ProxyScreen{Parent: screen, Width: width, Height: h, Style: ce.Style}, ctx)
		if ce.height > h {
			toggle(showLess, h)
		}
		return
	}
	y := 0
	titleStyle := ce.Style.Bold(true)
	if ce.URL != "" {
		titleStyle = titleStyle.Foreground(LinkColor)
	}
	ctx.link(ce.URL, func() {
		for _, row := range ce.title {
			line(row, quoteIndent, y, titleStyle)
			y++
		}
	})
	for _, row := range ce.body {
		line(row, quoteIndent, y, dim)
		y++
	}
	x := quoteIndent
	if ce.more {
		toggle(showMore, y)
		x += len(showMore) + detailGap
	}
	line(ce.details, x, y, dim)
}

// drawQuoteBar draws the bar left of a quote or card.
func drawQuoteBar(screen mauview.Screen, height int, ctx DrawContext) {
	color := ctx.Accent
	if color == tcell.ColorDefault {
		color = DimColor
	}
	for y := range height {
		screen.SetContent(0, y, quoteBar, nil, tcell.StyleDefault.Foreground(color))
	}
}

// wrapRows wraps text at width into at most limit rows; cut says some of it didn't fit.
func wrapRows(text string, width, limit int) (rows []string, cut bool) {
	words := strings.Fields(text)
	for len(words) > 0 {
		row := words[0]
		n := 1
		for n < len(words) && runewidth.StringWidth(row)+1+runewidth.StringWidth(words[n]) <= width {
			row += " " + words[n]
			n++
		}
		if runewidth.StringWidth(row) > width { // one word wider than the row
			head := runewidth.Truncate(row, width, "")
			if head == "" {
				return rows, true
			}
			words[0] = row[len(head):]
			row, n = head, 0
		}
		words = words[n:]
		if len(rows) == limit-1 && len(words) > 0 {
			return append(rows, runewidth.Truncate(row, max(width-1, 0), "")+"…"), true
		}
		rows = append(rows, row)
	}
	return rows, false
}

// walkCards calls fn for each card in the entity.
func walkCards(e Entity, fn func(*CardEntity)) {
	switch e := e.(type) {
	case *CardEntity:
		fn(e)
	case *ContainerEntity:
		for _, child := range e.Children {
			walkCards(child, fn)
		}
	}
}

// ToggleCards opens a message's cards, or closes them if one is open; false if it has none that hide anything.
func ToggleCards(root Entity) bool {
	var cards []*CardEntity
	open := false
	walkCards(root, func(card *CardEntity) {
		if card.more || card.Open {
			cards = append(cards, card)
			open = open || card.Open
		}
	})
	for _, card := range cards {
		card.Open = !open
	}
	return len(cards) > 0
}

// CardURL is where the message's first card with a link points, or "".
func CardURL(root Entity) (url string) {
	walkCards(root, func(card *CardEntity) {
		if url == "" {
			url = card.URL
		}
	})
	return url
}

// unsupported is the Slack bridge's note for buttons and icons; in a card it says nothing useful.
const unsupported = "Slack message contains unsupported elements."

// slackLink is a link the Slack bridge left as Slack writes it: <https://…|text>.
var slackLink = regexp.MustCompile(`<(https?://[^|>\s]+)\|([^>]*)>`)

// fixSlackLinks makes real links of the ones the bridge left as text, and unescapes addresses it escaped twice.
func fixSlackLinks(node *html.Node) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.TextNode {
			splitSlackLinks(node, child)
		} else {
			for i, attr := range child.Attr {
				if attr.Key == "href" {
					child.Attr[i].Val = strings.ReplaceAll(attr.Val, "&amp;", "&")
				}
			}
			if child.Data != "a" && child.Data != "pre" {
				fixSlackLinks(child)
			}
		}
		child = next
	}
}

func splitSlackLinks(parent, node *html.Node) {
	text := node.Data
	found := slackLink.FindAllStringSubmatchIndex(text, -1)
	if len(found) == 0 {
		return
	}
	addText := func(to *html.Node, before *html.Node, s string) {
		if s != "" {
			to.InsertBefore(&html.Node{Type: html.TextNode, Data: s}, before)
		}
	}
	end := 0
	for _, m := range found {
		addText(parent, node, text[end:m[0]])
		link := &html.Node{Type: html.ElementNode, Data: "a", Attr: []html.Attribute{{Key: "href", Val: text[m[2]:m[3]]}}}
		addText(link, nil, strings.TrimSpace(text[m[4]:m[5]]))
		parent.InsertBefore(link, node)
		end = m[1]
	}
	addText(parent, node, text[end:])
	parent.RemoveChild(node)
}

func isElement(node *html.Node, tags ...string) bool {
	return node != nil && node.Type == html.ElementNode && slices.Contains(tags, node.Data)
}

// find returns the first element with one of the tags inside node.
func find(node *html.Node, tags ...string) *html.Node {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if isElement(child, tags...) {
			return child
		}
		if found := find(child, tags...); found != nil {
			return found
		}
	}
	return nil
}

func attr(node *html.Node, key string) string {
	if node != nil {
		for _, a := range node.Attr {
			if a.Key == key {
				return a.Val
			}
		}
	}
	return ""
}

func webLink(node *html.Node) string {
	href := strings.TrimSpace(attr(node, "href"))
	if strings.HasPrefix(href, "https://matrix.to/") || !strings.HasPrefix(href, "https://") && !strings.HasPrefix(href, "http://") {
		return ""
	}
	return href
}

// nodeText is the text in node on one line.
func nodeText(node *html.Node) string {
	var buf strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
			return
		}
		block := isElement(n, "br") || slices.Contains(BlockTags, n.Data)
		if block {
			buf.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if block {
			buf.WriteByte(' ')
		}
	}
	walk(node)
	return strings.Join(strings.Fields(buf.String()), " ")
}

// cardAt returns the quotes that make up the app card starting at node, or nil when a person wrote the quote. An app
// built from blocks sends one quote for each.
func cardAt(node *html.Node) []*html.Node {
	quotes := []*html.Node{node}
	for next := node.NextSibling; isElement(next, "blockquote") && !isElement(next.FirstChild, "b"); next = next.NextSibling {
		quotes = append(quotes, next)
	}
	if isElement(node.FirstChild, "b") {
		// A title with a link, maybe below an author; a message someone shared only has its author.
		for title := node.FirstChild; isElement(title, "b"); title = title.NextSibling.NextSibling {
			if webLink(find(title, "a")) != "" {
				return quotes
			}
			if !isElement(title.NextSibling, "br") {
				break
			}
		}
	} else if len(quotes) > 1 {
		return quotes
	}
	for _, quote := range quotes {
		if find(quote, "sup", "table") != nil {
			return quotes
		}
	}
	return nil
}

func (parser *htmlParser) cardToEntity(quotes []*html.Node) Entity {
	card := &CardEntity{BaseEntity: &BaseEntity{Tag: "card", Block: true}}
	full := &ContainerEntity{BaseEntity: &BaseEntity{Tag: "blockquote", Block: true}, Indent: quoteIndent}
	var body, details []string
	for i, quote := range quotes {
		dropUnsupported(quote)
		if quote.FirstChild == nil {
			continue
		}
		node := quote.FirstChild
		if i == 0 {
			// The author may come first, then the title; both are bold.
			for isElement(node, "b", "strong", "a") {
				link := node
				if node.Data != "a" {
					link = find(node, "a")
				}
				if card.Title != "" {
					details = append(details, card.Title)
				}
				card.Title, card.URL = strings.Trim(nodeText(node), "* "), webLink(link)
				isBold := node.Data == "b"
				node = node.NextSibling
				if !isBold || !isElement(node, "br") || !isElement(node.NextSibling, "b") {
					break
				}
				node = node.NextSibling
			}
		}
		for ; node != nil; node = node.NextSibling {
			switch {
			case isElement(node, "table"):
				details = append(details, tableDetails(node)...)
			case isElement(node, "sup"):
				if text := footerText(nodeText(node)); text != "" {
					details = append(details, text)
				}
			default:
				if text := nodeText(node); text != "" {
					body = append(body, text)
				}
				if isElement(node, "a", "ul", "ol", "pre") || find(node, "a", "ul", "ol", "pre") != nil {
					card.richBody = true
				}
			}
		}
		parser.inCard = true
		full.Children = append(full.Children, &ContainerEntity{
			BaseEntity: &BaseEntity{Tag: "div", Block: true},
			Children:   parser.nodeToEntities(quote.FirstChild),
		})
		parser.inCard = false
	}
	card.Body, card.Details, card.Full = strings.Join(body, " "), strings.Join(details, " · "), full
	return card
}

func dropUnsupported(node *html.Node) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if isElement(child, "i") && nodeText(child) == unsupported {
			node.RemoveChild(child)
		} else {
			dropUnsupported(child)
		}
		child = next
	}
}

// tableDetails are the values of a card's fields; a bare number keeps its name.
func tableDetails(table *html.Node) (details []string) {
	for cell := range table.Descendants() {
		if !isElement(cell, "td") {
			continue
		}
		name, value := fieldOf(cell)
		text := strings.TrimSpace(value)
		if text != "" && strings.IndexFunc(text, func(r rune) bool { return !unicode.IsDigit(r) }) == -1 {
			text = name + " " + text
		}
		if text != "" {
			details = append(details, text)
		}
	}
	return details
}

// fieldOf splits a card's field, "<strong>name</strong><br>value".
func fieldOf(cell *html.Node) (name, value string) {
	text := nodeText(cell)
	if isElement(cell.FirstChild, "strong") {
		name = nodeText(cell.FirstChild)
	}
	return name, strings.TrimPrefix(text, name)
}

// footerText is a card's footer without the time, which the message has too.
func footerText(text string) string {
	if i := strings.LastIndex(text, "|"); i != -1 {
		if _, err := time.Parse("Jan 02, 2006 15:04:05 MST", strings.TrimSpace(text[i+1:])); err == nil {
			text = text[:i]
		}
	}
	return strings.TrimSpace(text)
}

// cardPartToEntity draws a card's fields one to a line and its footer in small print; nil for anything else.
func (parser *htmlParser) cardPartToEntity(node *html.Node) Entity {
	entity := &ContainerEntity{BaseEntity: &BaseEntity{Tag: node.Data}}
	switch node.Data {
	case "td":
		entity.Block = true
		name := node.FirstChild
		if !isElement(name, "strong") {
			entity.Children = parser.nodeToEntities(name)
			return entity
		}
		value := name.NextSibling
		if isElement(value, "br") {
			value = value.NextSibling
		}
		entity.Children = append([]Entity{NewTextEntity(nodeText(name)+"  ").AdjustStyle(AdjustStyleTextColor(DimColor), AdjustStyleReasonNormal)},
			parser.nodeToEntities(value)...)
	case "sup":
		entity.Children = parser.nodeToEntities(node.FirstChild)
		if isElement(node.PrevSibling, "sup") {
			entity.Children = append([]Entity{NewTextEntity(" · ")}, entity.Children...)
		}
		entity.AdjustStyle(AdjustStyleTextColor(DimColor), AdjustStyleReasonNormal)
	case "tr", "tbody":
		entity.Block = true
		entity.Children = parser.nodeToEntities(node.FirstChild)
	default:
		return nil
	}
	return entity
}
