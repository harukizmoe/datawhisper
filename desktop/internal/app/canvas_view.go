package app

// 原生画布的只读展示：对话里的画布卡片、缩略图与全屏弹窗。
// 第一阶段只画文档，不接收编辑；绘制代码与文档坐标解耦，后续编辑沿用同一套渲染。

import (
	"context"
	"math"
	"strings"
	"time"

	"datawhisper/desktop/internal/conversation"
	"datawhisper/desktop/internal/icons"
	"github.com/egoist/mygo/ui"
)

// finishedCanvasCalls 数出已经完成的画布工具调用。它变了就说明画布文档可能变了。
func finishedCanvasCalls(messages []conversation.Message) int {
	n := 0
	for _, m := range messages {
		if m.Tool != nil && m.Done && (m.Tool.Name == "canvas_create" || m.Tool.Name == "canvas_get" || m.Tool.Name == "canvas_edit") {
			n++
		}
	}
	return n
}

// latestCanvasChange 取最近一次 canvas_edit 返回的变更 id，供弹窗短暂高亮。
func latestCanvasChange(messages []conversation.Message) map[string]bool {
	for i := len(messages) - 1; i >= 0; i-- {
		tool := messages[i].Tool
		if tool == nil || !messages[i].Done || tool.Name != "canvas_edit" || tool.Canvas == nil {
			continue
		}
		out := map[string]bool{}
		for _, id := range tool.Canvas.ChangedNodes {
			out[id] = true
		}
		for _, id := range tool.Canvas.ChangedEdges {
			out[id] = true
		}
		return out
	}
	return nil
}

// syncCanvases 在聊天状态更新后检查画布是否该重新读取。切换会话时 canvasCalls 复位成 -1，
// 因此即使还没跑过画布工具，也会读取一次已有的画布。
func (a *app) syncCanvases() {
	// 本地有未提交的手势或文字时，订阅/工具结果不能覆盖正在编辑的视图。
	if a.cv.canvasPending || a.cv.canvasDrag != nil || a.cv.canvasEditing != "" {
		return
	}
	if n := finishedCanvasCalls(a.chat.Messages); n != a.cv.canvasCalls {
		// 只有会话里新增的画布工具调用才触发高亮；首次加载历史不闪。
		if a.cv.canvasCalls >= 0 && n > a.cv.canvasCalls {
			if changed := latestCanvasChange(a.chat.Messages); len(changed) > 0 {
				a.cv.canvasHighlight = changed
				a.cv.canvasHighlightPending = true
			}
		}
		a.cv.canvasCalls = n
		a.loadCanvases()
	}
}

func (a *app) loadCanvases() {
	client, conv := a.client, a.conv
	if client == nil || conv == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := client.Canvases(ctx, conv)
		a.post(func() {
			if client != a.client || a.conv != conv || err != nil {
				return
			}
			canvases := make(map[string]conversation.Canvas, len(list))
			order := make([]string, 0, len(list))
			for _, item := range list {
				canvas := canvasFromService(item)
				canvases[canvas.ID] = canvas
				order = append(order, canvas.ID)
			}
			a.cv.canvases = canvases
			a.cv.canvasOrder = order
			if a.cv.canvasID != "" {
				if _, ok := canvases[a.cv.canvasID]; !ok {
					a.cv.canvasID = ""
					if len(order) > 0 {
						a.cv.canvasID = order[0]
					}
				}
			}
		})
	}()
}

// openCanvas 打开只读画布弹窗；文档还没到达时也先记下 id，等下一次状态更新。
func (a *app) openCanvas(ref conversation.CanvasRef) {
	a.cv.canvasID = ref.ID
	a.cv.canvasOpen = true
	a.cv.canvasSel, a.cv.canvasEditing, a.cv.canvasDraft = nil, "", ""
	a.cv.canvasEdgeSel, a.cv.canvasEdgeEditing, a.cv.canvasEdgeDraft, a.cv.canvasConnect = "", false, "", nil
	a.cv.canvasDrag, a.cv.canvasMarquee, a.cv.canvasErr = nil, nil, ""
	a.cv.canvasHighlight, a.cv.canvasHighlightPending, a.cv.canvasHighlightUntil = nil, false, time.Time{}
}

