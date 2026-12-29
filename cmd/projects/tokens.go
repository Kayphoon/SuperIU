package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// Spacing scale.
const (
	sp2  float32 = 2
	sp4  float32 = 4
	sp6  float32 = 6
	sp8  float32 = 8
	sp10 float32 = 10
	sp12 float32 = 12
	sp16 float32 = 16
	sp20 float32 = 20
	sp24 float32 = 24
	sp28 float32 = 28
	sp36 float32 = 36
)

// Corners: controls, cards, and what is round.
const (
	rad8    float32 = 8
	rad12   float32 = 12
	radFull float32 = 999

	hair float32 = .5 // every line in the app
)

// Layout dimensions and responsive breakpoints.
const (
	sidebarW     float32 = 272
	taskPaneW    float32 = 488 // the sheet and the room around it
	taskPaneMinW float32 = 400
	taskPaneMaxW float32 = 640
	chatMinW     float32 = 400
	chatMaxW     float32 = 712 // the column with its side room
	bubbleMaxW   float32 = 500
	topBarH      float32 = 52
	iconSize     float32 = 16
	markSize     float32 = 15
	iconBtnSize  float32 = 28
	btnH         float32 = 34
	previewH     float32 = 196
	focusRingW   float32 = 2

	wideAt   float32 = 1180
	mediumAt float32 = 820

	// Window defaults and limits.
	mainWinW        = 1360
	mainWinH        = 860
	mainWinMinW     = 740
	mainWinMinH     = 550
	taskListWinW    = 460
	taskListWinH    = 780
	taskListWinMinW = 380
	taskListWinMinH = 480
	taskWinW        = 560
	taskWinH        = 780
	taskWinMinW     = 420
	taskWinMinH     = 480

	// Form and auxiliary container dimensions.
	formMaxW         float32 = 640
	fieldH           float32 = 40
	fieldAreaH       float32 = 120
	fieldNotesH      float32 = 180
	modelFieldW      float32 = 170
	popoverW         float32 = 280
	settingsPopoverW float32 = 240
	summaryCardW     float32 = 380
	summaryCardMaxH  float32 = 360
	runningPopW      float32 = 340
	runningPopMaxH   float32 = 280
	detailScrollMaxH float32 = 160
	dirScrollMaxH    float32 = 180
	switchTermH      float32 = 260
	estChatRowH      float32 = 60
	estTaskRowH      float32 = 35
	estCodeLineH     float32 = 21
	composerMaxLines         = 8
)

const (
	monoFont = "SF Mono, Menlo, monospace"

	readSize, readLine float32 = 15, 26
)

// uiFont is the family of the whole app, the system's when empty.
var uiFont = ""

// Timing tokens.
const (
	motionDrawer    = 160 * time.Millisecond
	motionHover     = 80 * time.Millisecond
	hoverCloseDelay = 180 * time.Millisecond
	answeredFor     = 15 * time.Second
	timeGap         = 15 * time.Minute
)

func lightDark(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }

