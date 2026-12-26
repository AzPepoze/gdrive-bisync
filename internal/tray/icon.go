package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

// ============================
// Config
// ============================

const (
	iconSamplesPerAxis = 4
	circleRadius       = 0.48
	icoTypeIcon        = 1
	icoHeaderSize      = 6
	icoEntrySize       = 16
)

var (
	icoSizes   = []int{16, 32, 48}
	markColour = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	circle     = disc(point{0.5, 0.5}, circleRadius)
	iconStyles = map[mood]iconStyle{
		moodIdle: {
			fill:  color.NRGBA{R: 0x1E, G: 0x8E, B: 0x3E, A: 0xFF},
			marks: []shape{stroke(0.11, point{0.28, 0.52}, point{0.44, 0.68}, point{0.73, 0.35})},
		},
		moodPaused: {
			fill: color.NRGBA{R: 0x8A, G: 0x8A, B: 0x8A, A: 0xFF},
			marks: []shape{
				rect(0.34, 0.30, 0.44, 0.70),
				rect(0.56, 0.30, 0.66, 0.70),
			},
		},
		moodSyncing: {
			fill: color.NRGBA{R: 0x1A, G: 0x73, B: 0xE8, A: 0xFF},
			marks: []shape{
				stroke(0.08, point{0.38, 0.72}, point{0.38, 0.30}, point{0.27, 0.42}),
				stroke(0.08, point{0.38, 0.30}, point{0.49, 0.42}),
				stroke(0.08, point{0.62, 0.28}, point{0.62, 0.70}, point{0.51, 0.58}),
				stroke(0.08, point{0.62, 0.70}, point{0.73, 0.58}),
			},
		},
		moodProblem: {
			fill: color.NRGBA{R: 0xD9, G: 0x30, B: 0x25, A: 0xFF},
			marks: []shape{
				stroke(0.12, point{0.5, 0.26}, point{0.5, 0.56}),
				disc(point{0.5, 0.71}, 0.07),
			},
		},
	}
)

// ============================
// Types
// ============================

type point struct{ x, y float64 }

// shape reports whether a point on the unit square is inside it.
type shape func(point) bool

type iconStyle struct {
	fill  color.NRGBA
	marks []shape
}

// ============================
// State
// ============================

var (
	iconsMu sync.Mutex
	icons   = make(map[mood][]byte)
)

// ============================
// Helpers
// ============================

func stroke(width float64, points ...point) shape {
	half := width / 2
	return func(p point) bool {
		for i := 1; i < len(points); i++ {
			if distanceToSegment(p, points[i-1], points[i]) <= half {
				return true
			}
		}
		return false
	}
}

func rect(x0, y0, x1, y1 float64) shape {
	return func(p point) bool {
		return p.x >= x0 && p.x <= x1 && p.y >= y0 && p.y <= y1
	}
}

func disc(center point, radius float64) shape {
	return func(p point) bool {
		return distance(p, center) <= radius
	}
}

func distanceToSegment(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = min(max(t, 0), 1)
	return distance(p, point{a.x + t*dx, a.y + t*dy})
}

func distance(a, b point) float64 {
	return math.Hypot(a.x-b.x, a.y-b.y)
}

// at returns the colour of a point and whether the icon covers it.
func (style iconStyle) at(p point) (color.NRGBA, bool) {
	for _, mark := range style.marks {
		if mark(p) {
			return markColour, true
		}
	}
	if circle(p) {
		return style.fill, true
	}
	return color.NRGBA{}, false
}

func subOffset(index int) float64 {
	return (float64(index) + 0.5) / iconSamplesPerAxis
}

func samplePoint(x, y, sampleX, sampleY, size int) point {
	return point{
		x: (float64(x) + subOffset(sampleX)) / float64(size),
		y: (float64(y) + subOffset(sampleY)) / float64(size),
	}
}

// pixelColor averages the covered samples of one pixel, so edges come out smooth.
func pixelColor(style iconStyle, x, y, size int) color.NRGBA {
	var red, green, blue, hits float64
	for sampleY := range iconSamplesPerAxis {
		for sampleX := range iconSamplesPerAxis {
			c, ok := style.at(samplePoint(x, y, sampleX, sampleY, size))
			if !ok {
				continue
			}
			red += float64(c.R)
			green += float64(c.G)
			blue += float64(c.B)
			hits++
		}
	}
	if hits == 0 {
		return color.NRGBA{}
	}
	total := float64(iconSamplesPerAxis * iconSamplesPerAxis)
	return color.NRGBA{
		R: uint8(red/hits + 0.5),
		G: uint8(green/hits + 0.5),
		B: uint8(blue/hits + 0.5),
		A: uint8(hits*255/total + 0.5),
	}
}

func renderIcon(style iconStyle, size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.SetNRGBA(x, y, pixelColor(style, x, y, size))
		}
	}
	return img
}

func encodePNG(img image.Image) []byte {
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

func encodeIco(mood mood) []byte {
	style := iconStyles[mood]
	images := make([][]byte, 0, len(icoSizes))
	for _, size := range icoSizes {
		images = append(images, encodePNG(renderIcon(style, size)))
	}
	return packIco(icoSizes, images)
}

func packIco(sizes []int, images [][]byte) []byte {
	out := binary.LittleEndian.AppendUint16(nil, 0)
	out = binary.LittleEndian.AppendUint16(out, icoTypeIcon)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(images)))
	offset := icoHeaderSize + icoEntrySize*len(images)
	for i, data := range images {
		out = appendIcoEntry(out, sizes[i], len(data), offset)
		offset += len(data)
	}
	for _, data := range images {
		out = append(out, data...)
	}
	return out
}

func appendIcoEntry(out []byte, size, dataLen, offset int) []byte {
	out = append(out, byte(size), byte(size), 0, 0)
	out = binary.LittleEndian.AppendUint16(out, 1)
	out = binary.LittleEndian.AppendUint16(out, 32)
	out = binary.LittleEndian.AppendUint32(out, uint32(dataLen))
	return binary.LittleEndian.AppendUint32(out, uint32(offset))
}

// ============================
// Main logic
// ============================

// iconFor returns the .ico bytes for a mood; each one is drawn once and cached.
func iconFor(mood mood) []byte {
	iconsMu.Lock()
	defer iconsMu.Unlock()
	data, ok := icons[mood]
	if !ok {
		data = encodeIco(mood)
		icons[mood] = data
	}
	return data
}
