package main

import (
	"embed"

	"github.com/Kayphoon/SuperIU/internal/projects"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg icons/*.png
var iconFS embed.FS

func mustSVG(name string) *ui.SVG {
	b, err := iconFS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("missing icon " + name + ": " + err.Error())
	}
	return ui.MustParseSVG(b)
}

func mustBitmap(name string) *ui.Bitmap {
	b, err := iconFS.ReadFile("icons/" + name + ".png")
	if err != nil {
		panic("missing bitmap " + name + ": " + err.Error())
	}
	bm, err := ui.DecodeBitmapScaled(b, 128)
	if err != nil {
		panic("invalid bitmap " + name + ": " + err.Error())
	}
	return bm
}

var (
	icoArrowUp          = mustSVG("arrow-up")
	icoAgentAgy         = mustSVG("agent-agy")
	icoAgentClaude      = mustSVG("agent-claude")
	icoAgentClaudeColor = mustSVG("agent-claude-color")
	icoAgentCodex       = mustSVG("agent-codex")
	icoAgentCodexColor  = mustSVG("agent-codex-color")
	icoAgentPi          = mustSVG("agent-pi")
	icoAgentPiColor     = mustSVG("agent-pi-color")
	bmpAgentAgyColor    = mustBitmap("agent-agy-color")
	icoCheck            = mustSVG("check")
	icoChecklist        = mustSVG("checklist")
	icoChevronDown      = mustSVG("chevron-down")
	icoChevronLeft      = mustSVG("chevron-left")
	icoChevronRight     = mustSVG("chevron-right")
	icoClose            = mustSVG("x")
	icoCode             = mustSVG("file-code")
	icoDispatch         = mustSVG("corner-down-right")
	icoDots             = mustSVG("dots")
	icoEdit             = mustSVG("edit")
	icoExternalLink     = mustSVG("external-link")
	icoFileText         = mustSVG("file-text")
	icoFolder           = mustSVG("folder")
	icoImage            = mustSVG("photo")
	icoMessage          = mustSVG("message")
	icoMessageCircle    = mustSVG("message-circle")
	icoPin              = mustSVG("pin")
	icoPlus             = mustSVG("plus")
	icoSearch           = mustSVG("search")
	icoSelector         = mustSVG("selector")
	icoSettings         = mustSVG("settings")
	icoSidebar          = mustSVG("layout-sidebar")
	icoSidebarRight     = mustSVG("layout-sidebar-right")
	icoStop             = mustSVG("player-stop")
	icoTerminal         = mustSVG("terminal")
	icoWindow           = mustSVG("arrows-diagonal")
)

func hbox(attrs ...s.Attr) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Style(attrs...)
}

func vbox(attrs ...s.Attr) ui.Element { return ui.Column().Style(s.MinWidth(0)).Style(attrs...) }

func icon(svg *ui.SVG, size float32, c s.Color) ui.Element {
	return ui.Icon(svg).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(c))
}

func agentSVG(agent string) *ui.SVG {
	switch agent {
	case "claude":
		return icoAgentClaude
	case "codex":
		return icoAgentCodex
	case "agy", "agy-acp":
		return icoAgentAgy
	case "pi":
		return icoAgentPi
	}
	return icoTerminal
}

func (w *window) agentIcon(agent string, size float32, c s.Color) ui.Element {
	attrs := []s.Attr{s.Height(size), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)}
	if agent != "agy-acp" {
		attrs = append(attrs, s.Width(size))
	}
	return hbox(attrs...).Children(func() {
		ui.DynamicOn(w.app.agentColor.Get, func(colorMode bool) {
			agentIconMode(agent, size, c, colorMode)
		})
	})
}

func (w *window) threadIcon(t projects.Thread, size float32, c s.Color) ui.Element {
	full := engineText(t)
	return w.agentIcon(t.Agent, size, c).Label(full).Tooltip(full)
}

func agentIconMode(agent string, size float32, c s.Color, colorMode bool) {
	if agent == "agy-acp" {
		hbox(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			agentIconMode("agy", size, c, colorMode)
			ui.Text("ACP").Style(typeMicro, s.TextColor(colorSoft), s.NoShrink(true))
		})
		return
	}
	if colorMode {
		switch agent {
		case "claude":
			ui.Image(icoAgentClaudeColor).Fit(ui.Contain).Style(s.Width(size), s.Height(size), s.NoShrink(true))
		case "codex":
			ui.Image(icoAgentCodexColor).Fit(ui.Contain).Style(s.Width(size), s.Height(size), s.NoShrink(true))
		case "pi":
			ui.Image(icoAgentPiColor).Fit(ui.Contain).Style(s.Width(size), s.Height(size), s.NoShrink(true))
		case "agy":
			ui.Image(bmpAgentAgyColor).Fit(ui.Contain).Style(s.Width(size), s.Height(size), s.NoShrink(true))
		default:
			ui.Icon(icoTerminal).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(c))
		}
		return
	}
	ui.Icon(agentSVG(agent)).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(c))
}

func hline() {
	ui.Box().Style(s.Height(hair), s.Width(s.Fill), s.NoShrink(true), s.Background(colorLine))
}

// press is a plain clickable box. What it is comes from its attributes.
func press(label string, on func(), attrs ...s.Attr) ui.Element {
	b := ui.Button("").Label(label).Style(bare, motion(hoverTransition), s.Radius(rad8), s.Align(s.Center), s.Justify(s.Start)).Style(attrs...)
	if on != nil {
		b.OnClick(on)
	}
	return b
}

var hoverWash = s.Of(s.Hover(s.Background(colorHover)), s.Pressed(s.Background(colorPick)))

func iconBtn(svg *ui.SVG, label, tip string, on func()) ui.Element {
	return press(label, on, hoverWash, s.Width(iconBtnSize), s.Height(iconBtnSize), s.Justify(s.Center), s.NoShrink(true)).
		Tooltip(tip).Children(func() { icon(svg, iconSize, colorSoft) })
}

// textBtn is a quiet action in words, on a line of text or beside a fillBtn.
func textBtn(label string, on func()) ui.Element {
	return press(label, on, hoverWash, s.Height(iconBtnSize), s.Padding(0, sp8), s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(tx(12, 18, s.Medium, colorSoft), s.NoWrap(true))
	})
}

func button(label func() string, on func(), ink s.Color, attrs ...s.Attr) ui.Element {
	b := ui.Button("").Label(label).Style(bare, motion(hoverTransition), s.Height(btnH), s.Padding(0, sp16), s.Radius(rad8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Style(attrs...)
	if on != nil {
		b.OnClick(on)
	}
	return b.Children(func() { ui.Text(label).Style(typeUIStrong, s.TextColor(ink), s.NoWrap(true)) })
}

// fillBtn is the one act that a card is about.
func fillBtn(label func() string, on func()) ui.Element {
	return button(label, on, colorOnMain, s.Background(colorMainFill), s.Hover(s.Opacity(.9)), s.Pressed(s.Opacity(.8)))
}

// sideBtn stands beside a fillBtn, or alone where nothing presses.
func sideBtn(label string, on func()) ui.Element {
	return button(func() string { return label }, on, colorSoft, s.Padding(0, sp12), hoverWash)
}

// lineBtn is a button on its own, with an edge to be found by.
func lineBtn(label string, on func()) ui.Element {
	return button(func() string { return label }, on, colorInk, s.Background(colorSheet), s.BorderWidth(hair), s.BorderColor(colorRule), hoverWash)
}

func always(words string) func() string { return func() string { return words } }

// titleBar is the top of a pane. It moves the window, and where the pane
// starts at the window's left edge it keeps clear of the window's own buttons.
func titleBar(left, right float32, atEdge func() bool, body func()) ui.Element {
	bar := ui.Current().TitleBar()
	return hbox(s.Height(topBarH), s.NoShrink(true), s.Gap(sp4), s.Dynamic(func() s.Attr {
		l, r := left, right
		if b := bar.Get(); b.Left > 0 && atEdge() {
			l = max(l, b.Left+b.ControlsLeft)
		}
		return s.Padding(0, r, 0, l)
	})).DragWindow().Children(body)
}

// turn is a chevron that points down once open.
func turn(open func() bool, size float32) {
	icon(icoChevronRight, size, colorFaint).Style(motion(drawerTransition), s.Dynamic(func() s.Attr {
		if open() {
			return s.Rotate(90)
		}
		return s.Attr{}
	}))
}

// stateInk is the color of the words that name a state.
func stateInk(state string) s.Color {
	switch state {
	case "needs":
		return colorInk
	case "review":
		return colorReady
	case "error":
		return colorBad
	case "doing", "stopped":
		return colorSoft
	}
	return colorFaint
}

// mark draws the state of a task. Each has a shape of its own, so that none
// is told apart by color alone. part fills the ring of a running one.
//
//	todo     an empty ring        needs   a yellow disc with "!"
//	doing    a ring that fills    error   a rose ring with a cross
//	review   a blue ring and dot  stopped a grey ring with a square
//	done     a check
func mark(state string, size, part float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, w := r.X+r.W/2, r.Y+r.H/2, size*.115
		rad := size/2 - w/2 - size*.04
		var ring, in ui.Path
		ring.Circle(cx, cy, rad)
		switch state {
		case "doing":
			p.StrokePath(&ring, w, colorRule)
			in.Circle(cx, cy, rad).Trim(0, max(part, .12))
			// A quarter turn back, so that it fills from the top.
			p.Transform(ui.Matrix{B: -1, C: 1, X: cx - cy, Y: cy + cx}, func() { p.StrokePath(&in, w, colorInk) })
		case "needs":
			in.Circle(cx, cy, size/2-size*.02)
			p.FillPath(&in, colorCallFill)
			p.Fill(ui.Rect{X: cx - size*.06, Y: cy - size*.27, W: size * .12, H: size * .32}, colorOnCall, size)
			p.Fill(ui.Rect{X: cx - size*.07, Y: cy + size*.13, W: size * .14, H: size * .14}, colorOnCall, size)
		case "error":
			d := size * .16
			p.StrokePath(&ring, w, colorBad)
			in.MoveTo(cx-d, cy-d).LineTo(cx+d, cy+d).MoveTo(cx+d, cy-d).LineTo(cx-d, cy+d)
			p.StrokePath(&in, w, colorBad)
		case "stopped":
			d := size * .15
			p.StrokePath(&ring, w, colorFaint)
			p.Fill(ui.Rect{X: cx - d, Y: cy - d, W: 2 * d, H: 2 * d}, colorFaint, 1)
		case "review":
			p.StrokePath(&ring, w, colorReadyFill)
			in.Circle(cx, cy, size*.22)
			p.FillPath(&in, colorReadyFill)
		case "done", "archived":
			in.MoveTo(cx-size*.26, cy+size*.02).LineTo(cx-size*.07, cy+size*.21).LineTo(cx+size*.28, cy-size*.2)
			p.StrokePath(&in, w, colorFaint)
		default:
			p.StrokePath(&ring, w, colorRule)
		}
	})
}