// Colors by role, light and dark. Every surface, line and word is one violet.
// Yellow marks only what waits for the user, blue only what can be looked at,
// and rose only what went wrong or was taken out.
var (
	colorBg    = lightDark("#FDFCFE", "#16131A")
	colorSide  = lightDark("#F6F3FB", "#1D1922")
	colorSheet = lightDark("#FFFFFF", "#1F1B24")
	colorWash  = lightDark("#F3EEF9", "#27222D") // own words, code
	colorPick  = lightDark("#E9E1F5", "#352E3F") // what is open or chosen
	colorHover = lightDark("#0000000B", "#FFFFFF12")
	colorLine  = lightDark("#E0DBE7", "#38323F")
	colorRule  = lightDark("#C8C0D4", "#544B5F") // around fields and sheets
	colorScrim = s.LightDark(s.RGBA(44, 33, 56, .22), s.RGBA(0, 0, 0, .48))

	colorInk   = lightDark("#2C2138", "#F0EDF5")
	colorBody  = lightDark("#3F364B", "#DAD5E0")
	colorSoft  = lightDark("#62596E", "#AEA7B8")
	colorFaint = lightDark("#71697C", "#90889B")

	colorMain     = lightDark("#725592", "#CFB8EC")
	colorMainFill = lightDark("#5D407B", "#CFB8EC")
	colorOnMain   = lightDark("#FFFFFF", "#251932")

	colorCall     = lightDark("#46335A", "#ECE9A2") // the words "needs you"
	colorCallFill = lightDark("#EBE468", "#EBE468") // its mark
	colorOnCall   = lightDark("#2C203A", "#2C203A")
	colorCallTint = lightDark("#F2ECFA", "#2B2433") // the card behind a question

	colorReady     = lightDark("#1D7390", "#8FCFE9")
	colorReadyFill = lightDark("#2193B9", "#86D0EE")

	colorBad     = lightDark("#AB2B51", "#F8A1B1")
	colorBadTint = lightDark("#FFEDF0", "#351E28")

	// A removed line differs from an added one by hue, by the strip that holds
	// its sign, and by its fainter words.
	colorAdd     = lightDark("#DEF3FD", "#15323F")
	colorAddMark = lightDark("#BBE6FA", "#14485E")
	colorOnAdd   = lightDark("#17607A", "#8FCFE9")
	colorDel     = lightDark("#FEDEE4", "#432131")
	colorDelMark = lightDark("#FFCDD7", "#5E2D44")
)

// text is one step of the type scale: size, line, weight.
func tx(size, line float32, w s.Weight, c s.Color) s.Attr {
	return s.Of(s.FontSize(size), s.FixedLineHeight(line), s.FontWeight(w), s.TextColor(c))
}

// Type scale. Only two weights, and nothing under 11.
var (
	typeTitle     = s.Of(tx(22, 30, s.Medium, colorInk), s.LetterSpacing(-.2))
	typeHeading   = tx(16, 24, s.Medium, colorInk)
	typeInput     = tx(readSize, 24, s.Regular, colorInk)
	typeBody      = tx(14, 23, s.Regular, colorBody)
	typeStrong    = tx(14, 22, s.Medium, colorInk)
	typeUI        = tx(13, 20, s.Regular, colorInk)
	typeUIStrong  = tx(13, 20, s.Medium, colorInk)
	typeCaption   = tx(12, 18, s.Regular, colorSoft)
	typeMicro     = tx(11, 16, s.Regular, colorFaint)
	typeMono      = s.Of(s.Font(monoFont), tx(12, 20, s.Regular, colorBody))
	typeMonoSmall = s.Of(s.Font(monoFont), tx(12, 18, s.Regular, colorSoft))
)

