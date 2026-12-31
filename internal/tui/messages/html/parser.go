// gomuks - A terminal Matrix client written in Go.
// Copyright (C) 2020 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package html

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/gdamore/tcell/v2"
	"github.com/lucasb-eyer/go-colorful"
	"golang.org/x/net/html"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
	"mvdan.cc/xurls/v2"

	"github.com/whyyor/tuimessenger/internal/hicli/database"
	"github.com/whyyor/tuimessenger/internal/rpc/store"
	"github.com/whyyor/tuimessenger/internal/tui/config"
	"github.com/whyyor/tuimessenger/internal/tui/widget"
)

type htmlParser struct {
	prefs *config.UserPreferences
	room  *store.RoomStore
	evt   *database.Event

	preserveWhitespace bool
	linkIDCounter      int
	inCard             bool
}

func AdjustStyleBold(style tcell.Style) tcell.Style {
	return style.Bold(true)
}

func AdjustStyleItalic(style tcell.Style) tcell.Style {
	return style.Italic(true)
}

func AdjustStyleUnderline(style tcell.Style) tcell.Style {
	return style.Underline(true)
}

func AdjustStyleStrikethrough(style tcell.Style) tcell.Style {
	return style.StrikeThrough(true)
}

func AdjustStyleTextColor(color tcell.Color) AdjustStyleFunc {
	return func(style tcell.Style) tcell.Style {
		return style.Foreground(color)
	}
}

func AdjustStyleBackgroundColor(color tcell.Color) AdjustStyleFunc {
	return func(style tcell.Style) tcell.Style {
		return style.Background(color)
	}
}

func AdjustStyleLink(url, id string) AdjustStyleFunc {
	return func(style tcell.Style) tcell.Style {
		return style.Url(url).UrlId(id)
	}
}

func (parser *htmlParser) maybeGetAttribute(node *html.Node, attribute string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Key == attribute {
			return attr.Val, true
		}
	}
	return "", false
}

func (parser *htmlParser) getAttribute(node *html.Node, attribute string) string {
	val, _ := parser.maybeGetAttribute(node, attribute)
	return val
}

func (parser *htmlParser) hasAttribute(node *html.Node, attribute string) bool {
	_, ok := parser.maybeGetAttribute(node, attribute)
	return ok
}

func (parser *htmlParser) listToEntity(node *html.Node) Entity {
	children := parser.nodeToEntities(node.FirstChild)
	ordered := node.Data == "ol"
	start := 1
	if ordered {
		if startRaw := parser.getAttribute(node, "start"); len(startRaw) > 0 {
			var err error
			start, err = strconv.Atoi(startRaw)
			if err != nil {
				start = 1
			}
		}
	}
	listItems := children[:0]
	for _, child := range children {
		if child.GetTag() == "li" {
			listItems = append(listItems, child)
		}
	}
	return NewListEntity(ordered, start, listItems)
}

func (parser *htmlParser) basicFormatToEntity(node *html.Node) Entity {
	entity := &ContainerEntity{
		BaseEntity: &BaseEntity{
			Tag: node.Data,
		},
		Children: parser.nodeToEntities(node.FirstChild),
	}
	switch node.Data {
	case "b", "strong":
		entity.AdjustStyle(AdjustStyleBold, AdjustStyleReasonNormal)
	case "i", "em":
		entity.AdjustStyle(AdjustStyleItalic, AdjustStyleReasonNormal)
	case "s", "del", "strike":
		entity.AdjustStyle(AdjustStyleStrikethrough, AdjustStyleReasonNormal)
	case "u", "ins":
		entity.AdjustStyle(AdjustStyleUnderline, AdjustStyleReasonNormal)
	case "code":
		bgColor := CodeBackground
		fgColor := InlineCodeText
		entity.AdjustStyle(AdjustStyleBackgroundColor(bgColor), AdjustStyleReasonNormal)
		entity.AdjustStyle(AdjustStyleTextColor(fgColor), AdjustStyleReasonNormal)
	case "font", "span":
		fgColor, ok := parser.parseColor(node, "data-mx-color", "color")
		if ok {
			entity.AdjustStyle(AdjustStyleTextColor(fgColor), AdjustStyleReasonNormal)
		}
		bgColor, ok := parser.parseColor(node, "data-mx-bg-color", "background-color")
		if ok {
			entity.AdjustStyle(AdjustStyleBackgroundColor(bgColor), AdjustStyleReasonNormal)
		}
		spoilerReason, isSpoiler := parser.maybeGetAttribute(node, "data-mx-spoiler")
		if isSpoiler {
			return NewSpoilerEntity(entity, spoilerReason)
		}
	}
	return entity
}

