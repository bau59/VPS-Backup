package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const (
	size  = 1024
	scale = 2
)

type canvas struct {
	img *image.NRGBA
}

func rgba(r, g, b, a uint8) color.NRGBA {
	return color.NRGBA{R: r, G: g, B: b, A: a}
}

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	if t < 0 { t = 0 }
	if t > 1 { t = 1 }
	return color.NRGBA{
		R: uint8(float64(a.R)*(1-t) + float64(b.R)*t),
		G: uint8(float64(a.G)*(1-t) + float64(b.G)*t),
		B: uint8(float64(a.B)*(1-t) + float64(b.B)*t),
		A: uint8(float64(a.A)*(1-t) + float64(b.A)*t),
	}
}

func (c *canvas) set(x, y int, col color.NRGBA) {
	if x < 0 || y < 0 || x >= c.img.Bounds().Dx() || y >= c.img.Bounds().Dy() { return }
	if col.A == 255 {
		c.img.SetNRGBA(x, y, col)
		return
	}
	old := c.img.NRGBAAt(x, y)
	a := float64(col.A) / 255
	ia := 1 - a
	c.img.SetNRGBA(x, y, color.NRGBA{
		R: uint8(float64(col.R)*a + float64(old.R)*ia),
		G: uint8(float64(col.G)*a + float64(old.G)*ia),
		B: uint8(float64(col.B)*a + float64(old.B)*ia),
		A: uint8(float64(col.A) + float64(old.A)*ia),
	})
}

func roundedContains(px, py, x, y, w, h, r float64) bool {
	cx := math.Max(x+r, math.Min(px, x+w-r))
	cy := math.Max(y+r, math.Min(py, y+h-r))
	dx, dy := px-cx, py-cy
	return dx*dx+dy*dy <= r*r
}

func (c *canvas) roundedRect(x, y, w, h, r float64, top, bottom, border color.NRGBA, borderWidth float64) {
	left := int(math.Floor(x*scale)) - 2
	topY := int(math.Floor(y*scale)) - 2
	right := int(math.Ceil((x+w)*scale)) + 2
	bottomY := int(math.Ceil((y+h)*scale)) + 2
	for py := topY; py < bottomY; py++ {
		for px := left; px < right; px++ {
			fx, fy := (float64(px)+0.5)/scale, (float64(py)+0.5)/scale
			if !roundedContains(fx, fy, x, y, w, h, r) { continue }
			insideBorder := borderWidth > 0 && !roundedContains(fx, fy, x+borderWidth, y+borderWidth, w-2*borderWidth, h-2*borderWidth, math.Max(0, r-borderWidth))
			col := mix(top, bottom, (fy-y)/h)
			if insideBorder { col = border }
			c.set(px, py, col)
		}
	}
}

func (c *canvas) circle(cx, cy, radius float64, col color.NRGBA) {
	r := radius * scale
	for y := int((cy-radius)*scale)-1; y <= int((cy+radius)*scale)+1; y++ {
		for x := int((cx-radius)*scale)-1; x <= int((cx+radius)*scale)+1; x++ {
			dx, dy := float64(x)+0.5-cx*scale, float64(y)+0.5-cy*scale
			if dx*dx+dy*dy <= r*r { c.set(x, y, col) }
		}
	}
}

func (c *canvas) line(x1, y1, x2, y2, width float64, col color.NRGBA) {
	dx, dy := x2-x1, y2-y1
	length2 := dx*dx + dy*dy
	half := width / 2
	minX := int(math.Floor((math.Min(x1, x2)-half)*scale))-1
	maxX := int(math.Ceil((math.Max(x1, x2)+half)*scale))+1
	minY := int(math.Floor((math.Min(y1, y2)-half)*scale))-1
	maxY := int(math.Ceil((math.Max(y1, y2)+half)*scale))+1
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			px, py := (float64(x)+0.5)/scale, (float64(y)+0.5)/scale
			t := 0.0
			if length2 > 0 { t = ((px-x1)*dx + (py-y1)*dy) / length2 }
			if t < 0 { t = 0 }
			if t > 1 { t = 1 }
			qx, qy := x1+t*dx, y1+t*dy
			ddx, ddy := px-qx, py-qy
			if ddx*ddx+ddy*ddy <= half*half { c.set(x, y, col) }
		}
	}
}

