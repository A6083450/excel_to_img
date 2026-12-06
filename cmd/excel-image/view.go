package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var sheetIcon = gfx.Icon{ViewBox: 24, Stroke: 1.5, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(6, 3), gfx.LineTo(15, 3), gfx.LineTo(20, 8), gfx.LineTo(20, 20),
		gfx.LineTo(4, 20), gfx.LineTo(4, 5), gfx.QuadTo(4, 3, 6, 3),
		gfx.MoveTo(15, 3), gfx.LineTo(15, 8), gfx.LineTo(20, 8),
		gfx.MoveTo(7, 12), gfx.LineTo(17, 12),
		gfx.MoveTo(7, 16), gfx.LineTo(17, 16),
		gfx.MoveTo(12, 12), gfx.LineTo(12, 19),
	}}

func (m *model) pageConfig() ui.PageConfig {
	return ui.PageConfig{View: m.view, FollowSystemTheme: true, EllipsisTooltips: true}
}

func (m *model) view(c ui.C) {
	if m.initialPath != "" {
		path := m.initialPath
		m.initialPath = ""
		m.openPaths([]string{path})
	}
	_, paths := m.drop.Dropped()
	if len(paths) > 0 {
		m.openPaths(paths)
	}
	theme := c.Theme()
	ui.Column(c).Fill().DropFiles(&m.drop).Background(theme.Background).Children(func() {
		ui.Row(c).FillWidth().Height(66).PadX(24).Gap(12).Items(ui.Center).Background(theme.Card).Children(func() {
			mark := ui.Row(c).Size(34, 34).Items(ui.Center).Justify(ui.Center).
				Radius(8).Background(gfx.Color{Red: .10, Green: .35, Blue: .26, Alpha: 1})
			mark.Children(func() {
				ui.Icon(c, sheetIcon).Size(20, 20).Color(gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1})
			})
			ui.Text(c, "Excel 转图片").FontSize(18).Weight(650).Shrink(0)
			if m.path != "" {
				ui.Text(c, filepath.Base(m.path)).FontSize(13).Muted().Ellipsis().Grow(1)
				if ui.Button(c, "打开其他 Excel").Outline().Shrink(0).Clicked() {
					m.openPicker()
				}
			}
		})
		if m.path == "" {
			m.emptyView(c)
		} else {
			m.workspace(c)
		}
	})
	m.pickerView(c)
}

func (m *model) emptyView(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Pad(28).Items(ui.Center).Justify(ui.Center).Children(func() {
		outline := theme.Border
		if m.drop.Over() {
			outline = theme.Success
		}
		ui.Column(c).Width(560).MaxWidthPercent(100).MinHeight(300).Pad(34).Gap(14).
			Items(ui.Center).Justify(ui.Center).Radius(18).Border(1, outline).Background(theme.Card).Children(func() {
			ui.Row(c).Size(64, 64).Items(ui.Center).Justify(ui.Center).Radius(15).Background(theme.Muted).Children(func() {
				ui.Icon(c, sheetIcon).Size(34, 34).Color(theme.Success)
			})
			ui.Text(c, "把 Excel 文件拖到这里").FontSize(24).Weight(650).TextCenter()
			ui.Text(c, "支持 .xlsx、.xlsm").FontSize(14).Muted().TextCenter()
			if ui.Button(c, "选择 Excel 文件").Large().Clicked() {
				m.openPicker()
			}
			m.status(c)
		})
	})
}

