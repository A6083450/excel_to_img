<div align="center">
  <img src="assets/icon.png" alt="ExcelImage 图标" width="96">
  <h1>ExcelImage · Excel 转图片</h1>
  <p>把 Excel 整张工作表或指定范围，转成可直接分享的 PNG。</p>
  <p>
    <a href="https://github.com/A6083450/excel_to_img/releases/latest"><img alt="最新版本" src="https://img.shields.io/github/v/release/A6083450/excel_to_img"></a>
    <a href="https://github.com/A6083450/excel_to_img/actions/workflows/build.yml"><img alt="构建状态" src="https://github.com/A6083450/excel_to_img/actions/workflows/build.yml/badge.svg?branch=main"></a>
  </p>
  <p><a href="https://github.com/A6083450/excel_to_img/releases/latest">下载最新版本</a> · <a href="#快速开始">快速开始</a> · <a href="https://github.com/A6083450/excel_to_img/issues">反馈问题</a></p>
  <img src="assets/example.png" alt="用 ExcelImage 导出的月度运营报表示例，展示合并标题、底色与百分比格式" width="800">
</div>

## 下载安装

在 [最新发布页](https://github.com/A6083450/excel_to_img/releases/latest) 的 **Assets** 区域选择对应的文件。

| 平台 | 文件 | 打开方式 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | `ExcelImage-*-macos-arm64.dmg` | 打开 DMG，将 ExcelImage 拖到「应用程序」。也可以下载 ZIP，解压后打开应用。 |
| Windows x64 | `ExcelImage-*-windows-amd64.zip` | 解压整个 ZIP，再双击 `ExcelImage.exe`。 |

macOS 应用使用临时签名且未经 Apple 公证，Windows 可执行文件未签名。发布页提供 `SHA256SUMS.txt` 供下载校验。

## 快速开始

1. 将 `.xlsx` 或 `.xlsm` 拖到窗口，或点击「选择 Excel 文件」。
2. 在左侧选择工作表。留空时导出整张表中有内容的区域，输入 `A1:H20` 后点「预览范围」则只截取该区域。
3. 点击「复制图片」后可以粘贴到微信，也可以点击「保存 PNG」写入文件夹。勾选多张工作表时，每张表各保存一张图片。

## 功能

- 支持整表长图并在本机处理文件。每张导出的 PNG 小于 2 MB，同名文件会自动加序号。
- 默认按 2× 像素尺寸渲染，优先使用工作簿字体。遇到缺字时会尝试系统中文字体。
- 保留常见单元格格式。公式使用工作簿已保存的结果，图表、浮动对象与条件格式会在预览中提示。

## 构建

在 Apple Silicon Mac 上准备 Go 1.26+、Xcode 命令行工具和 Rust stable。

```bash
CGO_ENABLED=1 go test ./...
scripts/package.sh mac
```

构建 Windows ZIP 需要 `x86_64-w64-mingw32-gcc` 和 Rust 的 `x86_64-pc-windows-gnu` 目标，使用 `scripts/package.sh windows`。产物位于 `build/`。

推送到 `main` 或提交 Pull Request 时，GitHub Actions 会自动构建。更新 `viva.toml` 中的版本并推送对应的 `vX.Y.Z` 标签，即可自动发布 GitHub Release。

第三方组件和压缩器源码见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
