package app

// 多画布管理：顶部切换器、新建/改名对话框、删除与对话里的画布架。

import (
	"context"
	"strings"
	"time"

	"datawhisper/desktop/internal/conversation"
	"datawhisper/desktop/internal/icons"
	"datawhisper/desktop/internal/service"
	mygo "github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var canvasTemplateIDs = []string{"blank_canvas", "business_model_canvas", "bcg_matrix", "swot_analysis", "value_proposition"}

func (a *app) canvasRef(canvas conversation.Canvas) conversation.CanvasRef {
	return conversation.CanvasRef{ID: canvas.ID, Title: canvas.Title, Revision: canvas.Revision}
}

// canvasShelf 在对话顶部列出本会话的全部画布，每张画布一张卡片。
func (a *app) canvasShelf(c *ui.Context) {
	if len(a.cv.canvasOrder) == 0 {
		return
	}
	t := c.Theme()
	ui.Column(c).Padding(8, 24, 0, 0).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("canvas.shelf")).FontSize(a.fs(textCaption)).TextColor(t.TextMuted).Grow(1)
			if ui.Button(c, a.tr("canvas.new")).FontSize(a.fs(textCaption)).Clicked() {
				a.openCanvasDialog("new")
			}
		})
		ui.ScrollHorizontal(c).Height(196).Children(func() {
			ui.Row(c).Gap(12).Children(func() {
				for _, id := range a.cv.canvasOrder {
					canvas, ok := a.cv.canvases[id]
					if !ok {
						continue
					}
					ui.Column(c).Width(244).Children(func() {
						a.canvasCard(c, a.canvasRef(canvas))
					})
				}
			})
		})
	})
}

// canvasSwitcher 是弹窗标题旁的画布切换器：横向标签 + 新建/改名/删除。
func (a *app) canvasSwitcher(c *ui.Context, t *ui.Theme, title string) {
	current := a.cv.canvasID
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		if len(a.cv.canvasOrder) > 0 {
			ui.ScrollHorizontal(c).Height(32).MaxWidth(360).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					for _, id := range a.cv.canvasOrder {
						canvas, ok := a.cv.canvases[id]
						if !ok {
							continue
						}
						label := a.tr("canvas.switchTo", "title", canvas.Title)
						b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(5, 9).Radius(8).Children(func() {
							ui.Text(c, canvas.Title).FontSize(a.fs(textCaption)).SingleLine()
						})
						if id == current {
							b = b.Background(t.Accent.Alpha(0.16))
						}
						if b.Clicked() {
							a.switchCanvas(id)
						}
					}
				})
			})
		}
		if iconButton(c, icons.Plus, a.tr("canvas.new")).Clicked() {
			a.openCanvasDialog("new")
		}
		if current != "" {
			if iconButton(c, icons.Pencil, a.tr("canvas.rename")).Clicked() {
				a.openCanvasDialog("rename")
			}
			if iconButton(c, icons.Trash, a.tr("canvas.delete")).Clicked() {
				a.deleteCanvas(current)
			}
		}
	})
	_ = title
}

func (a *app) switchCanvas(id string) {
	if id == a.cv.canvasID {
		return
	}
	a.cv.canvasID = id
	a.cv.canvasOpen = id != ""
	a.cv.canvasSel, a.cv.canvasEditing, a.cv.canvasDraft = nil, "", ""
	a.cv.canvasEdgeSel, a.cv.canvasEdgeEditing, a.cv.canvasEdgeDraft, a.cv.canvasConnect = "", false, "", nil
	a.cv.canvasDrag, a.cv.canvasMarquee, a.cv.canvasErr = nil, nil, ""
}

func (a *app) openCanvasDialog(mode string) {
	a.cv.canvasDlgMode = mode
	a.cv.canvasDlgErr = ""
	a.cv.canvasDlgBusy = false
	a.cv.canvasDlgTemplate = "blank_canvas"
	if mode == "rename" {
		canvas, ok := a.cv.canvases[a.cv.canvasID]
		if !ok {
			return
		}
		a.cv.canvasDlgTitle = canvas.Title
	} else {
		a.cv.canvasDlgTitle = a.tr("canvas.defaultTitle")
	}
	a.cv.canvasDlgOpen = true
}