// canvasCard 是对话工具结果下方的画布卡片：标题、缩略图与打开入口。
func (a *app) canvasCard(c *ui.Context, ref conversation.CanvasRef) {
	t := c.Theme()
	tok := a.tokens().Tok
	title := strings.TrimSpace(ref.Title)
	if title == "" {
		title = a.tr("canvas.untitled")
	}
	canvas, ok := a.cv.canvases[ref.ID]
	ui.Column(c).Radius(radiusCard).Background(tok.Card).BorderWidth(1).BorderColor(tok.CardBorder).Clip().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 12).Children(func() {
			ui.Icon(c, icons.Chart).TextColor(t.Accent)
			a.buffer(ui.Text(c, title)).Bold().SingleLine().Grow(1).MinWidth(0).Tooltip(title)
			if ui.Button(c, a.tr("canvas.open")).FontSize(a.fs(textCaption)).Clicked() {
				a.openCanvas(ref)
			}
		})
		preview := ui.Column(c).Height(170).Clip().Background(t.Background)
		if !ok {
			preview.Children(func() {
				ui.Spacer(c)
				ui.Text(c, a.tr("canvas.loading")).FontSize(a.fs(textCaption)).TextColor(t.TextMuted)
			})
		} else if len(canvas.Nodes) == 0 {
			preview.Children(func() {
				ui.Spacer(c)
				ui.Text(c, a.tr("canvas.empty")).FontSize(a.fs(textCaption)).TextColor(t.TextMuted)
			})
		} else {
			preview.Draw(func(p *ui.Painter, r ui.Rect) {
				drawCanvas(p, r, canvas, t, 8)
			})
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(7, 12).Children(func() {
			ui.Text(c, a.tr("canvas.meta", "nodes", itoa(len(canvas.Nodes)), "edges", itoa(len(canvas.Edges)), "revision", itoa(ref.Revision))).
				FontSize(a.fs(textCaption)).TextColor(t.TextMuted).SingleLine()
		})
	})
}

