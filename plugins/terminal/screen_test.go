package terminal

import (
	"encoding/base64"
	"fmt"
	imgcolor "image/color"
	"testing"
)

func TestScreenSnapshot(t *testing.T) {
	loadLib(t)
	term := headless(t)
	term.Resize(20, 4)
	th := DarkTheme()
	term.SetTheme(th, th)

	// Truecolor red bold text, green background, wide CJK char, underline.
	term.Feed([]byte("\x1b[1;38;2;255;0;0;48;2;0;128;0mHi\x1b[0m \x1b[3;4m中\x1b[0m\r\n"))
	term.Feed([]byte("\x1b[9mstrike\x1b[0m"))

	sc := term.Screen()
	if sc.Cols != 20 || sc.Rows != 4 {
		t.Fatalf("size = %dx%d, want 20x4", sc.Cols, sc.Rows)
	}
	if len(sc.Lines) != 4 {
		t.Fatalf("len(Lines) = %d, want 4", len(sc.Lines))
	}
	if sc.Background.A == 0 || sc.Foreground.A == 0 {
		t.Fatalf("expected opaque default colors, got fg=%v bg=%v", sc.Foreground, sc.Background)
	}

	c0 := sc.Lines[0].Cells[0]
	if c0.Text != "H" || !c0.Bold || c0.FG != (imgcolor.RGBA{R: 255, G: 0, B: 0, A: 255}) || !c0.HasBG || c0.BG != (imgcolor.RGBA{R: 0, G: 128, B: 0, A: 255}) {
		t.Fatalf("cell(0,0) = %+v", c0)
	}
	c3 := sc.Lines[0].Cells[3]
	if c3.Text != "中" || c3.Width != 2 || !c3.Italic || c3.Underline == 0 {
		t.Fatalf("wide cell(3,0) = %+v", c3)
	}
	c4 := sc.Lines[0].Cells[4]
	if c4.Width != 0 || c4.Text != "" {
		t.Fatalf("spacer cell(4,0) = %+v, want width 0", c4)
	}
	cStrike := sc.Lines[1].Cells[0]
	if cStrike.Text != "s" || !cStrike.Strikethrough {
		t.Fatalf("strike cell(0,1) = %+v", cStrike)
	}
	if !sc.Cursor.Visible || sc.Cursor.X != 6 || sc.Cursor.Y != 1 {
		t.Fatalf("cursor = %+v, want visible at (6,1)", sc.Cursor)
	}
}

func TestScreenKittyImage(t *testing.T) {
	loadLib(t)
	term := headless(t)
	term.ResizePixels(20, 6, 8, 16)
	// Transmit and display a 2x2 solid red RGBA Kitty graphic (a=T, f=32, s=2, v=2).
	px := []byte{
		255, 0, 0, 255, 255, 0, 0, 255,
		255, 0, 0, 255, 255, 0, 0, 255,
	}
	payload := base64.StdEncoding.EncodeToString(px)
	term.Feed([]byte(fmt.Sprintf("\x1b_Ga=T,f=32,s=2,v=2,c=2,r=1;%s\x1b\\", payload)))

	sc := term.Screen()
	if len(sc.Images) != 1 {
		t.Fatalf("len(Images) = %d, want 1", len(sc.Images))
	}
	im := sc.Images[0]
	if im.Image == nil || im.Image.Bounds().Dx() != 2 || im.Image.Bounds().Dy() != 2 {
		t.Fatalf("image bounds = %v, want 2x2", im.Image)
	}
	if im.Col != 0 || im.Row != 0 {
		t.Fatalf("image placement = (%d,%d), want (0,0)", im.Col, im.Row)
	}
}

func TestRenderImage(t *testing.T) {
	loadLib(t)
	term := headless(t)
	term.Resize(30, 6)
	th := DarkTheme()
	term.SetTheme(th, th)
	term.Feed([]byte("\x1b[1;32mHello GoRex!\x1b[0m\r\n\x1b[44mBlue BG\x1b[0m"))

	img1, ok := term.RenderImage(1)
	if !ok {
		t.Skip("host has no native text engine")
	}
	if img1 == nil || img1.Bounds().Dx() <= 0 || img1.Bounds().Dy() <= 0 {
		t.Fatalf("invalid 1x image bounds: %v", img1)
	}
	img2, ok := term.RenderImage(2)
	if !ok || img2 == nil {
		t.Fatalf("expected 2x image")
	}
	if img2.Bounds().Dx() <= img1.Bounds().Dx() || img2.Bounds().Dy() <= img1.Bounds().Dy() {
		t.Fatalf("expected 2x (%v) larger than 1x (%v)", img2.Bounds(), img1.Bounds())
	}

	// Verify rendered pixels contain more than just the background color.
	bg := img1.RGBAAt(0, 0)
	diff := 0
	for y := img1.Bounds().Min.Y; y < img1.Bounds().Max.Y; y++ {
		for x := img1.Bounds().Min.X; x < img1.Bounds().Max.X; x++ {
			if img1.RGBAAt(x, y) != bg {
				diff++
			}
		}
	}
	if diff == 0 {
		t.Fatalf("rendered image is uniformly %v; expected visible text and background spans", bg)
	}
	if term.v != nil {
		t.Fatalf("expected RenderImage to clean up temporary view state")
	}
}