func (a *app) submitCanvasDialog() {
	if a.cv.canvasDlgBusy {
		return
	}
	title := strings.TrimSpace(a.cv.canvasDlgTitle)
	if title == "" {
		a.cv.canvasDlgErr = a.tr("canvas.titleRequired")
		return
	}
	client, conv := a.client, a.conv
	if client == nil || conv == 0 {
		a.cv.canvasDlgErr = a.tr("canvas.saveFailed")
		return
	}
	mode := a.cv.canvasDlgMode
	template := a.cv.canvasDlgTemplate
	canvasID := a.cv.canvasID
	a.cv.canvasDlgBusy = true
	a.cv.canvasDlgErr = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var created service.Canvas
		var err error
		if mode == "rename" {
			created, err = client.RenameCanvas(ctx, conv, canvasID, title)
		} else {
			created, err = client.CreateCanvas(ctx, conv, title, template)
		}
		a.post(func() {
			if client != a.client || a.conv != conv {
				println("canvas dialog stale client")
				return
			}
			a.cv.canvasDlgBusy = false
			if err != nil {
				a.cv.canvasDlgErr = a.tr("canvas.saveFailed")
				return
			}
			a.cv.canvasDlgOpen = false
			a.mergeCanvas(created)
			a.cv.canvasID = created.ID
			a.cv.canvasOpen = true
			a.cv.canvasSel, a.cv.canvasEditing, a.cv.canvasDraft = nil, "", ""
			a.cv.canvasErr = ""
		})
	}()
}

func (a *app) deleteCanvas(id string) {
	client, conv := a.client, a.conv
	if client == nil || conv == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := client.DeleteCanvas(ctx, conv, id)
		a.post(func() {
			if client != a.client || a.conv != conv || err != nil {
				return
			}
			delete(a.cv.canvases, id)
			for i, item := range a.cv.canvasOrder {
				if item == id {
					a.cv.canvasOrder = append(a.cv.canvasOrder[:i], a.cv.canvasOrder[i+1:]...)
					break
				}
			}
			delete(a.cv.canvasUndo, id)
			delete(a.cv.canvasRedo, id)
			if a.cv.canvasID == id {
				a.cv.canvasID = ""
				if len(a.cv.canvasOrder) > 0 {
					a.cv.canvasID = a.cv.canvasOrder[0]
				}
				a.cv.canvasSel, a.cv.canvasEditing, a.cv.canvasDraft = nil, "", ""
				a.cv.canvasEdgeSel, a.cv.canvasEdgeEditing, a.cv.canvasEdgeDraft = "", false, ""
				a.cv.canvasErr = ""
			}
		})
	}()
}

// canvasDialog 是新建/改名对话框；新建时可选择模板。
func (a *app) canvasDialog(c *ui.Context, t *ui.Theme) {
	if !a.cv.canvasDlgOpen {
		return
	}
	title := a.tr("canvas.renameTitle")
	action := a.tr("canvas.save")
	if a.cv.canvasDlgMode != "rename" {
		title = a.tr("canvas.newTitle")
		action = a.tr("canvas.create")
	}
	ui.Modal(c, &a.cv.canvasDlgOpen, func() {
		ui.Column(c).Width(420).Gap(10).Children(func() {
			ui.Text(c, title).Bold().FontSize(a.fs(textSection))
			ui.TextInput(c, &a.cv.canvasDlgTitle).Label(a.tr("canvas.name")).Focus()
			if a.cv.canvasDlgMode != "rename" {
				ui.Select(c, &a.cv.canvasDlgTemplate, canvasTemplateIDs).Label(a.tr("canvas.template"))
			}
			if a.cv.canvasDlgErr != "" {
				ui.Text(c, a.cv.canvasDlgErr).FontSize(a.fs(textCaption)).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.tr("chat.cancel")).Clicked() {
					a.cv.canvasDlgOpen = false
				}
				if ui.Button(c, action).Disabled(a.cv.canvasDlgBusy).Clicked() {
					a.submitCanvasDialog()
				}
			})
		})
	})
}

// canvasShelfEntry 是对话顶部画布架的入口按钮，没有画布时也能创建第一张。
func (a *app) canvasHeaderButton(c *ui.Context) {
	label := a.tr("canvas.openPanel")
	if len(a.cv.canvasOrder) > 0 {
		label = a.tr("canvas.panelCount", "count", itoa(len(a.cv.canvasOrder)))
	}
	if iconTextButton(c, icons.Chart, label).Tooltip(a.tr("canvas.panelTip")).Clicked() {
		if len(a.cv.canvasOrder) > 0 {
			id := a.cv.canvasID
			if id == "" {
				id = a.cv.canvasOrder[0]
			}
			a.switchCanvas(id)
			a.cv.canvasOpen = true
		} else {
			a.openCanvasDialog("new")
		}
	}
}

// exportCanvas 让用户选择保存位置，导出当前画布；导出不改文档或 revision。
func (a *app) exportCanvas(format string) {
	canvas, ok := a.cv.canvases[a.cv.canvasID]
	if !ok {
		return
	}
	ext := format
	label := "PNG"
	if format == "svg" {
		label = "SVG"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       a.tr("canvas.exportTitle"),
		DefaultPath: canvasFileName(canvas.Title, ext),
		Filters:     []mygo.FileFilter{{Name: label, Extensions: []string{ext}}},
	})
	if err != nil || path == "" {
		return
	}
	go func() {
		werr := exportCanvasToFile(canvas, format, path)
		a.post(func() {
			if werr != nil {
				a.cv.canvasErr = a.tr("canvas.exportFailed", "error", werr.Error())
			} else {
				a.cv.canvasErr = ""
			}
		})
	}()
}
