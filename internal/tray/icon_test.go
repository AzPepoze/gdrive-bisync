package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

var allMoods = []mood{moodIdle, moodPaused, moodSyncing, moodProblem}

func decodeIco(t *testing.T, data []byte) []image.Image {
	t.Helper()
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	images := make([]image.Image, 0, count)
	for index := range count {
		entry := data[icoHeaderSize+index*icoEntrySize:]
		size := binary.LittleEndian.Uint32(entry[8:12])
		offset := binary.LittleEndian.Uint32(entry[12:16])
		img, err := png.Decode(bytes.NewReader(data[offset : offset+size]))
		if err != nil {
			t.Fatalf("entry %d: %v", index, err)
		}
		images = append(images, img)
	}
	return images
}

func TestIconHasThreeSizes(t *testing.T) {
	for _, level := range allMoods {
		images := decodeIco(t, iconFor(level))
		if len(images) != len(icoSizes) {
			t.Fatalf("mood %d: %d entries, want %d", level, len(images), len(icoSizes))
		}
		for index, img := range images {
			want := icoSizes[index]
			bounds := img.Bounds()
			if bounds.Dx() != want || bounds.Dy() != want {
				t.Errorf("mood %d entry %d: %dx%d, want %dx%d", level, index, bounds.Dx(), bounds.Dy(), want, want)
			}
		}
	}
}

func TestIconCornersAreTransparent(t *testing.T) {
	for _, level := range allMoods {
		for _, img := range decodeIco(t, iconFor(level)) {
			bounds := img.Bounds()
			corners := []image.Point{
				{bounds.Min.X, bounds.Min.Y},
				{bounds.Max.X - 1, bounds.Min.Y},
				{bounds.Min.X, bounds.Max.Y - 1},
				{bounds.Max.X - 1, bounds.Max.Y - 1},
			}
			for _, corner := range corners {
				if a := color.NRGBAModel.Convert(img.At(corner.X, corner.Y)).(color.NRGBA).A; a != 0 {
					t.Errorf("mood %d %v: corner alpha %d, want 0", level, corner, a)
				}
			}
		}
	}
}

func TestIconTopPixelHasCircleColour(t *testing.T) {
	for _, level := range allMoods {
		want := iconStyles[level].fill
		for _, img := range decodeIco(t, iconFor(level)) {
			size := img.Bounds().Dx()
			got := color.NRGBAModel.Convert(img.At(size/2, int(0.06*float64(size)))).(color.NRGBA)
			if got.R != want.R || got.G != want.G || got.B != want.B || got.A == 0 {
				t.Errorf("mood %d size %d: pixel %v, want circle colour %v", level, size, got, want)
			}
		}
	}
}

func TestIconsDiffer(t *testing.T) {
	for i, first := range allMoods {
		for _, second := range allMoods[i+1:] {
			if bytes.Equal(iconFor(first), iconFor(second)) {
				t.Errorf("moods %d and %d have the same icon", first, second)
			}
		}
	}
}