// canvasModal 是全屏画布：标题、样式条、可编辑的绘制区与错误提示。
func (a *app) canvasModal(c *ui.Context, t *ui.Theme) {
	if !a.cv.canvasOpen {
		return
	}
	canvas, ok := a.cv.canvases[a.cv.canvasID]
	title := canvas.Title
	if title == "" {
		title = a.tr("canvas.untitled")
	}
	width := a.contentWidth() * 0.9
	if width < 720 {
		width = 720
	}
	height := clampF(a.contentWidth()*0.55, 420, 760)
	ui.Modal(c, &a.cv.canvasOpen, func() {
		ui.Column(c).Width(width).Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Chart).TextColor(t.Accent)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					a.canvasSwitcher(c, t, title)
				})
				ui.Text(c, a.tr("canvas.revision", "revision", itoa(canvas.Revision))).FontSize(a.fs(textCaption)).TextColor(t.TextMuted)
				ui.PopoverMenuButton(c, a.tr("canvas.export"), func(m *ui.Menu) {
					if m.Item(a.tr("canvas.exportPNG")).Chosen() {
						a.exportCanvas("png")
					}
					if m.Item(a.tr("canvas.exportSVG")).Chosen() {
						a.exportCanvas("svg")
					}
				}).Tooltip(a.tr("canvas.exportTip"))
				if iconButton(c, icons.Close, a.tr("chat.close")).Clicked() {
					a.cv.canvasOpen = false
				}
			})
			if a.cv.canvasErr != "" {
				ui.Text(c, a.cv.canvasErr).FontSize(a.fs(textCaption)).TextColor(t.Danger)
			}
			a.canvasStyleBar(c, t)
			body := ui.Column(c).Height(height).Clip().Background(t.Background).BorderWidth(1).BorderColor(t.Border).Label(a.tr("canvas.surface")).Focusable().FocusRing(false)
			if a.cv.canvasEditing == "" && !a.cv.canvasEdgeEditing {
				body.Focus()
			}
			switch {
			case !ok:
				body.Children(func() {
					ui.Spacer(c)
					ui.Text(c, a.tr("canvas.noneOpen")).TextColor(t.TextMuted)
					if ui.Button(c, a.tr("canvas.new")).Clicked() {
						a.openCanvasDialog("new")
					}
					ui.Spacer(c)
				})
			case len(canvas.Nodes) == 0:
				body.Children(func() {
					ui.Spacer(c)
					ui.Text(c, a.tr("canvas.empty")).TextColor(t.TextMuted)
				})
			default:
				highlight := map[string]bool(nil)
				if a.cv.canvasHighlightPending {
					a.cv.canvasHighlightUntil = c.Now().Add(2 * time.Second)
					a.cv.canvasHighlightPending = false
				}
				if !a.cv.canvasHighlightUntil.IsZero() {
					if left := a.cv.canvasHighlightUntil.Sub(c.Now()); left > 0 {
						highlight = a.cv.canvasHighlight
						c.After(left)
					} else {
						a.cv.canvasHighlight, a.cv.canvasHighlightUntil = nil, time.Time{}
					}
				}
				body.Draw(func(p *ui.Painter, r ui.Rect) {
					geom := canvasGeometry(r, canvas, 24)
					if a.cv.canvasDrag != nil && a.cv.canvasGeom.ok {
						geom = a.cv.canvasGeom.withNodes(canvas)
					}
					a.cv.canvasGeom = geom
					drawCanvasScene(p, canvas, t, geom, a.cv.canvasSel, a.cv.canvasEdgeSel, highlight, a.cv.canvasDrag != nil)
					if a.cv.canvasMarquee != nil {
						p.Fill(*a.cv.canvasMarquee, t.Accent.Alpha(0.08), 0)
						p.Stroke(*a.cv.canvasMarquee, t.Accent, 0, 1)
					}
					if a.cv.canvasConnect != nil {
						if rect, ok := geom.nodeRects[a.cv.canvasConnect.from]; ok {
							start := portPoint(rect, a.cv.canvasConnect.port)
							p.Line(start.X, start.Y, a.cv.canvasConnect.x, a.cv.canvasConnect.y, 1.5, t.Accent)
						}
					}
				})
				body.HandleInput(a.canvasInput)
				if a.cv.canvasEditing != "" {
					a.canvasTextOverlay(c, t)
				}
				if a.cv.canvasEdgeEditing {
					a.canvasEdgeTextOverlay(c, t)
				}
			}
		})
	})
}

// drawCanvas 把文档按内容边界等比缩放后画进 r（缩略图用）。
func drawCanvas(p *ui.Painter, r ui.Rect, canvas conversation.Canvas, t *ui.Theme, padding float32) {
	drawCanvasScene(p, canvas, t, canvasGeometry(r, canvas, padding), nil, "", nil, false)
}

