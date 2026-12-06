# 第三方组件

安装包随附独立的 pngquant 3.0.3 命令行程序。其许可证为 GPL-3.0-or-later，版权和许可全文随安装包一起分发。

- macOS 与 Windows 的命令行程序均从 [pngquant 3.0.3](https://crates.io/crates/pngquant/3.0.3) 和锁定的 Cargo 依赖构建。构建参数见 [scripts/package.sh](scripts/package.sh)。
- 对应源码和 Cargo 依赖位于 [GitHub 发布页](https://github.com/A6083450/excel_to_img/releases) 的 `pngquant-3.0.3-source.tar.gz`。解压后在源码目录运行 `cargo build --offline --locked --release --no-default-features --features png-static,z-static` 可构建当前平台的程序。

项目使用 Viva、Excelize 和 gg 等 Go 依赖。版本见 [go.mod](go.mod)，版权与许可见安装包的 `GO_DEPENDENCY_LICENSES.txt`。
