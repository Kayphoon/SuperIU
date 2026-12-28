package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Spacing scale (only 7 steps allowed).
const (
	sp4  float32 = 4
	sp8  float32 = 8
	sp12 float32 = 12
	sp16 float32 = 16
	sp20 float32 = 20
	sp24 float32 = 24
	sp32 float32 = 32
)

// Border radii (only 4 steps allowed).
const (
	rad8    float32 = 8
	rad12   float32 = 12
	rad16   float32 = 16
	radFull float32 = 999
)

// Layout dimensions and responsive breakpoints.
const (
	sidebarW         float32 = 240
	taskPaneDefaultW float32 = 420
	taskPaneMinW     float32 = 360
	taskPaneMaxW     float32 = 560
	chatMaxW         float32 = 840
	bubbleMaxW       float32 = 620
	topBarH          float32 = 52
	navRowH          float32 = 28
	navRowSubH       float32 = 40
	tabH             float32 = 24
	composerMinH     float32 = 40
	composerMaxH     float32 = 200
	iconSize         float32 = 16
	iconBtnSize      float32 = 28
	previewW         float32 = 160
	previewH         float32 = 90
	dotSize          float32 = 6
	focusRingW       float32 = 2

	wideAt   float32 = 1140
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
	formMaxW         float32 = 660
	fieldAreaH       float32 = 120
	fieldNotesH      float32 = 180
	modelFieldW      float32 = 170
	detailScrollMaxH float32 = 160
	dirScrollMaxH    float32 = 180
	switchTermH      float32 = 260
	estChatRowH      float32 = 60
	estTaskRowH      float32 = 72
	estCodeLineH     float32 = 20
	composerMaxLines         = 8
)

// Typography scale (5 levels; monospace is 1 pt smaller than its surrounding text).
const (
	fontHeading float32 = 15
	lhHeading   float32 = 20.0 / 15.0

	fontBody float32 = 14
	lhBody   float32 = 21.0 / 14.0

	fontUI float32 = 13
	lhUI   float32 = 20.0 / 13.0

	fontCaption float32 = 12
	lhCaption   float32 = 16.0 / 12.0

	fontMicro float32 = 11
	lhMicro   float32 = 16.0 / 11.0

	fontMonoBody    float32 = fontBody - 1
	fontMonoUI      float32 = fontUI - 1
	fontMonoCaption float32 = fontCaption - 1

	monoFont = "Menlo, monospace"
)

// Timing tokens.
const (
	motionDrawer = 160 * time.Millisecond
	motionHover  = 80 * time.Millisecond
	answeredFor  = 15 * time.Second
	timeGap      = 15 * time.Minute
)

// Color roles (light / dark). Components reference only these semantic roles.
var (
	colorBg         = s.LightDark(s.Hex("#F6F7F8"), s.Hex("#101314"))
	colorSidebar    = s.LightDark(s.Hex("#ECEEF0"), s.Hex("#1B1F21"))
	colorSurface    = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#171A1C"))
	colorRaised     = s.LightDark(s.Hex("#E9ECEE"), s.Hex("#262B2E"))
	colorBorder     = s.LightDark(s.Hex("#D8DDE1"), s.Hex("#343B3F"))
	colorText       = s.LightDark(s.Hex("#1C2226"), s.Hex("#E9EDEF"))
	colorMuted      = s.LightDark(s.Hex("#5B666E"), s.Hex("#9BA7AE"))
	colorAccent     = s.LightDark(s.Hex("#0F6E66"), s.Hex("#6CCABD"))
	colorAccentText = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#101314"))
	colorSelected   = s.LightDark(s.Hex("#D5EAE7"), s.Hex("#1D3B38"))
	colorWarn       = s.LightDark(s.Hex("#8F5600"), s.Hex("#E8B04B"))
	colorOk         = s.LightDark(s.Hex("#1F7A3D"), s.Hex("#6FCF8B"))
	colorBad        = s.LightDark(s.Hex("#B3261E"), s.Hex("#F28B82"))

	// Hover adds 6% text over base; press adds 12% text over base.
	colorHoverOverlay = colorText.Alpha(0.06)
	colorPressOverlay = colorText.Alpha(0.12)
	colorScrim        = s.LightDark(s.RGBA(0, 0, 0, 0.24), s.RGBA(0, 0, 0, 0.48))

	colorDiffAdd = colorOk.Alpha(0.14)
	colorDiffDel = colorBad.Alpha(0.14)
)