// drawCanvasScene 用给定的几何画连线与节点；选中框与手柄单独画在最上层。
func drawCanvasScene(p *ui.Painter, canvas conversation.Canvas, t *ui.Theme, g canvasGeom, selected map[string]bool, selectedEdge string, highlight map[string]bool, fast bool) {
	if !g.ok {
		return
	}
	byID := make(map[string]conversation.CanvasNode, len(canvas.Nodes))
	for _, node := range canvas.Nodes {
		byID[node.ID] = node
	}
	// 先画连线，节点覆盖在端点上。拖动时把同色实线合并成一条路径，减少光栅化调用。
	if fast {
		var lines, arrows ui.Path
		for _, edge := range canvas.Edges {
			if edge.ID == selectedEdge || highlight[edge.ID] || edge.Dashed || edge.Label != "" || edge.Style.Border != "" && edge.Style.Border != "default" {
				drawCanvasEdge(p, edge, g, t, false)
				continue
			}
			points := edgePoints(edge, g)
			if len(points) < 2 {
				continue
			}
			lines.MoveTo(points[0].X, points[0].Y)
			for _, point := range points[1:] {
				lines.LineTo(point.X, point.Y)
			}
			if edge.Arrow == "end" || edge.Arrow == "both" {
				appendArrow(&arrows, points[len(points)-2], points[len(points)-1])
			}
			if edge.Arrow == "both" {
				appendArrow(&arrows, points[1], points[0])
			}
		}
		p.StrokePath(&lines, 1.4, t.TextMuted)
		p.FillPath(&arrows, t.TextMuted)
	} else {
		for _, edge := range canvas.Edges {
			drawCanvasEdge(p, edge, g, t, edge.ID == selectedEdge || highlight[edge.ID])
		}
	}
	type rectKey struct {
		fill, border ui.Color
	}
	type rectGroup struct {
		fill, border ui.Color
		path         ui.Path
	}
	groups := map[rectKey]*rectGroup{}
	batched := map[string]bool{}
	if fast {
		for _, node := range canvas.Nodes {
			rect, ok := g.nodeRects[node.ID]
			if !ok || rect.W < 2 || rect.H < 2 || node.Kind != "rect" || highlight[node.ID] {
				continue
			}
			fill, border := canvasColors(node.Style, t)
			key := rectKey{fill: fill, border: border}
			group := groups[key]
			if group == nil {
				group = &rectGroup{fill: fill, border: border}
				groups[key] = group
			}
			path := &group.path
			path.MoveTo(rect.X, rect.Y).LineTo(rect.X+rect.W, rect.Y).LineTo(rect.X+rect.W, rect.Y+rect.H).LineTo(rect.X, rect.Y+rect.H).Close()
			batched[node.ID] = true
		}
		for _, group := range groups {
			p.FillPath(&group.path, group.fill)
			p.StrokePath(&group.path, 1, group.border)
		}
	}
	for _, node := range canvas.Nodes {
		rect, ok := g.nodeRects[node.ID]
		if !ok || rect.W < 2 || rect.H < 2 || batched[node.ID] {
			continue
		}
		fill, border := canvasColors(node.Style, t)
		switch node.Kind {
		case "ellipse":
			p.Fill(rect, fill, minF(rect.W, rect.H)/2)
			p.Stroke(rect, border, minF(rect.W, rect.H)/2, 1)
		case "diamond":
			var path ui.Path
			path.MoveTo(rect.X+rect.W/2, rect.Y).LineTo(rect.X+rect.W, rect.Y+rect.H/2).LineTo(rect.X+rect.W/2, rect.Y+rect.H).LineTo(rect.X, rect.Y+rect.H/2).Close()
			p.FillPath(&path, fill)
			p.StrokePath(&path, 1, border)
		default:
			radius := radiusCard * g.scale
			if node.Kind == "rect" {
				radius = 2
			}
			p.Fill(rect, fill, radius)
			p.Stroke(rect, border, radius, 1)
		}
		if highlight[node.ID] {
			p.Stroke(rect, t.Accent, radiusCard*g.scale, 3)
		}
		if node.Text != "" && g.scale > 0.5 {
			drawCanvasNodeText(p, rect, node, g.scale, t)
		}
	}
	if fast && g.scale > 0.5 {
		for _, node := range canvas.Nodes {
			if !batched[node.ID] {
				continue
			}
			if rect, ok := g.nodeRects[node.ID]; ok && node.Text != "" {
				drawCanvasNodeText(p, rect, node, g.scale, t)
			}
		}
	}
	// 连接点画在节点与选中框上层，方便从任意节点起笔。
	for _, node := range canvas.Nodes {
		if rect, ok := g.nodeRects[node.ID]; ok && selected[node.ID] {
			for _, port := range portRects(rect) {
				p.Fill(port, t.Background, port.W/2)
				p.Stroke(port, t.Accent, port.W/2, 1)
			}
		}
	}
	if len(selected) == 1 {
		for id := range selected {
			if rect, ok := g.nodeRects[id]; ok {
				drawCanvasSelection(p, rect, t, true)
			}
		}
	} else {
		for id := range selected {
			if rect, ok := g.nodeRects[id]; ok {
				drawCanvasSelection(p, rect, t, false)
			}
		}
	}
}

