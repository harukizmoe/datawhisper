package app

// 画布导出：固定的白底浅色主题，PNG 用标准库栅格化，SVG 直接由文档生成。
// 导出是纯客户端动作：不改文档、不产生 revision，也不依赖当前应用主题。

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"datawhisper/desktop/internal/conversation"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const canvasExportPadding = 24

type exportPalette struct {
	fill, stroke, text string
}

func exportColors(style conversation.CanvasStyle) exportPalette {
	pick := func(role string) exportPalette {
		switch role {
		case "accent":
			return exportPalette{"#DBEAFE", "#2563EB", "#1D4ED8"}
		case "success":
			return exportPalette{"#DCFCE7", "#16A34A", "#15803D"}
		case "warning":
			return exportPalette{"#FEF3C7", "#D97706", "#B45309"}
		case "danger":
			return exportPalette{"#FEE2E2", "#DC2626", "#B91C1C"}
		case "muted":
			return exportPalette{"#F1F5F9", "#64748B", "#475569"}
		default:
			return exportPalette{"#FFFFFF", "#CBD5E1", "#0F172A"}
		}
	}
	palette := pick(style.Fill)
	if style.Border != "" && style.Border != "default" {
		palette.stroke = pick(style.Border).stroke
	} else {
		palette.stroke = "#CBD5E1"
	}
	if style.Text != "" && style.Text != "default" {
		palette.text = pick(style.Text).text
	}
	return palette
}

func canvasBounds(canvas conversation.Canvas) (minX, minY, maxX, maxY float64, ok bool) {
	if len(canvas.Nodes) == 0 {
		return 0, 0, 0, 0, false
	}
	minX, minY = math.Inf(1), math.Inf(1)
	maxX, maxY = math.Inf(-1), math.Inf(-1)
	for _, node := range canvas.Nodes {
		minX = math.Min(minX, node.X)
		minY = math.Min(minY, node.Y)
		maxX = math.Max(maxX, node.X+node.W)
		maxY = math.Max(maxY, node.Y+node.H)
	}
	if !isFiniteRect(minX, minY, maxX, maxY) || maxX <= minX || maxY <= minY {
		return 0, 0, 0, 0, false
	}
	return minX, minY, maxX, maxY, true
}

// canvasFileName 清理标题里的路径分隔符与保留字符，并保证有扩展名。
func canvasFileName(title, ext string) string {
	name := strings.TrimSpace(title)
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	name = replacer.Replace(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		name = "canvas"
	}
	runes := []rune(name)
	if len(runes) > 80 {
		name = string(runes[:80])
	}
	return name + "." + ext
}

type exportPoint struct{ X, Y float64 }

func exportAnchor(node conversation.CanvasNode, toward exportPoint) exportPoint {
	cx, cy := node.X+node.W/2, node.Y+node.H/2
	dx, dy := toward.X-cx, toward.Y-cy
	if dx == 0 && dy == 0 {
		return exportPoint{cx, cy}
	}
	scale := math.Inf(1)
	if dx != 0 {
		scale = math.Min(scale, (node.W/2)/math.Abs(dx))
	}
	if dy != 0 {
		scale = math.Min(scale, (node.H/2)/math.Abs(dy))
	}
	return exportPoint{cx + dx*scale, cy + dy*scale}
}

func exportEdgePoints(edge conversation.CanvasEdge, byID map[string]conversation.CanvasNode) ([]exportPoint, string) {
	from, okFrom := byID[edge.From]
	to, okTo := byID[edge.To]
	if !okFrom || !okTo {
		return nil, ""
	}
	fromCenter := exportPoint{from.X + from.W/2, from.Y + from.H/2}
	toCenter := exportPoint{to.X + to.W/2, to.Y + to.H/2}
	start := exportAnchor(from, toCenter)
	end := exportAnchor(to, fromCenter)
	switch edge.Route {
	case "orthogonal":
		if math.Abs(end.X-start.X) >= math.Abs(end.Y-start.Y) {
			mid := (start.X + end.X) / 2
			return []exportPoint{start, {mid, start.Y}, {mid, end.Y}, end}, ""
		}
		mid := (start.Y + end.Y) / 2
		return []exportPoint{start, {start.X, mid}, {end.X, mid}, end}, ""
	case "curve":
		c1 := exportPoint{start.X + (end.X-start.X)*0.4, start.Y}
		c2 := exportPoint{end.X - (end.X-start.X)*0.4, end.Y}
		d := fmt.Sprintf("M %.1f %.1f C %.1f %.1f %.1f %.1f %.1f %.1f", start.X, start.Y, c1.X, c1.Y, c2.X, c2.Y, end.X, end.Y)
		return []exportPoint{start, end}, d
	default:
		return []exportPoint{start, end}, ""
	}
}

