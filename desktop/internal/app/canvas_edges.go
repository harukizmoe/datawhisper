package app

// 连线绘制、命中测试与连接点。绘制与编辑共用同一组屏幕坐标，避免预览和落点不一致。

import (
	"math"

	"datawhisper/desktop/internal/conversation"
	"github.com/egoist/mygo/ui"
)

const portOffset float32 = 10

// portRects 是节点四条边外侧的连接点；与缩放手柄错开，避免抢同一次按下。
func portRects(node ui.Rect) map[string]ui.Rect {
	const size float32 = 12
	at := func(x, y float32) ui.Rect { return ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size} }
	return map[string]ui.Rect{
		"n": at(node.X+node.W/2, node.Y-portOffset),
		"e": at(node.X+node.W+portOffset, node.Y+node.H/2),
		"s": at(node.X+node.W/2, node.Y+node.H+portOffset),
		"w": at(node.X-portOffset, node.Y+node.H/2),
	}
}

func portPoint(node ui.Rect, port string) ui.Point {
	switch port {
	case "n":
		return ui.Point{X: node.X + node.W/2, Y: node.Y - portOffset}
	case "e":
		return ui.Point{X: node.X + node.W + portOffset, Y: node.Y + node.H/2}
	case "s":
		return ui.Point{X: node.X + node.W/2, Y: node.Y + node.H + portOffset}
	default:
		return ui.Point{X: node.X - portOffset, Y: node.Y + node.H/2}
	}
}

func portAt(canvas conversation.Canvas, g canvasGeom, x, y float32) (string, string, ui.Point, bool) {
	for i := len(canvas.Nodes) - 1; i >= 0; i-- {
		node := canvas.Nodes[i]
		rect, ok := g.nodeRects[node.ID]
		if !ok {
			continue
		}
		for name, hit := range portRects(rect) {
			if pointInRect(hit, x, y) {
				return node.ID, name, portPoint(rect, name), true
			}
		}
	}
	return "", "", ui.Point{}, false
}

func anchorPoint(rect ui.Rect, toward ui.Point) ui.Point {
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	dx, dy := toward.X-cx, toward.Y-cy
	if dx == 0 && dy == 0 {
		return ui.Point{X: cx, Y: cy}
	}
	scale := float32(math.Inf(1))
	if dx != 0 {
		scale = minF(scale, (rect.W/2)/float32(math.Abs(float64(dx))))
	}
	if dy != 0 {
		scale = minF(scale, (rect.H/2)/float32(math.Abs(float64(dy))))
	}
	return ui.Point{X: cx + dx*scale, Y: cy + dy*scale}
}

// edgePoints 返回连线在屏幕上的折线点；曲线在命中测试时也转成折线近似。
func edgePoints(edge conversation.CanvasEdge, g canvasGeom) []ui.Point {
	from, okFrom := g.nodeRects[edge.From]
	to, okTo := g.nodeRects[edge.To]
	if !okFrom || !okTo {
		return nil
	}
	fromCenter := ui.Point{X: from.X + from.W/2, Y: from.Y + from.H/2}
	toCenter := ui.Point{X: to.X + to.W/2, Y: to.Y + to.H/2}
	start := anchorPoint(from, toCenter)
	end := anchorPoint(to, fromCenter)
	switch edge.Route {
	case "orthogonal":
		if math.Abs(float64(end.X-start.X)) >= math.Abs(float64(end.Y-start.Y)) {
			mid := (start.X + end.X) / 2
			return []ui.Point{start, {X: mid, Y: start.Y}, {X: mid, Y: end.Y}, end}
		}
		mid := (start.Y + end.Y) / 2
		return []ui.Point{start, {X: start.X, Y: mid}, {X: end.X, Y: mid}, end}
	case "curve":
		points := make([]ui.Point, 0, 17)
		c1 := ui.Point{X: start.X + (end.X-start.X)*0.4, Y: start.Y}
		c2 := ui.Point{X: end.X - (end.X-start.X)*0.4, Y: end.Y}
		for i := 0; i <= 16; i++ {
			t := float32(i) / 16
			u := 1 - t
			points = append(points, ui.Point{
				X: u*u*u*start.X + 3*u*u*t*c1.X + 3*u*t*t*c2.X + t*t*t*end.X,
				Y: u*u*u*start.Y + 3*u*u*t*c1.Y + 3*u*t*t*c2.Y + t*t*t*end.Y,
			})
		}
		return points
	default:
		return []ui.Point{start, end}
	}
}