func drawCanvasNodeText(p *ui.Painter, rect ui.Rect, node conversation.CanvasNode, scale float32, t *ui.Theme) {
	size := float32(node.FontSize)
	if size <= 0 {
		size = 14
	}
	size = clampF(size*scale, 6, 24)
	lineHeight := size * 1.3
	x := rect.X + 7*scale
	y := rect.Y + size + 6*scale
	lines := wrapCanvasText(node.Text, rect.W-14*scale, size)
	for _, line := range lines {
		if y > rect.Y+rect.H-size/2 {
			break
		}
		p.Text(x, y, line, size, textColor(node.Style, t))
		y += lineHeight
	}
}

// wrapCanvasText 按字号粗略断行；CJK 字符按一个字号宽，其余按半宽。
func wrapCanvasText(text string, width, size float32) []string {
	if width <= 0 || size <= 0 {
		return nil
	}
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		line, used := "", float32(0)
		for _, r := range raw {
			advance := size * 0.55
			if r > 0x2e80 {
				advance = size
			}
			if used+advance > width && line != "" {
				out = append(out, line)
				line, used = "", 0
			}
			line += string(r)
			used += advance
		}
		out = append(out, line)
	}
	return out
}

func drawCanvasSelection(p *ui.Painter, rect ui.Rect, t *ui.Theme, handles bool) {
	p.Stroke(rect, t.Accent, 2, 1.5)
	if !handles {
		return
	}
	handleFill := t.Background
	for _, handle := range handleRects(rect) {
		p.Fill(handle, handleFill, 0)
		p.Stroke(handle, t.Accent, 0, 1)
	}
}

func roleColor(role string, t *ui.Theme) ui.Color {
	switch role {
	case "accent":
		return t.Accent
	case "success":
		return t.Success
	case "warning":
		return t.Warning
	case "danger":
		return t.Danger
	case "muted":
		return t.TextMuted
	default:
		return t.Border
	}
}

func canvasColors(style conversation.CanvasStyle, t *ui.Theme) (ui.Color, ui.Color) {
	fillRole := func(role string) ui.Color {
		switch role {
		case "accent":
			return t.Accent
		case "success":
			return t.Success
		case "warning":
			return t.Warning
		case "danger":
			return t.Danger
		case "muted":
			return t.TextMuted
		default:
			return t.Surface
		}
	}
	borderRole := func(role string) ui.Color {
		switch role {
		case "accent", "success", "warning", "danger", "muted":
			return fillRole(role)
		default:
			return t.Border
		}
	}
	fill := fillRole(style.Fill)
	if style.Fill == "default" || style.Fill == "" {
		fill = t.Surface
	} else {
		fill = fill.Alpha(0.18)
	}
	return fill, borderRole(style.Border)
}

func textColor(style conversation.CanvasStyle, t *ui.Theme) ui.Color {
	switch style.Text {
	case "accent":
		return t.Accent
	case "success":
		return t.Success
	case "warning":
		return t.Warning
	case "danger":
		return t.Danger
	case "muted":
		return t.TextMuted
	default:
		return t.Text
	}
}

func truncateText(text string, width, size float32) string {
	// 粗略估算：CJK 按一个字号宽，ASCII 按 0.55；只用于缩略/弹窗，编辑阶段会换成真正的排版。
	runes := []rune(strings.ReplaceAll(text, "\n", " "))
	max := float32(math.Max(1, float64(width-12)))
	used := float32(0)
	for i, r := range runes {
		advance := size * 0.55
		if r > 0x2e80 {
			advance = size
		}
		if used+advance > max {
			return string(runes[:i]) + "…"
		}
		used += advance
	}
	return string(runes)
}

func isFiniteRect(minX, minY, maxX, maxY float64) bool {
	return !math.IsNaN(minX) && !math.IsNaN(minY) && !math.IsNaN(maxX) && !math.IsNaN(maxY) && !math.IsInf(minX, 0) && !math.IsInf(maxX, 0)
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var digits [20]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		i--
		digits[i] = '-'
	}
	return string(digits[i:])
}