func wrapExportText(text string, width, fontSize float64) []string {
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		line, used := "", 0.0
		for _, r := range raw {
			advance := fontSize * 0.55
			if r > 0x2e80 {
				advance = fontSize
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

// exportCanvasSVG 生成白底、浅色主题的 SVG；所有文本都转义，不包含脚本或外部引用。
func exportCanvasSVG(canvas conversation.Canvas) ([]byte, error) {
	minX, minY, maxX, maxY, ok := canvasBounds(canvas)
	if !ok {
		return nil, fmt.Errorf("canvas is empty")
	}
	width := maxX - minX + 2*canvasExportPadding
	height := maxY - minY + 2*canvasExportPadding
	offX, offY := canvasExportPadding-minX, canvasExportPadding-minY
	var b strings.Builder
	fmt.Fprintf(&b, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	fmt.Fprintf(&b, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%.0f\" height=\"%.0f\" viewBox=\"0 0 %.0f %.0f\">\n", width, height, width, height)
	fmt.Fprintf(&b, "  <title>%s</title>\n", escapeXML(canvas.Title))
	fmt.Fprintf(&b, "  <rect width=\"100%%\" height=\"100%%\" fill=\"#FFFFFF\"/>\n")
	byID := map[string]conversation.CanvasNode{}
	for _, node := range canvas.Nodes {
		byID[node.ID] = node
	}
	for _, edge := range canvas.Edges {
		points, curve := exportEdgePoints(edge, byID)
		if len(points) == 0 {
			continue
		}
		stroke := exportColors(edge.Style).stroke
		fmt.Fprintf(&b, "  <g fill=\"none\" stroke=\"%s\" stroke-width=\"1.6\"", stroke)
		if edge.Dashed {
			b.WriteString(" stroke-dasharray=\"6 4\"")
		}
		b.WriteString(">\n")
		if curve != "" {
			fmt.Fprintf(&b, "    <path d=\"%s\"/>\n", curve)
		} else {
			b.WriteString("    <path d=\"")
			for i, point := range points {
				if i == 0 {
					fmt.Fprintf(&b, "M %.1f %.1f", point.X+offX, point.Y+offY)
				} else {
					fmt.Fprintf(&b, " L %.1f %.1f", point.X+offX, point.Y+offY)
				}
			}
			b.WriteString("\"/>\n")
		}
		b.WriteString("  </g>\n")
		if edge.Arrow == "end" || edge.Arrow == "both" {
			b.WriteString(arrowSVG(points[len(points)-2], points[len(points)-1], offX, offY, stroke, 9))
		}
		if edge.Arrow == "both" {
			b.WriteString(arrowSVG(points[1], points[0], offX, offY, stroke, 9))
		}
		if edge.Label != "" {
			mid := points[len(points)/2]
			fmt.Fprintf(&b, "  <text x=\"%.1f\" y=\"%.1f\" font-family=\"sans-serif\" font-size=\"11\" fill=\"#475569\">%s</text>\n",
				mid.X+offX+4, mid.Y+offY-4, escapeXML(edge.Label))
		}
	}
	for _, node := range canvas.Nodes {
		palette := exportColors(node.Style)
		x, y := node.X+offX, node.Y+offY
		fmt.Fprintf(&b, "  <g>\n")
		switch node.Kind {
		case "ellipse":
			fmt.Fprintf(&b, "    <ellipse cx=\"%.1f\" cy=\"%.1f\" rx=\"%.1f\" ry=\"%.1f\" fill=\"%s\" stroke=\"%s\" stroke-width=\"1.4\"/>\n",
				x+node.W/2, y+node.H/2, node.W/2, node.H/2, palette.fill, palette.stroke)
		case "diamond":
			fmt.Fprintf(&b, "    <polygon points=\"%.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f\" fill=\"%s\" stroke=\"%s\" stroke-width=\"1.4\"/>\n",
				x+node.W/2, y, x+node.W, y+node.H/2, x+node.W/2, y+node.H, x, y+node.H/2, palette.fill, palette.stroke)
		default:
			radius := 8.0
			if node.Kind == "rect" || node.Kind == "text" || node.Kind == "note" || node.Kind == "container" {
				radius = 2
			}
			fmt.Fprintf(&b, "    <rect x=\"%.1f\" y=\"%.1f\" width=\"%.1f\" height=\"%.1f\" rx=\"%.1f\" fill=\"%s\" stroke=\"%s\" stroke-width=\"1.4\"/>\n",
				x, y, node.W, node.H, radius, palette.fill, palette.stroke)
		}
		if node.Text != "" {
			fontSize := node.FontSize
			if fontSize <= 0 {
				fontSize = 14
			}
			lines := wrapExportText(node.Text, node.W-14, fontSize)
			for i, line := range lines {
				fmt.Fprintf(&b, "    <text x=\"%.1f\" y=\"%.1f\" font-family=\"sans-serif\" font-size=\"%.0f\" fill=\"%s\">%s</text>\n",
					x+7, y+fontSize+6+float64(i)*fontSize*1.3, fontSize, palette.text, escapeXML(line))
			}
		}
		b.WriteString("  </g>\n")
	}
	b.WriteString("</svg>\n")
	return []byte(b.String()), nil
}

func escapeXML(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func arrowSVG(from, to exportPoint, offX, offY float64, fill string, size float64) string {
	angle := math.Atan2(to.Y-from.Y, to.X-from.X)
	left := exportPoint{to.X - size*math.Cos(angle-0.4), to.Y - size*math.Sin(angle-0.4)}
	right := exportPoint{to.X - size*math.Cos(angle+0.4), to.Y - size*math.Sin(angle+0.4)}
	return fmt.Sprintf("  <polygon points=\"%.1f,%.1f %.1f,%.1f %.1f,%.1f\" fill=\"%s\"/>\n",
		to.X+offX, to.Y+offY, left.X+offX, left.Y+offY, right.X+offX, right.Y+offY, fill)
}

// exportCanvasPNG 用同一份文档栅格化成白底浅色 PNG；只用于导出，不参与编辑渲染。
func exportCanvasPNG(canvas conversation.Canvas) ([]byte, error) {
	minX, minY, maxX, maxY, ok := canvasBounds(canvas)
	if !ok {
		return nil, fmt.Errorf("canvas is empty")
	}
	width := int(math.Ceil(maxX - minX + 2*canvasExportPadding))
	height := int(math.Ceil(maxY - minY + 2*canvasExportPadding))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	offX, offY := canvasExportPadding-minX, canvasExportPadding-minY
	byID := map[string]conversation.CanvasNode{}
	for _, node := range canvas.Nodes {
		byID[node.ID] = node
	}
	for _, edge := range canvas.Edges {
		points, _ := exportEdgePoints(edge, byID)
		if len(points) < 2 {
			continue
		}
		c := parseExportColor(exportColors(edge.Style).stroke)
		for i := 1; i < len(points); i++ {
			drawLine(img, points[i-1].X+offX, points[i-1].Y+offY, points[i].X+offX, points[i].Y+offY, c)
		}
		if edge.Arrow == "end" || edge.Arrow == "both" {
			drawExportArrow(img, points[len(points)-2], points[len(points)-1], offX, offY, c)
		}
		if edge.Arrow == "both" {
			drawExportArrow(img, points[1], points[0], offX, offY, c)
		}
		if edge.Label != "" {
			mid := points[len(points)/2]
			drawText(img, mid.X+offX+4, mid.Y+offY-4, edge.Label, 11, color.RGBA{71, 85, 105, 255})
		}
	}
	for _, node := range canvas.Nodes {
		palette := exportColors(node.Style)
		fill := parseExportColor(palette.fill)
		stroke := parseExportColor(palette.stroke)
		x, y := node.X+offX, node.Y+offY
		switch node.Kind {
		case "ellipse":
			fillEllipse(img, x, y, node.W, node.H, fill)
			drawEllipse(img, x, y, node.W, node.H, stroke)
		case "diamond":
			fillPolygon(img, []exportPoint{{x + node.W/2, y}, {x + node.W, y + node.H/2}, {x + node.W/2, y + node.H}, {x, y + node.H/2}}, fill)
		default:
			draw.Draw(img, image.Rect(int(x), int(y), int(x+node.W), int(y+node.H)), image.NewUniform(fill), image.Point{}, draw.Src)
			drawRect(img, x, y, node.W, node.H, stroke)
		}
		if node.Text != "" {
			fontSize := node.FontSize
			if fontSize <= 0 {
				fontSize = 14
			}
			lines := wrapExportText(node.Text, node.W-14, fontSize)
			for i, line := range lines {
				drawText(img, x+7, y+fontSize+6+float64(i)*fontSize*1.3, line, fontSize, parseExportColor(palette.text))
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parseExportColor(hex string) color.RGBA {
	var r, g, b uint8
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return color.RGBA{15, 23, 42, 255}
	}
	return color.RGBA{r, g, b, 255}
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 float64, c color.RGBA) {
	steps := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0)))
	if steps == 0 {
		img.Set(int(x0), int(y0), c)
		return
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := int(math.Round(x0 + (x1-x0)*t))
		y := int(math.Round(y0 + (y1-y0)*t))
		if image.Pt(x, y).In(img.Bounds()) {
			img.Set(x, y, c)
		}
	}
}

func drawExportArrow(img *image.RGBA, from, to exportPoint, offX, offY float64, c color.RGBA) {
	angle := math.Atan2(to.Y-from.Y, to.X-from.X)
	const size = 9.0
	left := exportPoint{to.X - size*math.Cos(angle-0.4), to.Y - size*math.Sin(angle-0.4)}
	right := exportPoint{to.X - size*math.Cos(angle+0.4), to.Y - size*math.Sin(angle+0.4)}
	fillPolygon(img, []exportPoint{{to.X + offX, to.Y + offY}, {left.X + offX, left.Y + offY}, {right.X + offX, right.Y + offY}}, c)
}

func drawRect(img *image.RGBA, x, y, w, h float64, c color.RGBA) {
	drawLine(img, x, y, x+w, y, c)
	drawLine(img, x+w, y, x+w, y+h, c)
	drawLine(img, x+w, y+h, x, y+h, c)
	drawLine(img, x, y+h, x, y, c)
}

func fillEllipse(img *image.RGBA, x, y, w, h float64, c color.RGBA) {
	cx, cy := x+w/2, y+h/2
	for py := int(y); py <= int(y+h); py++ {
		for px := int(x); px <= int(x+w); px++ {
			dx := (float64(px) - cx) / (w / 2)
			dy := (float64(py) - cy) / (h / 2)
			if dx*dx+dy*dy <= 1 && image.Pt(px, py).In(img.Bounds()) {
				img.Set(px, py, c)
			}
		}
	}
}

func drawEllipse(img *image.RGBA, x, y, w, h float64, c color.RGBA) {
	steps := 64
	var prev exportPoint
	for i := 0; i <= steps; i++ {
		a := 2 * math.Pi * float64(i) / float64(steps)
		p := exportPoint{x + w/2 + math.Cos(a)*w/2, y + h/2 + math.Sin(a)*h/2}
		if i > 0 {
			drawLine(img, prev.X, prev.Y, p.X, p.Y, c)
		}
		prev = p
	}
}

func fillPolygon(img *image.RGBA, points []exportPoint, c color.RGBA) {
	if len(points) < 3 {
		return
	}
	minX, maxX := points[0].X, points[0].X
	minY, maxY := points[0].Y, points[0].Y
	for _, p := range points[1:] {
		minX, maxX = math.Min(minX, p.X), math.Max(maxX, p.X)
		minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
	}
	for py := int(minY); py <= int(maxY); py++ {
		for px := int(minX); px <= int(maxX); px++ {
			if pointInPolygon(float64(px)+0.5, float64(py)+0.5, points) && image.Pt(px, py).In(img.Bounds()) {
				img.Set(px, py, c)
			}
		}
	}
}

func pointInPolygon(x, y float64, points []exportPoint) bool {
	inside := false
	for i, j := 0, len(points)-1; i < len(points); j, i = i, i+1 {
		xi, yi := points[i].X, points[i].Y
		xj, yj := points[j].X, points[j].Y
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

func drawText(img *image.RGBA, x, y float64, text string, _ float64, c color.RGBA) {
	// 标准库没有可移植的矢量字体，PNG 用固定位图字；完整文字仍由 SVG 保留。
	face := basicfont.Face7x13
	for _, line := range strings.Split(text, "\n") {
		d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(int(x), int(y))}
		d.DrawString(line)
		y += 13
	}
}

// exportCanvasToFile 原子写文件：先生成完整字节，再写临时文件并 rename，失败不留下半截文件。
func exportCanvasToFile(canvas conversation.Canvas, format, path string) error {
	if format != "png" && format != "svg" {
		return fmt.Errorf("unsupported format: %s", format)
	}
	var data []byte
	var err error
	if format == "svg" {
		data, err = exportCanvasSVG(canvas)
	} else {
		data, err = exportCanvasPNG(canvas)
	}
	if err != nil {
		return err
	}
	if ext := filepath.Ext(path); ext == "" {
		path += "." + format
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
