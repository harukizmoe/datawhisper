package app

import (
	"math"
	"strings"
	"testing"
	"time"

	"datawhisper/desktop/internal/conversation"
	"github.com/egoist/mygo/ui"
)

// 画布不在订阅视图里：切换会话后必须自己用 canvas.list 读取。
func TestCanvasListLoadsWhenAConversationOpens(t *testing.T) {
	fs := newFakeService(t)
	q := newQueue()
	a := newTestApp(t, q)
	tt := ui.NewTester(a.view, 1180, 760)
	a.onService(fs.ready(41))
	q.pump(t, tt, "the conversation list", func() bool { return a.listLoaded })
	if err := tt.Click("Greeting"); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "the canvas list", func() bool { return len(a.cv.canvases) == 1 })
	canvas := a.cv.canvases["cv_1"]
	if canvas.Title != "Signup flow" || canvas.Revision != 2 || len(canvas.Nodes) != 2 || len(canvas.Edges) != 1 {
		t.Fatalf("unexpected canvas: %+v", canvas)
	}
}

// 对话顶部的画布架为每张画布显示卡片，点 Open 打开弹窗。
func TestCanvasCardOpensReadOnlyModal(t *testing.T) {
	q := newQueue()
	a := newTestApp(t, q)
	a.cv.canvasOrder = []string{"cv_1"}
	a.cv.canvases = map[string]conversation.Canvas{
		"cv_1": {
			ID: "cv_1", Title: "注册流程", Revision: 1,
			Nodes: []conversation.CanvasNode{
				{ID: "start", Kind: "round", X: 40, Y: 40, W: 160, H: 80, Text: "开始"},
				{ID: "end", Kind: "round", X: 320, Y: 40, W: 160, H: 80, Text: "完成"},
			},
			Edges: []conversation.CanvasEdge{{ID: "e", From: "start", To: "end", Route: "straight", Arrow: "end"}},
		},
	}
	tt := ui.NewTester(a.view, 1200, 900)
	tt.Frame()
	if !tt.HasText("注册流程") {
		t.Fatalf("canvas card title missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Revision 1") {
		t.Fatalf("canvas modal revision missing; texts: %v", tt.Texts())
	}
}

func openEditableCanvas(t *testing.T) (*app, *ui.Tester, *fakeService, *uiQueue) {
	return openEditableCanvasWith(t, nil)
}

func openEditableCanvasWith(t *testing.T, doc map[string]any) (*app, *ui.Tester, *fakeService, *uiQueue) {
	t.Helper()
	fs := newFakeService(t)
	if doc != nil {
		fs.canvas = doc
	}
	q := newQueue()
	a := newTestApp(t, q)
	tt := ui.NewTester(a.view, 1200, 900)
	a.onService(fs.ready(41))
	q.pump(t, tt, "the service", func() bool { return a.client != nil })
	a.conv = 2
	a.loadCanvases()
	q.pump(t, tt, "the canvas list", func() bool { return len(a.cv.canvases) == 1 })
	a.cv.canvasID, a.cv.canvasOpen = "cv_1", true
	tt.Frame()
	return a, tt, fs, q
}

func canvasPoint(t *testing.T, a *app, tt *ui.Tester, nodeID string) (float32, float32) {
	t.Helper()
	body, ok := tt.Find(a.tr("canvas.surface"))
	if !ok {
		t.Fatalf("canvas surface not found")
	}
	rect, ok := a.cv.canvasGeom.nodeRects[nodeID]
	if !ok {
		t.Fatalf("node %s not rendered", nodeID)
	}
	return body.X + rect.X + rect.W/2, body.Y + rect.Y + rect.H/2
}

func TestCanvasDragMovesAndPersistsNode(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x+96, y+40)
	tt.Release(x+96, y+40)
	q.pump(t, tt, "canvas save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	node := a.cv.canvases["cv_1"].Nodes[0]
	if node.X == 20 || node.Y == 20 {
		t.Fatalf("node did not move: %+v", node)
	}
	if a.cv.canvases["cv_1"].Revision != 3 {
		t.Fatalf("revision %d", a.cv.canvases["cv_1"].Revision)
	}

	// 重新读取服务端文档，位置仍在。
	a.loadCanvases()
	q.pump(t, tt, "canvas reload", func() bool { return a.cv.canvases["cv_1"].Revision == 3 })
	if a.cv.canvases["cv_1"].Nodes[0].X != node.X {
		t.Fatalf("reloaded x %v, want %v", a.cv.canvases["cv_1"].Nodes[0].X, node.X)
	}
}

// 拖动时冻结缩放与原点，但节点矩形要按当前坐标重算；否则画面上被拖的节点不动。
func TestCanvasDragPreviewMovesNodeUnderFrozenScale(t *testing.T) {
	canvas := conversation.Canvas{
		Nodes: []conversation.CanvasNode{
			{ID: "a", Kind: "rect", X: 40, Y: 40, W: 160, H: 80, Text: "A"},
			{ID: "b", Kind: "rect", X: 320, Y: 40, W: 160, H: 80, Text: "B"},
		},
	}
	before := canvasGeometry(ui.Rect{X: 0, Y: 0, W: 800, H: 600}, canvas, 24)
	moved := canvas
	moved.Nodes = append([]conversation.CanvasNode(nil), canvas.Nodes...)
	moved.Nodes[0].X += 100
	after := before.withNodes(moved)
	want := before.nodeRects["a"].X + 100*before.scale
	if got := after.nodeRects["a"].X; got != want {
		t.Fatalf("dragged node x = %v, want %v", got, want)
	}
	if got, want := after.nodeRects["b"], before.nodeRects["b"]; math.Abs(float64(got.X-want.X)) > 0.001 || math.Abs(float64(got.Y-want.Y)) > 0.001 {
		t.Fatalf("untouched node moved: %v -> %v", want, got)
	}
	if after.scale != before.scale {
		t.Fatalf("drag changed scale: %v -> %v", before.scale, after.scale)
	}
}

func TestCanvasResizeHandleChangesSize(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.ClickAt(x, y)
	tt.Frame()
	body, _ := tt.Find(a.tr("canvas.surface"))
	rect := a.cv.canvasGeom.nodeRects["a"]
	hx, hy := body.X+rect.X+rect.W, body.Y+rect.Y+rect.H
	tt.Move(hx, hy)
	tt.Press(hx, hy)
	tt.Move(hx+72, hy+48)
	tt.Release(hx+72, hy+48)
	q.pump(t, tt, "canvas resize", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	node := a.cv.canvases["cv_1"].Nodes[0]
	if node.W <= 120 || node.H <= 60 {
		t.Fatalf("node did not grow: %+v", node)
	}
}

func TestCanvasTextEditCommitsAndGrows(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if a.cv.canvasEditing != "a" {
		t.Fatalf("double click did not start editing: %q", a.cv.canvasEditing)
	}
	tt.Type(" — a much longer label that wraps")
	tt.Key(ui.Ctrl, ui.KeyEnter)
	q.pump(t, tt, "text save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	node := a.cv.canvases["cv_1"].Nodes[0]
	if !strings.Contains(node.Text, "longer label") {
		t.Fatalf("text not saved: %q", node.Text)
	}
	if node.H <= 60 {
		t.Fatalf("height did not grow: %v", node.H)
	}
	if a.cv.canvasEditing != "" {
		t.Fatal("editor still open")
	}
}

func TestCanvasStyleChangeAndUndo(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.Move(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if err := tt.Click(a.tr("canvas.styleRole", "kind", "fill", "role", "warning")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "style save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	if got := a.cv.canvases["cv_1"].Nodes[0].Style.Fill; got != "warning" {
		t.Fatalf("fill %q", got)
	}
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyZ)
	q.pump(t, tt, "undo save", func() bool { return len(fs.callsTo("canvas.apply")) == 2 && !a.cv.canvasPending })
	if got := a.cv.canvases["cv_1"].Nodes[0].Style.Fill; got != "accent" {
		t.Fatalf("undo left fill %q", got)
	}
}

func TestCanvasConflictRollsBackAndShowsMessage(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	fs.mu.Lock()
	fs.conflict = true
	fs.mu.Unlock()
	x, y := canvasPoint(t, a, tt, "a")
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x+80, y+20)
	tt.Release(x+80, y+20)
	q.pump(t, tt, "conflict", func() bool { return a.cv.canvasErr != "" && !a.cv.canvasPending })
	if !strings.Contains(a.cv.canvasErr, "latest version") {
		t.Fatalf("error %q", a.cv.canvasErr)
	}
	node := a.cv.canvases["cv_1"].Nodes[0]
	if node.X != 20 || node.Y != 20 {
		t.Fatalf("conflict did not roll back: %+v", node)
	}
}

func TestCanvasFontSizeAndEscCancel(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.Move(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if err := tt.Click(a.tr("canvas.fontLarger")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "font save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	if got := a.cv.canvases["cv_1"].Nodes[0].FontSize; got != 16 {
		t.Fatalf("font size %v", got)
	}

	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	tt.Type("discard me")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.cv.canvasEditing != "" {
		t.Fatal("Escape left the editor open")
	}
	if got := a.cv.canvases["cv_1"].Nodes[0].Text; strings.Contains(got, "discard") {
		t.Fatalf("Escape saved text %q", got)
	}
}

func TestCanvasUndoRedoMove(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x+96, y+40)
	tt.Release(x+96, y+40)
	q.pump(t, tt, "move save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	moved := a.cv.canvases["cv_1"].Nodes[0]

	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyZ)
	q.pump(t, tt, "undo move", func() bool { return len(fs.callsTo("canvas.apply")) == 2 && !a.cv.canvasPending })
	if back := a.cv.canvases["cv_1"].Nodes[0]; back.X != 20 || back.Y != 20 {
		t.Fatalf("undo: %+v", back)
	}

	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyZ)
	q.pump(t, tt, "redo move", func() bool { return len(fs.callsTo("canvas.apply")) == 3 && !a.cv.canvasPending })
	if again := a.cv.canvases["cv_1"].Nodes[0]; again.X != moved.X || again.Y != moved.Y {
		t.Fatalf("redo: %+v", again)
	}
}

func TestCanvasTextCommitByClickingBlank(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	x, y := canvasPoint(t, a, tt, "a")
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	tt.Type(" via blank")
	body, _ := tt.Find(a.tr("canvas.surface"))
	tt.ClickAt(body.X+20, body.Y+20)
	q.pump(t, tt, "blank save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	if got := a.cv.canvases["cv_1"].Nodes[0].Text; !strings.Contains(got, "via blank") {
		t.Fatalf("blank click did not commit: %q", got)
	}
}

func TestCanvasShiftSelectionAndNudge(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	ax, ay := canvasPoint(t, a, tt, "a")
	bx, by := canvasPoint(t, a, tt, "b")
	tt.Move(ax, ay)
	tt.ClickAt(ax, ay)
	tt.ClickAtWith(ui.Shift, bx, by)
	tt.Frame()
	if len(a.cv.canvasSel) != 2 {
		t.Fatalf("selected %d", len(a.cv.canvasSel))
	}
	tt.Key(ui.Shift, ui.KeyRight)
	q.pump(t, tt, "nudge save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if canvas.Revision != 3 {
		t.Fatalf("revision %d", canvas.Revision)
	}
	if canvas.Nodes[0].X != 30 || canvas.Nodes[1].X != 230 {
		t.Fatalf("nudge: %v %v", canvas.Nodes[0].X, canvas.Nodes[1].X)
	}
}

func TestCanvasMarqueeSelectsNodes(t *testing.T) {
	a, tt, _, _ := openEditableCanvas(t)
	bx, by := canvasPoint(t, a, tt, "b")
	body, _ := tt.Find(a.tr("canvas.surface"))
	startX, startY := body.X+10, body.Y+10
	tt.Move(startX, startY)
	tt.Press(startX, startY)
	tt.Move(bx+60, by+40)
	tt.Release(bx+60, by+40)
	tt.Frame()
	if len(a.cv.canvasSel) != 2 {
		t.Fatalf("marquee selected %d", len(a.cv.canvasSel))
	}
}

func TestCanvasMultiDragKeepsOffsets(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	ax, ay := canvasPoint(t, a, tt, "a")
	bx, by := canvasPoint(t, a, tt, "b")
	tt.Move(ax, ay)
	tt.ClickAt(ax, ay)
	tt.ClickAtWith(ui.Shift, bx, by)
	tt.Move(ax, ay)
	tt.Press(ax, ay)
	tt.Move(ax+64, ay+32)
	tt.Release(ax+64, ay+32)
	q.pump(t, tt, "multi move", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if canvas.Nodes[1].X-canvas.Nodes[0].X != 200 || canvas.Nodes[1].Y-canvas.Nodes[0].Y != 0 {
		t.Fatalf("relative position changed: %+v", canvas.Nodes)
	}
}

func TestCanvasCopyPasteCreatesOffsetCopies(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	ax, ay := canvasPoint(t, a, tt, "a")
	tt.Move(ax, ay)
	tt.ClickAt(ax, ay)
	tt.Key(ui.Ctrl, ui.KeyC)
	tt.Key(ui.Ctrl, ui.KeyV)
	q.pump(t, tt, "paste save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if canvas.Revision != 3 || len(canvas.Nodes) != 3 {
		t.Fatalf("revision %d nodes %d", canvas.Revision, len(canvas.Nodes))
	}
	if canvas.Nodes[2].X <= canvas.Nodes[0].X {
		t.Fatalf("paste not offset: %+v", canvas.Nodes[2])
	}
}

func TestCanvasAlignSelectionIsOneRevision(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	ax, ay := canvasPoint(t, a, tt, "a")
	bx, by := canvasPoint(t, a, tt, "b")
	tt.Move(ax, ay)
	tt.ClickAt(ax, ay)
	tt.ClickAtWith(ui.Shift, bx, by)
	tt.Frame()
	if err := tt.Click(a.tr("canvas.alignLeft")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "align save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if canvas.Revision != 3 || canvas.Nodes[0].X != canvas.Nodes[1].X {
		t.Fatalf("align: revision %d nodes %+v", canvas.Revision, canvas.Nodes)
	}
}

func canvasNodeRect(t *testing.T, a *app, tt *ui.Tester, id string) (body, rect ui.Rect) {
	t.Helper()
	body, ok := tt.Find(a.tr("canvas.surface"))
	if !ok {
		t.Fatal("canvas surface not found")
	}
	rect, ok = a.cv.canvasGeom.nodeRects[id]
	if !ok {
		t.Fatalf("node %s not rendered", id)
	}
	return body, rect
}

func TestCanvasConnectAndStyleEdge(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	bodyA, rectA := canvasNodeRect(t, a, tt, "a")
	bodyB, rectB := canvasNodeRect(t, a, tt, "b")
	start := portPoint(rectA, "e")
	sx, sy := bodyA.X+start.X, bodyA.Y+start.Y
	tx, ty := bodyB.X+rectB.X+rectB.W/2, bodyB.Y+rectB.Y+rectB.H/2
	tt.Move(sx, sy)
	tt.Press(sx, sy)
	tt.Move(tx, ty)
	tt.Release(tx, ty)
	q.pump(t, tt, "edge save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	if len(a.cv.canvases["cv_1"].Edges) != 2 {
		t.Fatalf("edges %d", len(a.cv.canvases["cv_1"].Edges))
	}
	if err := tt.Click(a.tr("canvas.routeCurve")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "route save", func() bool { return len(fs.callsTo("canvas.apply")) == 2 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if canvas.Edges[1].Route != "curve" {
		t.Fatalf("route %q", canvas.Edges[1].Route)
	}
	if err := tt.Click(a.tr("canvas.edgeLabel")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("next step")
	tt.Key(0, ui.KeyEnter)
	q.pump(t, tt, "label save", func() bool { return len(fs.callsTo("canvas.apply")) == 3 && !a.cv.canvasPending })
	if got := a.cv.canvases["cv_1"].Edges[1].Label; got != "next step" {
		t.Fatalf("label %q", got)
	}
	if err := tt.Click(a.tr("canvas.dashed")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "dash save", func() bool { return len(fs.callsTo("canvas.apply")) == 4 && !a.cv.canvasPending })
	if !a.cv.canvases["cv_1"].Edges[1].Dashed {
		t.Fatal("edge not dashed")
	}
}

func TestCanvasDeleteNodeRemovesConnectedEdges(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	bx, by := canvasPoint(t, a, tt, "b")
	tt.Move(bx, by)
	tt.ClickAt(bx, by)
	tt.Key(0, ui.KeyDelete)
	q.pump(t, tt, "delete save", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if len(canvas.Nodes) != 1 || len(canvas.Edges) != 0 {
		t.Fatalf("delete: nodes %d edges %d", len(canvas.Nodes), len(canvas.Edges))
	}
}

func containerDoc() map[string]any {
	return map[string]any{
		"id": "cv_1", "title": "Containers", "revision": 1, "template_id": "blank_canvas", "updated_at": "2026-11-22T00:00:00Z",
		"nodes": []any{
			map[string]any{"id": "box", "kind": "container", "x": 0.0, "y": 0.0, "w": 400.0, "h": 300.0, "text": "Box", "parent": "", "pinned": false, "fontSize": 14.0, "style": map[string]any{"fill": "default", "border": "default", "text": "default"}},
			map[string]any{"id": "inside", "kind": "rect", "x": 50.0, "y": 50.0, "w": 100.0, "h": 50.0, "text": "Inside", "parent": "box", "pinned": false, "fontSize": 14.0, "style": map[string]any{"fill": "default", "border": "default", "text": "default"}},
			map[string]any{"id": "out", "kind": "rect", "x": 500.0, "y": 0.0, "w": 100.0, "h": 50.0, "text": "Out", "parent": "", "pinned": false, "fontSize": 14.0, "style": map[string]any{"fill": "default", "border": "default", "text": "default"}},
		},
		"edges": []any{},
	}
}

func TestCanvasContainerMovesChildrenAndReparents(t *testing.T) {
	a, tt, fs, q := openEditableCanvasWith(t, containerDoc())
	before := map[string]conversation.CanvasNode{}
	for _, node := range a.cv.canvases["cv_1"].Nodes {
		before[node.ID] = node
	}
	bx, by := canvasPoint(t, a, tt, "box")
	tt.Move(bx+120, by+60) // 容器空白处，避免按到子节点
	tt.Press(bx+120, by+60)
	tt.Move(bx+200, by+100)
	tt.Release(bx+200, by+100)
	q.pump(t, tt, "container move", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	var box, inside conversation.CanvasNode
	for _, node := range canvas.Nodes {
		if node.ID == "box" {
			box = node
		}
		if node.ID == "inside" {
			inside = node
		}
	}
	if box.X == before["box"].X || box.Y == before["box"].Y {
		t.Fatalf("container did not move: %+v", box)
	}
	if inside.X != before["inside"].X+(box.X-before["box"].X) || inside.Y != before["inside"].Y+(box.Y-before["box"].Y) || inside.Parent != "box" {
		t.Fatalf("child did not follow: %+v", inside)
	}

	tt.Frame()
	ix, iy := canvasPoint(t, a, tt, "inside")
	tt.Move(ix, iy)
	tt.Press(ix, iy)
	tt.Move(ix+700, iy)
	tt.Release(ix+700, iy)
	q.pump(t, tt, "reparent save", func() bool { return len(fs.callsTo("canvas.apply")) == 2 && !a.cv.canvasPending })
	for _, node := range a.cv.canvases["cv_1"].Nodes {
		if node.ID == "inside" && node.Parent != "" {
			t.Fatalf("child still parented: %+v", node)
		}
	}
}

func TestCanvasDeleteContainerCascadesChildren(t *testing.T) {
	doc := containerDoc()
	doc["edges"] = []any{
		map[string]any{"id": "e1", "from": "inside", "to": "out", "route": "straight", "arrow": "end", "dashed": false, "label": "", "style": map[string]any{"fill": "default", "border": "default", "text": "default"}},
	}
	a, tt, fs, q := openEditableCanvasWith(t, doc)
	bx, by := canvasPoint(t, a, tt, "box")
	tt.Move(bx+150, by+100)
	tt.ClickAt(bx+150, by+100)
	tt.Key(0, ui.KeyDelete)
	q.pump(t, tt, "container delete", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	canvas := a.cv.canvases["cv_1"]
	if len(canvas.Nodes) != 1 || canvas.Nodes[0].ID != "out" || len(canvas.Edges) != 0 {
		t.Fatalf("cascade delete: nodes %+v edges %+v", canvas.Nodes, canvas.Edges)
	}
}

func TestCanvasDragNodeIntoContainerSetsParent(t *testing.T) {
	a, tt, fs, q := openEditableCanvasWith(t, containerDoc())
	ox, oy := canvasPoint(t, a, tt, "out")
	bx, by := canvasPoint(t, a, tt, "box")
	tt.Move(ox, oy)
	tt.Press(ox, oy)
	tt.Move(bx, by)
	tt.Release(bx, by)
	q.pump(t, tt, "reparent in", func() bool { return len(fs.callsTo("canvas.apply")) == 1 && !a.cv.canvasPending })
	for _, node := range a.cv.canvases["cv_1"].Nodes {
		if node.ID == "out" && node.Parent != "box" {
			t.Fatalf("node not parented: %+v", node)
		}
	}
}

func addSecondCanvas(a *app) {
	a.cv.canvases["cv_2"] = conversation.Canvas{
		ID: "cv_2", Title: "Second canvas", Revision: 5,
		Nodes: []conversation.CanvasNode{{ID: "only", Kind: "rect", X: 10, Y: 10, W: 80, H: 40, Text: "Only", FontSize: 14}},
	}
	a.cv.canvasOrder = append(a.cv.canvasOrder, "cv_2")
}

func TestCanvasSwitcherRenamesAndDeletes(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	addSecondCanvas(a)
	tt.Frame()

	if err := tt.Click(a.tr("canvas.switchTo", "title", "Second canvas")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cv.canvasID != "cv_2" {
		t.Fatalf("switch to %q", a.cv.canvasID)
	}

	if err := tt.Click(a.tr("canvas.rename")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type(" renamed")
	if err := tt.Click(a.tr("canvas.save")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "rename", func() bool { return !a.cv.canvasDlgOpen })
	if got := a.cv.canvases["cv_2"].Title; got != "Second canvas renamed" {
		t.Fatalf("renamed to %q", got)
	}

	if err := tt.Click(a.tr("canvas.delete")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "delete", func() bool { return len(a.cv.canvasOrder) == 1 })
	if a.cv.canvasID != "cv_1" || len(a.cv.canvases) != 1 {
		t.Fatalf("after delete: current %q, %d canvases", a.cv.canvasID, len(a.cv.canvases))
	}
	if len(fs.callsTo("canvas.rename")) != 1 || len(fs.callsTo("canvas.delete")) != 1 {
		t.Fatalf("calls rename=%d delete=%d", len(fs.callsTo("canvas.rename")), len(fs.callsTo("canvas.delete")))
	}
}

func TestCanvasCreateFromShelf(t *testing.T) {
	a, tt, fs, q := openEditableCanvas(t)
	a.cv.canvasOpen = false
	tt.Frame()
	if err := tt.Click(a.tr("canvas.new")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(a.tr("canvas.create")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "create canvas", func() bool { return len(a.cv.canvasOrder) == 2 && !a.cv.canvasDlgOpen })
	if a.cv.canvasID == "" || len(a.cv.canvases) != 2 {
		t.Fatalf("create: current %q, %d canvases", a.cv.canvasID, len(a.cv.canvases))
	}
	if len(fs.callsTo("canvas.create")) != 1 {
		t.Fatal("create not sent")
	}
}

func TestCanvasDeleteLastShowsEmptyState(t *testing.T) {
	a, tt, _, q := openEditableCanvas(t)
	if err := tt.Click(a.tr("canvas.delete")); err != nil {
		t.Fatal(err)
	}
	q.pump(t, tt, "delete last", func() bool { return len(a.cv.canvasOrder) == 0 && a.cv.canvasID == "" })
	tt.Frame()
	if !tt.HasText(a.tr("canvas.noneOpen")) {
		t.Fatalf("empty state missing; texts %v", tt.Texts())
	}
	if !tt.HasText(a.tr("canvas.new")) {
		t.Fatal("new canvas button missing")
	}
}

func TestCanvasAgentEditHighlightsChangesForTwoSeconds(t *testing.T) {
	q := newQueue()
	a := newTestApp(t, q)
	ref := conversation.CanvasRef{ID: "cv_1", Title: "Flow", Revision: 2, ChangedNodes: []string{"stars"}}
	a.chat = conversation.State{
		Conversation: 1,
		Messages: []conversation.Message{{
			Key: "e1", Role: "tool", Done: true,
			Tool: &conversation.ToolCall{CallID: "c1", Name: "canvas_edit", Status: "ok", Canvas: &ref},
		}},
	}
	a.cv.canvasCalls = 0
	a.cv.canvases = map[string]conversation.Canvas{"cv_1": {
		ID: "cv_1", Title: "Flow", Revision: 2,
		Nodes: []conversation.CanvasNode{{ID: "stars", Kind: "rect", X: 10, Y: 10, W: 120, H: 60, Text: "Stars", FontSize: 14}},
	}}
	a.cv.canvasOrder = []string{"cv_1"}
	a.cv.canvasID, a.cv.canvasOpen = "cv_1", true
	a.syncCanvases()
	if !a.cv.canvasHighlight["stars"] || !a.cv.canvasHighlightPending {
		t.Fatalf("highlight not queued: %+v pending=%v", a.cv.canvasHighlight, a.cv.canvasHighlightPending)
	}
	tt := ui.NewTester(a.view, 1200, 900)
	tt.Frame()
	if a.cv.canvasHighlightPending || a.cv.canvasHighlightUntil.IsZero() {
		t.Fatal("highlight was not armed by the UI clock")
	}
	tt.Advance(2100 * time.Millisecond)
	tt.Frame()
	if a.cv.canvasHighlight != nil || !a.cv.canvasHighlightUntil.IsZero() {
		t.Fatal("highlight did not expire")
	}
}
