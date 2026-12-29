package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// Scale is in screen units per image pixel. Zero keeps fitting the image
// when the pane is resized. Offsets are relative to the center of the pane.
type imageViewport struct {
	scale, x, y    float32
	width, height  float32
	imageW, imageH float32
}

func (v imageViewport) fit() float32 {
	if v.imageW <= 0 || v.imageH <= 0 || v.width <= 0 || v.height <= 0 {
		return 1
	}
	return min(max(1, v.width-32)/v.imageW, max(1, v.height-32)/v.imageH)
}

func (v imageViewport) zoom() float32 {
	if v.scale == 0 {
		return v.fit()
	}
	return v.scale
}

func (v *imageViewport) constrain() {
	mx := max(0, (v.imageW*v.zoom()-v.width)/2)
	my := max(0, (v.imageH*v.zoom()-v.height)/2)
	v.x = max(-mx, min(mx, v.x))
	v.y = max(-my, min(my, v.y))
}

func (v *imageViewport) zoomAt(scale, x, y float32) {
	if scale <= 0 {
		return
	}
	old, fit := v.zoom(), v.fit()
	v.scale = max(min(.05, fit/4), min(max(16, fit*4), scale))
	// Preserve the pixel beneath the pointer until an edge is reached.
	x, y = x-v.width/2, y-v.height/2
	v.x = x - (x-v.x)*(v.scale/old)
	v.y = y - (y-v.y)*(v.scale/old)
	v.constrain()
}

func (v *imageViewport) step(delta int) {
	if delta == 0 {
		v.scale, v.x, v.y = 0, 0, 0
		return
	}
	v.zoomAt(v.zoom()*float32(math.Pow(1.25, float64(delta))), v.width/2, v.height/2)
}

func (v *imageViewport) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputZoom:
		v.zoomAt(v.zoom()*ev.Scale, ev.X, ev.Y)
	case ui.InputScroll:
		if ev.Mods&ui.Cmd != 0 {
			v.zoomAt(v.zoom()*float32(math.Exp(float64(max(-200, min(200, -ev.DY)))/240)), ev.X, ev.Y)
		} else {
			v.x -= ev.DX
			v.y -= ev.DY
			v.constrain()
		}
	default:
		return false
	}
	return true
}

// Menu shortcuts zoom a standalone preview. In a source/preview pair the
// editor keeps its font shortcuts, and the preview has its own controls.
func (a *app) zoomView(delta int) {
	if f := a.active(); f != nil && (f.view == viewImage || f.view == viewSVG) {
		f.viewport.step(delta)
	} else if delta == 0 {
		a.zoomReset()
	} else {
		a.zoom(delta)
	}
}

func imageCanvas(c *ui.Context, p palette, f *fileTab, src ui.ImageSource) {
	v := &f.viewport
	box := ui.Box(c.Key(f)).FillWidth().Grow(1).MinHeight(0).Clip().Focusable().Role(ui.RoleImage).Label("图片预览区")
	bounds := box.Bounds()
	if (v.width != bounds.W || v.height != bounds.H) && v.scale == 0 {
		c.AnimationFrame()
	}
	v.width, v.height = bounds.W, bounds.H
	v.imageW, v.imageH = ui.ImageSize(src)
	if v.imageW <= 0 || v.imageH <= 0 {
		v.imageW, v.imageH = 300, 150
	}
	box.HandleInput(v.input)
	if dx, dy, ok := box.Dragged(); ok {
		v.x += dx
		v.y += dy
	}
	if box.DoubleClicked() {
		v.step(0)
	}
	v.constrain()
	ui.Row(c).FillWidth().Height(34).Shrink(0).Gap(4).Center().BorderWidth(1, 0, 0, 0).BorderColor(p.edge).Children(func() {
		if iconButton(c, minusIcon, "缩小图片", false, p) {
			v.step(-1)
		}
		ui.Text(c, fmt.Sprintf("%.0f%%", v.zoom()*100)).FontSize(11).FontFeatures("tnum").TextColor(p.muted).Width(54).Center()
		if iconButton(c, plusIcon, "放大图片", false, p) {
			v.step(1)
		}
		if quietRow(c, "1:1", v.scale == 1, p).Tooltip("原始尺寸").Clicked() {
			v.zoomAt(1, v.width/2, v.height/2)
		}
		if quietRow(c, "适应窗口", v.scale == 0, p).Tooltip("双击图片也可恢复适配").Clicked() {
			v.step(0)
		}
	})
	state := *v
	box.Draw(func(painter *ui.Painter, r ui.Rect) {
		view := state
		view.width, view.height = r.W, r.H
		view.constrain()
		w, h := view.imageW*view.zoom(), view.imageH*view.zoom()
		dst := ui.Rect{X: r.X + (r.W-w)/2 + view.x, Y: r.Y + (r.H-h)/2 + view.y, W: w, H: h}
		painter.Clip(r, 0, func() { painter.Image(src, dst, ui.Contain) })
	})
}