func (parser *htmlParser) parseColor(node *html.Node, mainName, altName string) (color tcell.Color, ok bool) {
	hex := parser.getAttribute(node, mainName)
	if len(hex) == 0 {
		hex = parser.getAttribute(node, altName)
		if len(hex) == 0 {
			return
		}
	}

	cful, err := colorful.Hex(hex)
	if err != nil {
		color2, found := colorMap[strings.ToLower(hex)]
		if !found {
			return
		}
		cful, _ = colorful.MakeColor(color2)
	}

	r, g, b := cful.RGB255()
	return tcell.NewRGBColor(int32(r), int32(g), int32(b)), true
}

func (parser *htmlParser) headerToEntity(node *html.Node) Entity {
	return (&ContainerEntity{
		BaseEntity: &BaseEntity{
			Tag: node.Data,
		},
		Children: append(
			[]Entity{NewTextEntity(strings.Repeat("#", int(node.Data[1]-'0')) + " ")},
			parser.nodeToEntities(node.FirstChild)...,
		),
	}).AdjustStyle(AdjustStyleBold, AdjustStyleReasonNormal)
}

func (parser *htmlParser) blockquoteToEntity(node *html.Node) Entity {
	return NewBlockquoteEntity(parser.nodeToEntities(node.FirstChild))
}

func (parser *htmlParser) linkToEntity(node *html.Node) Entity {
	href := parser.getAttribute(node, "href")

	entity := &ContainerEntity{
		BaseEntity: &BaseEntity{
			Tag: "a",
		},
		Children: parser.nodeToEntities(node.FirstChild),
	}

	if len(href) == 0 {
		return entity
	}

	matrixURI, _ := id.ParseMatrixURIOrMatrixToURL(href)
	if matrixURI != nil && (matrixURI.Sigil1 == '@' || matrixURI.Sigil1 == '#') && matrixURI.Sigil2 == 0 {
		text := NewTextEntity(matrixURI.PrimaryIdentifier())
		if matrixURI.Sigil1 == '@' {
			userID := matrixURI.UserID()
			// The member list's name, else the name the sender's client put
			// in the link (bridges do), else the raw ID.
			if member := parser.room.GetMember(userID); member != nil && member.Displayname != "" {
				text.Text = member.Displayname
			} else if linkText := strings.TrimSpace(entity.PlainText()); linkText != "" && linkText != href {
				text.Text = linkText
			}
			// Their colour, as on their bubble's name and bar.
			text.Style = text.Style.Foreground(widget.GetHashColor(userID))
			if userID == parser.room.OwnUserID() {
				// You: bold Monokai yellow. The rest of a message mentioning
				// you keeps its normal colour.
				text.Style = text.Style.Foreground(tcell.NewHexColor(0xf9cc6c)).Bold(true)
			}
			entity.Children = []Entity{text}
		} else if matrixURI.Sigil1 == '#' {
			entity.Children = []Entity{text}
		}
	} else if matrixURI == nil {
		if entity.IsEmpty() {
			entity.Children = []Entity{NewTextEntity(href)}
		}
		if parser.prefs.ShowLinkAddresses && strings.TrimSpace(entity.PlainText()) != href {
			entity.Children = append(entity.Children, NewTextEntity(fmt.Sprintf(" (%s)", href)))
		}
		entity.AdjustStyle(AdjustStyleTextColor(LinkColor), AdjustStyleReasonNormal)
		link := &LinkEntity{ContainerEntity: entity, URL: href, hideAddress: parser.hasAttribute(node, "data-mautrix-exclude-plaintext")}
		if !parser.prefs.EnableInlineURLs() {
			return link
		}
		linkID := fmt.Sprintf("%s-%d", parser.evt.ID, parser.linkIDCounter)
		parser.linkIDCounter++
		return link.AdjustStyle(AdjustStyleLink(href, linkID), AdjustStyleReasonNormal)
	}
	return entity
}

