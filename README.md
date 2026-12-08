# kde-blockbench-thumbnailer

为 KDE Dolphin 渲染 Blockbench `.bbmodel` 项目的默认姿态缩略图。用 Go 在 CPU 上渲染，保留像素贴图边缘和透明背景。运行需要 KIO 6.6+ 和 `shared-mime-info`，无需安装 Blockbench、Electron 或 Node.js。

支持 JSON 版 4.x/5.x 项目的立方体、三角形和四边形网格，以及内嵌或本地外链的 PNG/JPEG 贴图。内嵌贴图优先使用。本地贴图优先使用相对于 `.bbmodel` 的路径，找不到时使用保存的 `path`。缺失或无法读取的外链贴图用中性色显示。动画项目显示模型静态姿态。

## 构建

- 通用开发依赖包括 Linux、Go 1.22+、Bash 和 GNU coreutils。
- Debian 打包需要 `dpkg`（含 `dpkg-deb`、`dpkg-query`）和 `findutils`。
- Arch 打包需要 `pacman`（含 `makepkg`）、`base-devel`、GNU tar、gzip，以及已安装的 `kio` 和 `shared-mime-info`。

```sh
./build.sh raw                    # bin/raw/kde-blockbench-thumbnailer
./build.sh deb --version 0.1.0    # bin/deb/*.deb，在 Debian 系环境构建
./build.sh arch --version 0.1.0   # bin/arch/*.pkg.tar.zst，在 Arch x86_64 环境构建
CGO_ENABLED=0 GOPROXY=off go test ./...
```

打包版本也可取自 `RELEASE_TAG` 或当前提交上的 `vX.Y.Z` / `X.Y.Z` 标签。

## 安装

按发行版使用 `sudo apt install ./package.deb` 或 `sudo pacman -U ./package.pkg.tar.zst`。重新打开 Dolphin，在「配置 Dolphin → 界面 → 预览」中启用 **Blockbench 项目**。

## 发布

推送 `vX.Y.Z` 或 `X.Y.Z` 标签后，GitHub Actions 在 Debian 13 和 Arch Linux 环境构建、测试 x86-64 软件包。两边通过后，工作流创建 GitHub Release，并附上 `.deb`、`.pkg.tar.zst` 和对应源码归档。

项目采用 [GNU GPL 第 3 版](LICENSE)（`GPL-3.0-only`）。参考库的 MIT 声明见 [LICENSES/three-blockbench.txt](LICENSES/three-blockbench.txt)。实现和维护约定见 [AGENTS.md](AGENTS.md)。
