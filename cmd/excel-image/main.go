package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"excel_to_img/internal/render"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type model struct {
	wake     app.Invalidator
	drop     ui.FileDropState
	preview  previewViewport
	picker   workbookPicker
	jobs     chan job
	done     chan struct{}
	cancel   context.CancelFunc
	sequence uint64
	closed   bool

	path, active, draft, applied, directory, initialPath string
	sheets                                               []string
	checked                                              []bool
	result                                               render.Result
	bitmap                                               gfx.Bitmap
	busy, notice, previewError                           string
	badNotice                                            bool
}

type job struct {
	ctx     context.Context
	run     func(context.Context, *backend) func()
	publish func(func())
}

type backend struct {
	path, quantizer string
	book            *render.Workbook
}

func (b *backend) open(ctx context.Context, path string, reload bool) (*render.Workbook, error) {
	if !reload && b.book != nil && path == b.path {
		return b.book, nil
	}
	book, err := render.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		book.Close()
		return nil, err
	}
	if b.book != nil {
		b.book.Close()
	}
	b.book, b.path = book, path
	return book, nil
}

func newModel(quantizer string) *model {
	m := &model{jobs: make(chan job, 1), done: make(chan struct{})}
	go func() {
		defer close(m.done)
		worker := &backend{quantizer: quantizer}
		defer func() {
			if worker.book != nil {
				worker.book.Close()
			}
		}()
		for task := range m.jobs {
			if task.ctx.Err() == nil {
				complete := task.run(task.ctx, worker)
				if task.ctx.Err() == nil {
					task.publish(complete)
				}
			}
		}
	}()
	return m
}

func (m *model) close() {
	if !m.closed {
		m.stop()
		m.closed = true
		close(m.jobs)
	}
	<-m.done
}

func (m *model) stop() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.sequence++
	m.busy = ""
}

func (m *model) run(status string, run func(context.Context, *backend) func()) {
	m.stop()
	m.notice, m.badNotice = "", false
	m.busy = status
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	sequence := m.sequence
	select {
	case <-m.jobs:
	default:
	}
	m.jobs <- job{ctx: ctx, run: run, publish: func(finish func()) {
		m.wake.Post(func() {
			if m.closed || sequence != m.sequence {
				return
			}
			m.stop()
			finish()
		})
	}}
}

func (m *model) fail(err error) {
	m.notice, m.badNotice = err.Error(), true
}

func (m *model) openSystemPicker() {
	paths, err := app.OpenFiles(app.OpenFileOptions{
		Title:   "选择 Excel 文件",
		Filters: []app.FileFilter{{Name: "Excel 工作簿", Pattern: "*.xlsx;*.xlsm"}},
	})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.openPaths(paths)
}

func (m *model) openPaths(paths []string) {
	if len(paths) != 1 {
		m.fail(errors.New("一次请选择一个 Excel 文件"))
		return
	}
	m.picker.open = false
	path := paths[0]
	m.run("正在打开工作簿…", func(ctx context.Context, worker *backend) func() {
		book, err := worker.open(ctx, path, true)
		if err != nil {
			return func() { m.fail(err) }
		}
		names := append([]string(nil), book.Sheets...)
		result, bitmap, err := worker.preview(ctx, book, names[0], "")
		return func() {
			m.path, m.sheets = path, names
			m.checked = make([]bool, len(names))
			m.active, m.draft, m.applied = names[0], "", ""
			m.setPreview(result, bitmap, err)
		}
	})
}

func (m *model) showSheet(name, area string) {
	m.active, m.applied = name, strings.TrimSpace(area)
	m.draft = m.applied
	m.setPreview(render.Result{}, gfx.Bitmap{}, nil)
	path, selected := m.path, m.applied
	m.run("正在生成预览…", func(ctx context.Context, worker *backend) func() {
		book, err := worker.open(ctx, path, false)
		if err != nil {
			return func() { m.setPreview(render.Result{}, gfx.Bitmap{}, err) }
		}
		result, bitmap, err := worker.preview(ctx, book, name, selected)
		return func() {
			m.setPreview(result, bitmap, err)
		}
	})
}