func (parser *htmlParser) imageToEntity(node *html.Node) Entity {
	alt := parser.getAttribute(node, "alt")
	if len(alt) == 0 {
		alt = parser.getAttribute(node, "title")
		if len(alt) == 0 {
			alt = "[inline image]"
		}
	}
	entity := &TextEntity{
		BaseEntity: &BaseEntity{
			Tag: "img",
		},
		Text: alt,
	}
	// TODO add click action and underline on hover for inline images
	return entity
}

func colourToColor(colour chroma.Colour) tcell.Color {
	if !colour.IsSet() {
		return tcell.ColorDefault
	}
	return tcell.NewRGBColor(int32(colour.Red()), int32(colour.Green()), int32(colour.Blue()))
}

func styleEntryToStyle(se chroma.StyleEntry) tcell.Style {
	return tcell.StyleDefault.
		Bold(se.Bold == chroma.Yes).
		Italic(se.Italic == chroma.Yes).
		Underline(se.Underline == chroma.Yes).
		Foreground(colourToColor(se.Colour)).
		Background(colourToColor(se.Background))
}

// Code blocks use Monokai with its colours swapped for the Monokai Pro
// shades in the terminal's palette (Ghostty, Monokai Remastered).
var (
	CodeBackground = tcell.NewHexColor(0x1a1a22)
	InlineCodeText = tcell.NewHexColor(0xf38d70)
	monokaiPro     = map[int32]tcell.Color{
		0xf92672: tcell.NewHexColor(0xfd6883), // keywords, operators, tags
		0xa6e22e: tcell.NewHexColor(0xadda78), // functions, attributes
		0xe6db74: tcell.NewHexColor(0xf9cc6c), // strings
		0xae81ff: tcell.NewHexColor(0xa8a9eb), // numbers, constants
		0x66d9ef: tcell.NewHexColor(0x85dacc), // types, builtins
		0xfd971f: tcell.NewHexColor(0xf38d70), // parameters
		0x75715e: tcell.NewHexColor(0x72696a), // comments
		0xf8f8f2: tcell.NewHexColor(0xdedede), // plain text
	}
)

// codeStyle maps a Monokai entry onto the palette, on the code background.
func codeStyle(se chroma.StyleEntry) tcell.Style {
	st := styleEntryToStyle(se)
	fg, _, _ := st.Decompose()
	if pro, ok := monokaiPro[fg.Hex()]; ok {
		st = st.Foreground(pro)
	} else if fg == tcell.ColorDefault {
		st = st.Foreground(monokaiPro[0xf8f8f2])
	}
	return st.Background(CodeBackground)
}

func tokenToTextEntity(style *chroma.Style, token *chroma.Token) *TextEntity {
	return &TextEntity{
		BaseEntity: &BaseEntity{
			Tag:           token.Type.String(),
			Style:         codeStyle(style.Get(token.Type)),
			DefaultHeight: 1,
		},
		Text: token.Value,
	}
}

func (parser *htmlParser) syntaxHighlight(text, language string) Entity {
	lexer := lexers.Get(strings.ToLower(language))
	if lexer == nil {
		lexer = lexers.Get("plaintext")
	}
	iter, err := lexer.Tokenise(nil, text)
	if err != nil {
		return nil
	}
	style := styles.Get("monokai")

	tokens := iter.Tokens()

	var children []Entity
	for _, token := range tokens {
		lines := strings.SplitAfter(token.Value, "\n")
		for _, line := range lines {
			line_len := len(line)
			if line_len == 0 {
				continue
			}
			t := token.Clone()

			if line[line_len-1:] == "\n" {
				t.Value = line[:line_len-1]
				children = append(children, tokenToTextEntity(style, &t), NewBreakEntity())
			} else {
				t.Value = line
				children = append(children, tokenToTextEntity(style, &t))
			}
		}
	}

	return NewCodeBlockEntity(children, codeStyle(style.Get(chroma.Background)))
}

