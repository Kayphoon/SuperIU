package main

import (
	"embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var iconFS embed.FS

func mustSVG(name string) *ui.SVG {
	b, err := iconFS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("missing icon " + name + ": " + err.Error())
	}
	return ui.MustParseSVG(b)
}

var (
	icoEllipsis     = mustSVG("ellipsis")
	icoChevronLeft  = mustSVG("chevron-left")
	icoChevronRight = mustSVG("chevron-right")
	icoPlus         = mustSVG("plus")
	icoSearch       = mustSVG("search")
	icoFilter       = mustSVG("list-filter")
	icoPanelLeft    = mustSVG("panel-left")
	icoPanelRight   = mustSVG("panel-right")
	icoTerminal     = mustSVG("terminal")
	icoMessage      = mustSVG("message-square")
	icoSwitch       = mustSVG("arrow-left-right")
	icoSettings     = mustSVG("settings")
	icoArrowUp      = mustSVG("arrow-up")
	icoSquare       = mustSVG("square")
	icoCircleStop   = mustSVG("circle-stop")
	icoClose        = mustSVG("x")
	icoImage        = mustSVG("image")
	icoFileText     = mustSVG("file-text")
	icoExternalLink = mustSVG("external-link")
)

func glyph(svg *ui.SVG) ui.Element {
	return ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
}

func iconBtn(svg *ui.SVG, label, tip string, onClick func()) ui.Element {
	return iconBtnBody(label, tip, onClick, func() { glyph(svg) })
}

func iconBtnBody(label, tip string, onClick func(), body func()) ui.Element {
	b := ui.Button("").Label(label).Tooltip(tip).Style(
		quiet,
		motion(hoverTransition),
		s.Width(iconBtnSize), s.Height(iconBtnSize),
		s.Padding(0), s.Align(s.Center), s.Justify(s.Center),
		s.NoShrink(true),
		s.TextColor(colorMuted),
		s.Hover(s.Background(colorHoverOverlay), s.TextColor(colorText)),
		s.Pressed(s.Background(colorPressOverlay), s.TextColor(colorText)),
	).Children(body)
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

// statusColor returns the semantic role color for a task or thread state.
func statusColor(kind string) s.Color {
	switch kind {
	case "needs", "needs_you":
		return colorWarn
	case "doing", "working", "starting":
		return colorAccent
	case "review", "done":
		return colorOk
	case "stopped", "error", "ended":
		return colorBad
	default:
		return colorMuted
	}
}

// statusShape draws a 16x16 status indicator without dashed rings:
// todo: hollow circle; doing: quarter sector; needs: diamond;
// review: solid dot; stopped/error/archived: square; done: checkmark.
func statusShape(kind string) ui.Element {
	col := statusColor(kind)
	return ui.Box().Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := min(r.W, r.H) * 0.38
		switch kind {
		case "todo":
			box := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			p.Border(box, col, 1.5, radFull)
		case "doing", "working", "starting":
			box := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			p.Border(box, col, 1.5, radFull)
			// Filled top-right quarter sector approximated with a cubic arc.
			const k = 0.55228475
			ir := rad - 0.5
			var path ui.Path
			path.MoveTo(cx, cy).
				LineTo(cx, cy-ir).
				CubeTo(cx+ir*k, cy-ir, cx+ir, cy-ir*k, cx+ir, cy).
				Close()
			p.FillPath(&path, col)
		case "needs", "needs_you":
			d := rad * 1.05
			var path ui.Path
			path.MoveTo(cx, cy-d).
				LineTo(cx+d, cy).
				LineTo(cx, cy+d).
				LineTo(cx-d, cy).
				Close()
			p.FillPath(&path, col)
		case "review":
			dr := rad * 0.75
			p.Fill(ui.Rect{X: cx - dr, Y: cy - dr, W: dr * 2, H: dr * 2}, col, radFull)
		case "stopped", "error", "ended", "archived":
			sr := rad * 0.8
			p.Fill(ui.Rect{X: cx - sr, Y: cy - sr, W: sr * 2, H: sr * 2}, col, 2)
		case "done":
			var path ui.Path
			path.MoveTo(cx-rad*0.75, cy+rad*0.05).
				LineTo(cx-rad*0.18, cy+rad*0.62).
				LineTo(cx+rad*0.82, cy-rad*0.55)
			p.StrokePath(&path, 1.8, col)
		default:
			box := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
			p.Border(box, col, 1.5, radFull)
		}
	})
}

func urgentDot() ui.Element {
	return ui.Box().Style(
		s.Width(dotSize), s.Height(dotSize),
		s.Radius(radFull),
		s.Background(colorWarn),
		s.NoShrink(true),
	)
}
