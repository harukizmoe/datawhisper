package app

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"datawhisper/desktop/internal/conversation"
)

func exportCanvasFixture() conversation.Canvas {
	return conversation.Canvas{
		ID: "cv_export", Title: "Flow & <Test>", Revision: 7,
		Nodes: []conversation.CanvasNode{
			{ID: "a", Kind: "round", X: 20, Y: 20, W: 160, H: 70, Text: "Start & go", FontSize: 14,
				Style: conversation.CanvasStyle{Fill: "accent", Border: "accent", Text: "default"}},
			{ID: "b", Kind: "rect", X: 260, Y: 20, W: 120, H: 70, Text: "Done", FontSize: 12,
				Style: conversation.CanvasStyle{Fill: "default", Border: "default", Text: "default"}},
		},
		Edges: []conversation.CanvasEdge{
			{ID: "e", From: "a", To: "b", Route: "orthogonal", Arrow: "end", Label: "next",
				Style: conversation.CanvasStyle{Fill: "default", Border: "default", Text: "default"}},
		},
	}
}

func TestCanvasFileName(t *testing.T) {
	cases := map[string]string{
		"Signup flow":         "Signup flow.svg",
		`a/b\c:d*e?f"g<h>i|j`: "a_b_c_d_e_f_g_h_i_j.svg",
		"  ...  ":             "canvas.svg",
		"line\nbreak":         "linebreak.svg",
	}
	for input, want := range cases {
		if got := canvasFileName(input, "svg"); got != want {
			t.Errorf("canvasFileName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCanvasExportSVGGolden(t *testing.T) {
	canvas := exportCanvasFixture()
	got, err := exportCanvasSVG(canvas)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "canvas-export.svg")
	if os.Getenv("UPDATE_CANVAS_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("SVG differs from golden; run UPDATE_CANVAS_GOLDEN=1 go test -run TestCanvasExportSVGGolden")
	}
	if strings.Contains(string(got), "<script") || strings.Contains(string(got), "href=") {
		t.Fatal("SVG contains script or external reference")
	}
	if !strings.Contains(string(got), "Start &amp; go") || !strings.Contains(string(got), "Flow &amp; &lt;Test&gt;") {
		t.Fatal("SVG text is not escaped")
	}
}

func TestCanvasExportPNG(t *testing.T) {
	canvas := exportCanvasFixture()
	revision := canvas.Revision
	data, err := exportCanvasPNG(canvas)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	// 内容边界 20..380 × 20..90，加 24 边距。
	if img.Bounds().Dx() != 408 || img.Bounds().Dy() != 118 {
		t.Fatalf("size %v", img.Bounds())
	}
	if got := img.At(0, 0).(color.RGBA); got != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("corner %v", got)
	}
	nonWhite := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if c := img.At(x, y).(color.RGBA); c != (color.RGBA{255, 255, 255, 255}) {
				nonWhite++
			}
		}
	}
	if nonWhite < 100 {
		t.Fatalf("PNG has too little content: %d", nonWhite)
	}
	if canvas.Revision != revision {
		t.Fatal("export changed revision")
	}
}

func TestCanvasExportWritesFileAtomically(t *testing.T) {
	dir := t.TempDir()
	canvas := exportCanvasFixture()
	path := filepath.Join(dir, "diagram")
	if err := exportCanvasToFile(canvas, "svg", path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path + ".svg")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("<svg")) {
		t.Fatal("not an SVG file")
	}
	if _, err := os.Stat(path + ".svg.tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary file left behind")
	}
	if err := exportCanvasToFile(canvas, "pdf", filepath.Join(dir, "x")); err == nil {
		t.Fatal("unsupported format accepted")
	}
	if canvas.Revision != 7 {
		t.Fatal("export changed revision")
	}
}