func (b *backend) preview(ctx context.Context, book *render.Workbook, sheet, area string) (render.Result, gfx.Bitmap, error) {
	result, err := book.Render(ctx, sheet, area, b.quantizer)
	if err != nil {
		return render.Result{}, gfx.Bitmap{}, err
	}
	rgba := result.Preview
	result.Preview = nil
	if rgba == nil {
		img, err := png.Decode(bytes.NewReader(result.PNG))
		if err != nil {
			return render.Result{}, gfx.Bitmap{}, err
		}
		rgba = image.NewRGBA(img.Bounds())
		draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	}
	// Viva uploads this buffer as premultiplied BGRA.
	for pixel := 0; pixel < len(rgba.Pix); pixel += 4 {
		rgba.Pix[pixel], rgba.Pix[pixel+2] = rgba.Pix[pixel+2], rgba.Pix[pixel]
	}
	return result, gfx.Bitmap{Pix: rgba.Pix, Width: rgba.Bounds().Dx(),
		Height: rgba.Bounds().Dy(), Stride: rgba.Stride}, nil
}

func (m *model) setPreview(result render.Result, bitmap gfx.Bitmap, err error) {
	bitmap.ID = m.sequence
	m.result, m.bitmap, m.previewError = result, bitmap, ""
	m.preview.reset()
	m.preview.fitZoom = 0
	if err != nil {
		m.previewError = err.Error()
	}
}

func (m *model) outputDir() (string, bool) {
	start := m.directory
	if start == "" {
		start = filepath.Dir(m.path)
	}
	dir, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: "选择 PNG 保存位置", InitialDirectory: start})
	if errors.Is(err, app.ErrCanceled) {
		return "", false
	}
	if err != nil {
		m.fail(err)
		return "", false
	}
	m.directory = dir
	return dir, true
}

func (m *model) savePNG() {
	dir, ok := m.outputDir()
	if !ok {
		return
	}
	book, sheet, area, data := m.path, m.active, m.applied, m.result.PNG
	if area != "" {
		area = m.result.Area
	}
	m.run("正在保存 PNG…", func(ctx context.Context, _ *backend) func() {
		saved, err := render.Save(dir, book, sheet, area, data)
		return func() {
			if err != nil {
				m.fail(err)
				return
			}
			m.notice = "已保存 " + filepath.Base(saved)
		}
	})
}

func (m *model) copyPNG() {
	if err := copyImageToClipboard(m.result.PNG, writeNativeClipboardPNG); err != nil {
		m.fail(fmt.Errorf("复制失败，可先保存 PNG：%w", err))
		return
	}
	m.notice, m.badNotice = "已复制图片，可以粘贴到微信", false
}

func (m *model) saveBatch(names []string) {
	dir, ok := m.outputDir()
	if !ok {
		return
	}
	path := m.path
	m.run("正在批量导出整表…", func(ctx context.Context, worker *backend) func() {
		book, err := worker.open(ctx, path, false)
		if err != nil {
			return func() { m.fail(err) }
		}
		var failed []string
		var warnings []string
		saved := 0
		for _, sheet := range names {
			if ctx.Err() != nil {
				break
			}
			image, err := book.Render(ctx, sheet, "", worker.quantizer)
			if err == nil {
				_, err = render.Save(dir, path, sheet, "", image.PNG)
			}
			if err != nil {
				failed = append(failed, sheet+"（"+err.Error()+"）")
				continue
			}
			if len(image.Warnings) > 0 {
				warnings = append(warnings, sheet)
			}
			saved++
		}
		return func() {
			m.notice = fmt.Sprintf("已导出 %d 张 PNG", saved)
			if len(warnings) > 0 {
				m.notice += "。部分内容未还原：" + strings.Join(warnings, "、")
			}
			if len(failed) > 0 {
				m.notice += "。导出失败：" + strings.Join(failed, "、")
				m.badNotice = true
			}
		}
	})
}

func (m *model) windowConfig() app.Config {
	return app.Config{
		Title: "Excel 转图片", Width: 1080, Height: 720, MinWidth: 770, MinHeight: 490,
		Invalidator: &m.wake, OnClosed: m.close,
	}
}

func init() { runtime.LockOSThread() }

func main() {
	m := newModel(render.QuantizerPath())
	config := m.windowConfig()
	if len(os.Args) == 2 {
		m.initialPath = os.Args[1]
	}
	stopPinch := monitorPreviewPinch(m)
	err := ui.Run(config, m.pageConfig())
	stopPinch()
	m.close()
	if err != nil {
		log.Fatal(err)
	}
}
