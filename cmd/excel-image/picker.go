package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type workbookPicker struct {
	open, loading                   bool
	home, location, query, selected string
	entries                         []fs.DirEntry
	err                             error
	request                         uint64
}

var folderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 19), gfx.LineTo(3, 5), gfx.LineTo(9, 5), gfx.LineTo(12, 8),
	gfx.LineTo(21, 8), gfx.LineTo(21, 19), gfx.LineTo(3, 19),
}}

func listWorkbooks(location string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(location)
	if err != nil {
		return nil, err
	}
	entries = slices.DeleteFunc(entries, func(entry fs.DirEntry) bool {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
			return true
		}
		ext := strings.ToLower(filepath.Ext(name))
		return !entry.IsDir() && ext != ".xlsx" && ext != ".xlsm"
	})
	slices.SortStableFunc(entries, func(left, right fs.DirEntry) int {
		if left.IsDir() == right.IsDir() {
			return strings.Compare(strings.ToLower(left.Name()), strings.ToLower(right.Name()))
		}
		if left.IsDir() {
			return -1
		}
		return 1
	})
	return entries, nil
}

func (m *model) openPicker() {
	picker := &m.picker
	picker.home, _ = os.UserHomeDir()
	location := picker.location
	if m.path != "" {
		location = filepath.Dir(m.path)
	}
	if location == "" {
		location = picker.home
	}
	if location == "" {
		m.openSystemPicker()
		return
	}
	picker.open = true
	m.browseWorkbooks(location)
}

func (m *model) browseWorkbooks(location string) {
	picker := &m.picker
	picker.request++
	request := picker.request
	picker.location, picker.query, picker.selected = location, "", ""
	picker.entries, picker.err, picker.loading = nil, nil, true
	go func() {
		entries, err := listWorkbooks(location)
		m.wake.Post(func() {
			if picker.open && picker.request == request {
				picker.entries, picker.err, picker.loading = entries, err, false
			}
		})
	}()
}

func (m *model) pickerView(c ui.C) {
	picker := &m.picker
	theme := c.Theme()
	ui.Modal(c, &picker.open, "打开 Excel 工作簿", ui.ModalSpec{Width: 680, Height: 440}, func() {
		ui.Row(c).FillWidth().Height(300).Gap(14).Children(func() {
			ui.Column(c).Width(144).Shrink(0).FillHeight().Pad(10).Gap(5).
				Background(theme.Muted).Radius(10).Children(func() {
				ui.Text(c, "常用位置").FontSize(12).Muted().Weight(600)
				for _, place := range []struct{ label, path string }{
					{"个人目录", picker.home}, {"下载", filepath.Join(picker.home, "Downloads")},
					{"桌面", filepath.Join(picker.home, "Desktop")}, {"文稿", filepath.Join(picker.home, "Documents")},
				} {
					if picker.home == "" {
						continue
					}
					button := ui.Button(c, place.label).Icon(folderIcon).FillWidth().Justify(ui.Start)
					if place.path == picker.location {
						button.Secondary()
					} else {
						button.Ghost()
					}
					if button.Clicked() && place.path != picker.location {
						m.browseWorkbooks(place.path)
					}
				}
			})
			ui.Column(c).Fill().Gap(8).Children(func() {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					parent := filepath.Dir(picker.location)
					if ui.Button(c, "上一级").Outline().Disabled(parent == picker.location).Clicked() {
						m.browseWorkbooks(parent)
					}
					ui.Text(c, picker.location).FontSize(12).Muted().Ellipsis().Grow(1)
				})
				if ui.TextField(c, &picker.query, "查找文件", "查找当前文件夹中的文件").FillWidth().Changed() {
					picker.selected = ""
				}
				ui.Column(c).Fill().Pad(4).Border(1, theme.Border).Radius(8).Clip().Children(func() {
					m.pickerEntries(c)
				})
			})
		})
	}, func() {
		if ui.Button(c, "系统浏览…").Ghost().Clicked() {
			m.openSystemPicker()
		}
		if ui.Button(c, "取消").Outline().Clicked() {
			picker.open = false
		}
		if ui.Button(c, "打开工作簿").Disabled(picker.selected == "").Clicked() {
			m.openPaths([]string{picker.selected})
		}
	})
}

func (m *model) pickerEntries(c ui.C) {
	picker := &m.picker
	status := ""
	switch {
	case picker.loading:
		status = "正在读取文件夹…"
	case picker.err != nil:
		status = "无法读取这个文件夹，可使用「系统浏览」。"
	}
	query := strings.ToLower(strings.TrimSpace(picker.query))
	var matches []fs.DirEntry
	if status == "" {
		for _, entry := range picker.entries {
			if strings.Contains(strings.ToLower(entry.Name()), query) {
				matches = append(matches, entry)
			}
		}
		if len(matches) == 0 {
			status = "没有符合条件的 Excel 文件或文件夹"
		}
	}
	if status != "" {
		ui.Column(c).Fill().Items(ui.Center).Justify(ui.Center).Pad(12).Children(func() {
			ui.Text(c, status).Muted().TextCenter().MaxLines(2)
		})
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, entry := range matches {
				path := filepath.Join(picker.location, entry.Name())
				icon := sheetIcon
				if entry.IsDir() {
					icon = folderIcon
				}
				button := ui.Button(c, entry.Name()).Icon(icon).Justify(ui.Start).Ellipsis().FillWidth()
				if path == picker.selected {
					button.Secondary()
				} else {
					button.Ghost()
				}
				if button.Clicked() {
					if entry.IsDir() {
						m.browseWorkbooks(path)
					} else {
						picker.selected = path
					}
					break
				}
			}
		})
	})
}