func (parser *htmlParser) codeblockToEntity(node *html.Node) Entity {
	lang := "plaintext"
	// TODO allow disabling syntax highlighting
	if node.FirstChild != nil && node.FirstChild.Type == html.ElementNode && node.FirstChild.Data == "code" {
		node = node.FirstChild
		attr := parser.getAttribute(node, "class")
		for _, class := range strings.Split(attr, " ") {
			if strings.HasPrefix(class, "language-") {
				lang = class[len("language-"):]
				break
			}
		}
	}
	parser.preserveWhitespace = true
	text := (&ContainerEntity{
		Children: parser.nodeToEntities(node.FirstChild),
	}).PlainText()
	parser.preserveWhitespace = false
	return parser.syntaxHighlight(text, lang)
}

func (parser *htmlParser) tagNodeToEntity(node *html.Node) Entity {
	if parser.inCard {
		if part := parser.cardPartToEntity(node); part != nil {
			return part
		}
	}
	switch node.Data {
	case "blockquote":
		return parser.blockquoteToEntity(node)
	case "ol", "ul":
		return parser.listToEntity(node)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return parser.headerToEntity(node)
	case "br":
		return NewBreakEntity()
	case "b", "strong", "i", "em", "s", "strike", "del", "u", "ins", "font", "span", "code":
		return parser.basicFormatToEntity(node)
	case "a":
		return parser.linkToEntity(node)
	case "img":
		return parser.imageToEntity(node)
	case "pre":
		return parser.codeblockToEntity(node)
	case "hr":
		return NewHorizontalLineEntity()
	case "mx-reply":
		return nil
	default:
		return &ContainerEntity{
			BaseEntity: &BaseEntity{
				Tag:   node.Data,
				Block: parser.isBlockTag(node.Data),
			},
			Children: parser.nodeToEntities(node.FirstChild),
		}
	}
}

var spaces = regexp.MustCompile(`\s+`)

// textToHTMLEntity converts a plain text string into an HTML Entity while preserving newlines.
func textToHTMLEntity(text string) Entity {
	if !strings.Contains(text, "\n") {
		return NewTextEntity(text)
	}
	return &ContainerEntity{
		BaseEntity: &BaseEntity{Tag: "span"},
		Children:   textToHTMLEntities(text),
	}
}

func textToHTMLEntities(text string) []Entity {
	lines := strings.SplitAfter(text, "\n")
	entities := make([]Entity, 0, len(lines))
	for _, line := range lines {
		line_len := len(line)
		if line_len == 0 {
			continue
		}
		if line == "\n" {
			entities = append(entities, NewBreakEntity())
		} else if line[line_len-1:] == "\n" {
			entities = append(entities, NewTextEntity(line[:line_len-1]), NewBreakEntity())
		} else {
			entities = append(entities, NewTextEntity(line))
		}
	}
	return entities
}

func TextToEntity(text string, eventID id.EventID, linkify bool) Entity {
	if len(text) == 0 {
		return nil
	}
	if !linkify {
		return textToHTMLEntity(text)
	}
	indices := xurls.Strict().FindAllStringIndex(text, -1)
	if len(indices) == 0 {
		return textToHTMLEntity(text)
	}
	ent := &ContainerEntity{
		BaseEntity: &BaseEntity{Tag: "span"},
	}
	var lastEnd int
	for i, item := range indices {
		start, end := item[0], item[1]
		if start > lastEnd {
			ent.Children = append(ent.Children, textToHTMLEntities(text[lastEnd:start])...)
		}
		link := text[start:end]
		linkID := fmt.Sprintf("%s-%d", eventID, i)
		ent.Children = append(ent.Children, NewTextEntity(link).AdjustStyle(AdjustStyleLink(link, linkID), AdjustStyleReasonNormal))
		lastEnd = end
	}
	if lastEnd < len(text) {
		ent.Children = append(ent.Children, textToHTMLEntities(text[lastEnd:])...)
	}
	return ent
}