func drawCanvasEdge(p *ui.Painter, edge conversation.CanvasEdge, g canvasGeom, t *ui.Theme, selected bool) {
	points := edgePoints(edge, g)
	if len(points) < 2 {
		return
	}
	width := float32(1.4)
	if selected {
		width = 2.4
	} else if edge.Style.Border != "" && edge.Style.Border != "default" {
		width = 1.8
	}
	color := t.TextMuted
	if selected {
		color = t.Accent
	} else if edge.Style.Border != "" && edge.Style.Border != "default" {
		color = roleColor(edge.Style.Border, t)
	}
	var path ui.Path
	path.MoveTo(points[0].X, points[0].Y)
	for _, point := range points[1:] {
		path.LineTo(point.X, point.Y)
	}
	if edge.Dashed {
		path.Dash(0, 6, 4)
	}
	p.StrokePath(&path, width, color)
	if edge.Label != "" && g.scale > 0.25 {
		mid := points[len(points)/2]
		p.Text(mid.X+4, mid.Y-4, edge.Label, clampF(11*g.scale, 8, 13), color)
	}
	if edge.Arrow == "end" || edge.Arrow == "both" {
		drawArrow(p, points[len(points)-2], points[len(points)-1], color)
	}
	if edge.Arrow == "both" {
		drawArrow(p, points[1], points[0], color)
	}
}

func drawArrow(p *ui.Painter, from, to ui.Point, color ui.Color) {
	var path ui.Path
	appendArrow(&path, from, to)
	p.FillPath(&path, color)
}

// appendArrow 把箭头三角形追加进 path；拖动时同色箭头共用一个 fill。
func appendArrow(path *ui.Path, from, to ui.Point) {
	angle := math.Atan2(float64(to.Y-from.Y), float64(to.X-from.X))
	const size = 9.0
	left := ui.Point{X: to.X - float32(size*math.Cos(angle-0.4)), Y: to.Y - float32(size*math.Sin(angle-0.4))}
	right := ui.Point{X: to.X - float32(size*math.Cos(angle+0.4)), Y: to.Y - float32(size*math.Sin(angle+0.4))}
	path.MoveTo(to.X, to.Y).LineTo(left.X, left.Y).LineTo(right.X, right.Y).Close()
}

func edgeAt(canvas conversation.Canvas, g canvasGeom, x, y float32) (conversation.CanvasEdge, bool) {
	for i := len(canvas.Edges) - 1; i >= 0; i-- {
		points := edgePoints(canvas.Edges[i], g)
		for j := 1; j < len(points); j++ {
			if distanceToSegment(x, y, points[j-1], points[j]) <= 6 {
				return canvas.Edges[i], true
			}
		}
	}
	return conversation.CanvasEdge{}, false
}

func distanceToSegment(x, y float32, a, b ui.Point) float32 {
	dx, dy := b.X-a.X, b.Y-a.Y
	if dx == 0 && dy == 0 {
		return float32(math.Hypot(float64(x-a.X), float64(y-a.Y)))
	}
	t := ((x-a.X)*dx + (y-a.Y)*dy) / (dx*dx + dy*dy)
	t = clampF(t, 0, 1)
	return float32(math.Hypot(float64(x-(a.X+t*dx)), float64(y-(a.Y+t*dy))))
}
