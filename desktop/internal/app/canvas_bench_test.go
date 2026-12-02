package app

import (
	"sort"
	"testing"
	"time"

	"datawhisper/desktop/internal/conversation"
	"github.com/egoist/mygo/ui"
)

// BenchmarkCanvasDragFrame300 测 300 节点 / 500 连线时拖动单节点的一帧耗时。
// 运行：go test -run '^$' -bench BenchmarkCanvasDragFrame300 -benchtime 120x ./internal/app
func BenchmarkCanvasDragFrame300(b *testing.B) {
	q := newQueue()
	a := newTestApp(b, q)
	canvas := conversation.Canvas{ID: "cv_perf", Title: "Perf", Revision: 1}
	for i := 0; i < 300; i++ {
		canvas.Nodes = append(canvas.Nodes, conversation.CanvasNode{
			ID: "n" + itoa(i), Kind: "rect",
			X: float64(i%20) * 160, Y: float64(i/20) * 100, W: 120, H: 60,
			Text: "Node " + itoa(i), FontSize: 14,
			Style: conversation.CanvasStyle{Fill: "default", Border: "default", Text: "default"},
		})
	}
	for i := 0; i < 500; i++ {
		canvas.Edges = append(canvas.Edges, conversation.CanvasEdge{
			ID: "e" + itoa(i), From: "n" + itoa(i%300), To: "n" + itoa((i*7+13)%300),
			Route: "straight", Arrow: "end",
			Style: conversation.CanvasStyle{Fill: "default", Border: "default", Text: "default"},
		})
	}
	a.cv.canvases = map[string]conversation.Canvas{"cv_perf": canvas}
	a.cv.canvasOrder = []string{"cv_perf"}
	a.cv.canvasID, a.cv.canvasOpen = "cv_perf", true
	tt := ui.NewTester(a.view, 1400, 900)
	tt.Frame()
	body, ok := tt.Find(a.tr("canvas.surface"))
	if !ok {
		b.Fatal("canvas surface not found")
	}
	rect := a.cv.canvasGeom.nodeRects["n0"]
	x, y := body.X+rect.X+rect.W/2, body.Y+rect.Y+rect.H/2
	tt.Move(x, y)
	tt.Press(x, y)
	durations := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Move(x+float32(i%17), y+float32(i%11))
		start := time.Now()
		tt.Frame()
		durations = append(durations, time.Since(start))
	}
	b.StopTimer()
	tt.Release(x, y)
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[(len(durations)*95)/100]
	b.ReportMetric(float64(p95.Microseconds())/1000, "p95-ms/frame")
	b.ReportMetric(float64(len(canvas.Nodes)), "nodes")
	b.ReportMetric(float64(len(canvas.Edges)), "edges")
}

// BenchmarkAppFrameIdle 是同一窗口不打开画布时的一帧，用来区分应用自身与画布绘制的开销。
func BenchmarkAppFrameIdle(b *testing.B) {
	q := newQueue()
	a := newTestApp(b, q)
	tt := ui.NewTester(a.view, 1400, 900)
	tt.Frame()
	durations := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		tt.Frame()
		durations = append(durations, time.Since(start))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	b.ReportMetric(float64(durations[(len(durations)*95)/100].Microseconds())/1000, "p95-ms/frame")
}