func (parser *htmlParser) singleNodeToEntity(node *html.Node) Entity {
	switch node.Type {
	case html.TextNode:
		if !parser.preserveWhitespace {
			// Ignore leading and trailing whitespace, but treat internal ones as newlines
			node.Data = strings.Trim(node.Data, "\n")
			node.Data = strings.ReplaceAll(node.Data, "\n", " ")
			node.Data = spaces.ReplaceAllLiteralString(node.Data, " ")
		}
		return TextToEntity(node.Data, parser.evt.ID, parser.prefs.EnableInlineURLs())
	case html.ElementNode:
		parsed := parser.tagNodeToEntity(node)
		if parsed != nil && !parsed.IsBlock() && parsed.IsEmpty() {
			return nil
		}
		return parsed
	case html.DocumentNode:
		if node.FirstChild.Data == "html" && node.FirstChild.NextSibling == nil {
			return parser.singleNodeToEntity(node.FirstChild)
		}
		return &ContainerEntity{
			BaseEntity: &BaseEntity{
				Tag:   "html",
				Block: true,
			},
			Children: parser.nodeToEntities(node.FirstChild),
		}
	default:
		return nil
	}
}

func (parser *htmlParser) nodeToEntities(node *html.Node) (entities []Entity) {
	for ; node != nil; node = node.NextSibling {
		if parser.fromSlack() && !parser.inCard && isElement(node, "blockquote") {
			if quotes := cardAt(node); quotes != nil {
				entities = append(entities, parser.cardToEntity(quotes))
				node = quotes[len(quotes)-1]
				continue
			}
		}
		if entity := parser.singleNodeToEntity(node); entity != nil {
			entities = append(entities, entity)
		}
	}
	return
}

// fromSlack says the message came through the Slack bridge from someone else, apps included.
func (parser *htmlParser) fromSlack() bool {
	return strings.HasPrefix(string(parser.evt.Sender), "@slack_")
}

var BlockTags = []string{"p", "h1", "h2", "h3", "h4", "h5", "h6", "ol", "ul", "li", "pre", "blockquote", "div", "hr", "table"}

func (parser *htmlParser) isBlockTag(tag string) bool {
	for _, blockTag := range BlockTags {
		if tag == blockTag {
			return true
		}
	}
	return false
}

func (parser *htmlParser) Parse(htmlData string) Entity {
	node, _ := html.Parse(strings.NewReader(htmlData))
	if parser.fromSlack() {
		fixSlackLinks(node)
	}
	bodyNode := node.FirstChild.FirstChild
	for bodyNode != nil && (bodyNode.Type != html.ElementNode || bodyNode.Data != "body") {
		bodyNode = bodyNode.NextSibling
	}
	if bodyNode != nil {
		return parser.singleNodeToEntity(bodyNode)
	}

	return parser.singleNodeToEntity(node)
}

const TabLength = 4

// Parse parses a HTML-formatted Matrix event into a UIMessage.
func Parse(prefs *config.UserPreferences, room *store.RoomStore, content *event.MessageEventContent, evt *database.Event, senderDisplayname string) Entity {
	htmlData := content.FormattedBody

	if content.Format != event.FormatHTML {
		htmlData = event.TextToHTML(content.Body)
	}
	htmlData = strings.ReplaceAll(htmlData, "\t", strings.Repeat(" ", TabLength))

	parser := htmlParser{room: room, prefs: prefs, evt: evt}
	root := parser.Parse(htmlData)
	if root == nil {
		return nil
	}
	beRoot, ok := root.(*ContainerEntity)
	if ok {
		beRoot.Block = false
		if len(beRoot.Children) > 0 {
			beChild, ok := beRoot.Children[0].(*ContainerEntity)
			if ok && beChild.Tag == "p" {
				// Hacky fix for m.emote
				beChild.Block = false
			}
		}
	}

	if content.MsgType == event.MsgEmote {
		root = &ContainerEntity{
			BaseEntity: &BaseEntity{
				Tag: "emote",
			},
			Children: []Entity{
				NewTextEntity("* "),
				NewTextEntity(senderDisplayname).AdjustStyle(AdjustStyleTextColor(widget.GetHashColor(evt.Sender)), AdjustStyleReasonNormal),
				NewTextEntity(" "),
				root,
			},
		}
	}

	return root
}