func (c *canvas) arc(cx, cy, radius, startDeg, endDeg, width float64, col color.NRGBA) {
	steps := int(math.Abs(endDeg-startDeg) * math.Pi / 180 * radius / 5)
	if steps < 1 { steps = 1 }
	prevX := cx + math.Cos(startDeg*math.Pi/180)*radius
	prevY := cy + math.Sin(startDeg*math.Pi/180)*radius
	for i := 1; i <= steps; i++ {
		a := (startDeg + (endDeg-startDeg)*float64(i)/float64(steps)) * math.Pi / 180
		x := cx + math.Cos(a)*radius
		y := cy + math.Sin(a)*radius
		c.line(prevX, prevY, x, y, width, col)
		prevX, prevY = x, y
	}
}

func downsample(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint32
			for oy := 0; oy < scale; oy++ {
				for ox := 0; ox < scale; ox++ {
					p := src.NRGBAAt(x*scale+ox, y*scale+oy)
					r += uint32(p.R); g += uint32(p.G); b += uint32(p.B); a += uint32(p.A)
				}
			}
			count := uint32(scale * scale)
			dst.SetNRGBA(x, y, color.NRGBA{R: uint8(r/count), G: uint8(g/count), B: uint8(b/count), A: uint8(a/count)})
		}
	}
	return dst
}

func main() {
	c := &canvas{img: image.NewNRGBA(image.Rect(0, 0, size*scale, size*scale))}
	transparent := rgba(0, 0, 0, 0)
	c.roundedRect(20, 20, 984, 984, 190, rgba(10, 25, 48, 255), rgba(7, 37, 57, 255), transparent, 0)
	c.circle(850, 150, 260, rgba(15, 75, 100, 34))

	for _, y := range []float64{210, 400, 590} {
		c.roundedRect(175, y+10, 660, 160, 42, rgba(5, 12, 27, 105), rgba(5, 12, 27, 0), transparent, 0)
		c.roundedRect(175, y, 660, 160, 42, rgba(56, 103, 145, 255), rgba(20, 45, 76, 255), rgba(91, 145, 183, 255), 3)
		c.line(220, y+8, 785, y+8, 2, rgba(180, 222, 243, 70))
		for j := 0; j < 3; j++ {
			c.circle(260+54*float64(j), y+82, 17, rgba(108, 237, 177, 255))
		}
		c.roundedRect(585, y+66, 165, 30, 15, rgba(8, 22, 40, 255), rgba(8, 22, 40, 255), rgba(77, 117, 153, 255), 2)
	}

	mint := rgba(64, 226, 151, 255)
	c.arc(700, 700, 176, 42, 315, 48, mint)
	angle := 315 * math.Pi / 180
	tipX := 700 + math.Cos(angle)*176
	tipY := 700 + math.Sin(angle)*176
	tangentX, tangentY := math.Sqrt(0.5), math.Sqrt(0.5)
	baseX, baseY := tipX-76*tangentX, tipY-76*tangentY
	c.line(baseX-5, baseY-5, 880, 632, 54, mint)
	c.line(880, 632, 866, 540, 54, mint)
	c.line(625, 700, 680, 755, 34, rgba(143, 255, 204, 255))
	c.line(680, 755, 790, 635, 34, rgba(143, 255, 204, 255))

	if err := os.MkdirAll("build/darwin", 0755); err != nil { panic(err) }
	if err := os.MkdirAll("build/windows", 0755); err != nil { panic(err) }
	out := downsample(c.img)
	file, err := os.Create("build/appicon.png")
	if err != nil { panic(err) }
	if err := png.Encode(file, out); err != nil { file.Close(); panic(err) }
	if err := file.Close(); err != nil { panic(err) }
}