func (m *model) workspace(c ui.C) {
	theme := c.Theme()
	ui.Row(c).Fill().Pad(20).Gap(16).Children(func() {
		ui.Column(c).Width(208).FillHeight().Pad(12).Gap(10).
			Radius(12).Border(1, theme.Border).Background(theme.Card).Children(func() {
			ui.Row(c).FillWidth().Pad(4).Items(ui.Center).Children(func() {
				ui.Text(c, "工作表").FontSize(15).Weight(650)
				ui.Spacer(c).Grow(1)
				ui.Textf(c, "%d 张", len(m.sheets)).FontSize(12).Muted()
			})
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for i, name := range m.sheets {
						ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
							ui.Checkbox(c, &m.checked[i], "").Label("批量导出 " + name)
							button := ui.Button(c, name).FillWidth().Ellipsis().Justify(ui.Start)
							if name == m.active {
								button.Secondary()
							} else {
								button.Ghost()
							}
							if button.Clicked() && (name != m.active || (m.busy == "" && m.bitmap.Width == 0)) {
								m.showSheet(name, "")
							}
						})
					}
				})
			})
			var selected []string
			for i, checked := range m.checked {
				if checked {
					selected = append(selected, m.sheets[i])
				}
			}
			if ui.Button(c, fmt.Sprintf("批量导出整表（%d）", len(selected))).
				Outline().FillWidth().Disabled(m.busy != "" || len(selected) == 0).Clicked() {
				m.saveBatch(selected)
			}
		})
		ui.Column(c).Fill().Gap(10).Children(func() {
			m.previewToolbar(c)
			m.previewPanel(c)
			for _, warning := range m.result.Warnings {
				ui.Text(c, warning).FontSize(12).Color(theme.Warning).MaxLines(2)
			}
			m.status(c)
			ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
				if m.result.Width > 0 {
					ui.Textf(c, "%s  ·  %d × %d px  ·  %s",
						m.result.Area, m.result.Width, m.result.Height, sizeText(len(m.result.PNG))).
						FontSize(12).Muted().Ellipsis().Grow(1)
				} else {
					ui.Spacer(c).Grow(1)
				}
				ready := m.bitmap.Width > 0 && m.busy == "" && strings.TrimSpace(m.draft) == m.applied
				if ui.Button(c, "复制图片").Outline().Disabled(!ready).Clicked() {
					m.copyPNG()
				}
				if ui.Button(c, "保存 PNG").Disabled(!ready).Clicked() {
					m.savePNG()
				}
			})
		})
	})
}

func (m *model) previewToolbar(c ui.C) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(c, m.active).FontSize(16).Weight(650).Ellipsis().Grow(1)
		ui.TextField(c, &m.draft, "导出范围", "整表或 A1:H20").Width(144)
		if ui.Button(c, "预览范围").Outline().Clicked() &&
			(strings.TrimSpace(m.draft) != m.applied || (m.busy == "" && m.bitmap.Width == 0)) {
			m.showSheet(m.active, m.draft)
		}
	})
}

func (m *model) previewPanel(c ui.C) {
	theme := c.Theme()
	ui.Column(c).Fill().Pad(12).Radius(12).Border(1, theme.Border).Background(theme.Muted).Clip().Children(func() {
		if m.bitmap.Width > 0 {
			m.preview.view(c, m.bitmap)
			return
		}
		if m.previewError != "" {
			ui.Column(c).Fill().Items(ui.Center).Justify(ui.Center).Pad(22).Children(func() {
				ui.Text(c, m.previewError).Color(theme.Danger).TextCenter().MaxLines(3)
			})
		}
	})
}

func (m *model) status(c ui.C) {
	switch {
	case m.busy != "":
		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.busy).FontSize(13).Muted().Grow(1)
			if ui.Button(c, "取消").Ghost().Clicked() {
				m.stop()
				m.notice = "操作已取消"
			}
		})
	case m.notice != "":
		tint := c.Theme().MutedForeground
		if m.badNotice {
			tint = c.Theme().Danger
		}
		ui.Text(c, m.notice).FontSize(13).Color(tint).MaxLines(3)
	case strings.TrimSpace(m.draft) != m.applied:
		ui.Text(c, "点击“预览范围”以应用修改").FontSize(12).Muted()
	}
}

func sizeText(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1_000_000 {
		return fmt.Sprintf("%.1f KB", float64(n)/1000)
	}
	return fmt.Sprintf("%.2f MB", float64(n)/1_000_000)
}