// Reusable style bundles built purely from tokens.
var (
	flex    = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
	tabular = s.FontFeatures("tnum")
	oneLine = s.Of(s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
	bare    = s.Of(s.BorderWidth(0), s.Background(s.Transparent), s.Padding(0), s.MinWidth(0), s.MinHeight(0))
	sheet   = s.Of(s.Background(colorSheet), s.Radius(rad12), s.BorderWidth(hair), s.BorderColor(colorRule))

	drawerTransition = &ui.Transition{Animation: ui.Animation{Duration: motionDrawer, Ease: ui.EaseOut}}
	hoverTransition  = &ui.Transition{Animation: ui.Animation{Duration: motionHover, Ease: ui.EaseOut}, Colors: true}
)

// motion returns an animation attribute that switches instantly when the
// system requests reduced motion.
func motion(tr *ui.Transition) s.Attr {
	return s.Dynamic(func() s.Attr {
		if ui.Current().Preferences().ReduceMotion {
			return s.Attr{}
		}
		return ui.Animate(tr)
	})
}

// codeColors keeps code quiet: words in ink, numbers and strings in violet,
// the rest dimmed.
func codeColors() *markdown.CodeColors {
	cc := &markdown.CodeColors{Text: colorInk}
	for _, k := range []syntax.TokenKind{syntax.TokenNumber, syntax.TokenString, syntax.TokenConstant, syntax.TokenEscape, syntax.TokenRegexp} {
		cc.Tokens[k].Color = colorMain
	}
	for _, k := range []syntax.TokenKind{syntax.TokenComment, syntax.TokenPunctuation, syntax.TokenOperator} {
		cc.Tokens[k].Color = colorSoft
	}
	cc.Tokens[syntax.TokenInserted].Color = colorOnAdd
	cc.Tokens[syntax.TokenDeleted].Color = colorBad
	cc.Tokens[syntax.TokenInvalid].Color = colorBad
	return cc
}

func proseOf(size, line float32) markdown.Options {
	head := func(size, top float32) markdown.HeadingStyle {
		return markdown.HeadingStyle{Size: size, Weight: s.Medium, Color: colorInk, Top: top, Bottom: .4}
	}
	return markdown.Options{
		// Markdown never loads a picture that a reply names, because that
		// would tell its host what is being read.
		PreserveLineBreaks: true,
		Theme: &markdown.Theme{
			FontSize:            size,
			LineHeight:          line / size,
			CodeFont:            monoFont,
			CodeSize:            13 / size,
			CodeLineHeight:      21. / 13,
			InlineCodeSize:      .9,
			InlineCodePadding:   .25,
			BlockSpacing:        .7,
			Text:                colorBody,
			Muted:               colorSoft,
			Link:                colorMain,
			Strong:              colorInk,
			StrongWeight:        s.Medium,
			Headings:            [6]markdown.HeadingStyle{head(1.2, 1.1), head(1.12, 1.1), head(1, 1), head(1, .9), head(1, .9), head(1, .9)},
			Code:                colorInk,
			CodeBackground:      colorWash,
			CodeBlockBackground: colorWash,
			CodeBlockBorder:     s.Transparent,
			CodeBlockRadius:     rad12,
			CodeBlockPadding:    1.2,
			CodeColors:          codeColors(),
			Rule:                colorLine,
			QuoteBar:            colorRule,
			QuoteBarWidth:       2,
			QuoteText:           colorSoft,
			TableBorder:         colorLine,
			TableHeader:         s.Transparent,
			TableCellPadding:    [2]float32{.8, .5},
			Checkbox:            colorMainFill,
		},
	}
}

var (
	prose      = proseOf(readSize, readLine)
	proseSmall = proseOf(14, 24)
)

func theme(c *ui.Context) {
	light, dark := *ui.LightTheme(), *ui.DarkTheme()
	hex := func(l, d string) [2]s.Color { return [2]s.Color{s.Hex(l), s.Hex(d)} }
	for i, t := range []*ui.Theme{&light, &dark} {
		set := func(to *s.Color, c [2]s.Color) { *to = c[i] }
		set(&t.Background, hex("#FDFCFE", "#16131A"))
		set(&t.Surface, hex("#FFFFFF", "#1F1B24"))
		set(&t.SurfaceHover, hex("#F6F3FB", "#27222D"))
		set(&t.SurfacePressed, hex("#E9E1F5", "#352E3F"))
		set(&t.Border, hex("#C8C0D4", "#544B5F"))
		set(&t.BorderStrong, hex("#71697C", "#90889B"))
		set(&t.Text, hex("#2C2138", "#F0EDF5"))
		set(&t.TextMuted, hex("#62596E", "#AEA7B8"))
		set(&t.Accent, hex("#5D407B", "#CFB8EC"))
		set(&t.AccentText, hex("#FFFFFF", "#251932"))
		set(&t.AccentHover, hex("#6B4D8A", "#DCCBF3"))
		set(&t.AccentPressed, hex("#4E3369", "#BFA5E0"))
		set(&t.Warning, hex("#46335A", "#ECE9A2"))
		set(&t.Success, hex("#1D7390", "#8FCFE9"))
		set(&t.Danger, hex("#AB2B51", "#F8A1B1"))
		set(&t.Selection, hex("#DCCDF0", "#4A3D5C"))
		set(&t.Focus, hex("#8E6FB0", "#A98BCB"))
		set(&t.MenuHighlight, hex("#E9E1F5", "#352E3F"))
		t.MenuHighlightText = t.Text
		t.FontSize = 13
		t.Font = uiFont
		t.Radius = rad8
		t.FocusRingWidth = focusRingW
		t.FocusRingOffset = 1
	}
	c.SetThemes(&light, &dark)
}