// Reusable style bundles built purely from tokens.
var (
	flex    = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
	tabular = s.FontFeatures("tnum")

	typeHeading     = s.Of(s.FontSize(fontHeading), s.LineHeight(lhHeading), s.FontWeight(s.Semibold), s.TextColor(colorText))
	typeBody        = s.Of(s.FontSize(fontBody), s.LineHeight(lhBody), s.TextColor(colorText))
	typeUI          = s.Of(s.FontSize(fontUI), s.LineHeight(lhUI), s.TextColor(colorText))
	typeUIStrong    = s.Of(s.FontSize(fontUI), s.LineHeight(lhUI), s.FontWeight(s.Semibold), s.TextColor(colorText))
	typeCaption     = s.Of(s.FontSize(fontCaption), s.LineHeight(lhCaption), s.TextColor(colorMuted))
	typeMicro       = s.Of(s.FontSize(fontMicro), s.LineHeight(lhMicro), s.TextColor(colorMuted))
	typeMonoBody    = s.Of(s.Font(monoFont), s.FontSize(fontMonoBody), s.LineHeight(lhUI))
	typeMonoUI      = s.Of(s.Font(monoFont), s.FontSize(fontMonoUI), s.LineHeight(lhCaption))
	typeMonoCaption = s.Of(s.Font(monoFont), s.FontSize(fontMonoCaption), s.LineHeight(lhMicro))

	drawerTransition = &ui.Transition{Animation: ui.Animation{Duration: motionDrawer, Ease: ui.EaseOut}}
	hoverTransition  = &ui.Transition{Animation: ui.Animation{Duration: motionHover, Ease: ui.EaseOut}, Colors: true}

	quiet = s.Of(
		s.BorderWidth(0),
		s.Background(s.Transparent),
		s.Radius(rad8),
		s.Hover(s.Background(colorHoverOverlay)),
		s.Pressed(s.Background(colorPressOverlay)),
	)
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

func hoverOn(base s.Color) s.Color { return colorHoverOverlay.Over(base) }
func pressOn(base s.Color) s.Color { return colorPressOverlay.Over(base) }

// Markdown never loads a picture that a reply names, because that would tell
// its host what is being read.
var prose = markdown.Options{
	PreserveLineBreaks: true,
	Theme: &markdown.Theme{
		FontSize:            fontBody,
		LineHeight:          lhBody,
		CodeFont:            monoFont,
		CodeSize:            fontMonoBody / fontBody,
		InlineCodeSize:      fontMonoBody / fontBody,
		Text:                colorText,
		Muted:               colorMuted,
		Link:                colorAccent,
		Strong:              colorText,
		StrongWeight:        s.Semibold,
		Code:                colorText,
		CodeBackground:      colorRaised,
		CodeBlockBackground: colorBg,
		CodeBlockBorder:     colorBorder,
		CodeBlockRadius:     rad8,
		Rule:                colorBorder,
		QuoteBar:            colorBorder,
		QuoteText:           colorMuted,
		TableBorder:         colorBorder,
		TableHeader:         colorSidebar,
		Checkbox:            colorAccent,
	},
}

func theme(c *ui.Context) {
	light, dark := *ui.LightTheme(), *ui.DarkTheme()

	light.Background = s.Hex("#F6F7F8")
	light.Surface = s.Hex("#FFFFFF")
	light.Border = s.Hex("#D8DDE1")
	light.Text = s.Hex("#1C2226")
	light.TextMuted = s.Hex("#5B666E")
	light.Accent = s.Hex("#0F6E66")
	light.AccentText = s.Hex("#FFFFFF")
	light.Warning = s.Hex("#8F5600")
	light.Success = s.Hex("#1F7A3D")
	light.Danger = s.Hex("#B3261E")
	light.Selection = s.Hex("#D5EAE7")

	dark.Background = s.Hex("#101314")
	dark.Surface = s.Hex("#171A1C")
	dark.Border = s.Hex("#343B3F")
	dark.Text = s.Hex("#E9EDEF")
	dark.TextMuted = s.Hex("#9BA7AE")
	dark.Accent = s.Hex("#6CCABD")
	dark.AccentText = s.Hex("#101314")
	dark.Warning = s.Hex("#E8B04B")
	dark.Success = s.Hex("#6FCF8B")
	dark.Danger = s.Hex("#F28B82")
	dark.Selection = s.Hex("#1D3B38")

	for _, t := range []*ui.Theme{&light, &dark} {
		t.FontSize = fontUI
		t.Radius = rad8
		t.Focus = t.Accent
		t.FocusRingWidth = focusRingW
		t.FocusRingOffset = 1
		t.SurfaceHover = t.Text.Alpha(0.06).Over(t.Surface)
		t.SurfacePressed = t.Text.Alpha(0.12).Over(t.Surface)
		t.AccentHover = t.Text.Alpha(0.06).Over(t.Accent)
		t.AccentPressed = t.Text.Alpha(0.12).Over(t.Accent)
		t.MenuHighlight = t.Selection
		t.MenuHighlightText = t.Text
	}
	c.SetThemes(&light, &dark)
}
