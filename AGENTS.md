# AGENTS.md

## 项目目标

`kde-blockbench-thumbnailer` 通过 KIO 的 `.thumbnailer` 接口为 Dolphin 生成 `.bbmodel` 文件的静态缩略图。工作区的插件采用 `GPL-3.0-only`，分别提供 Debian 与 Arch 软件包。本项目的用户入口是 Dolphin 文件预览。

Go 标准库负责 JSON、贴图解码和 PNG 编码，项目内的 CPU 光栅化器负责取景、深度和着色。编译结果为静态 Linux 可执行文件。构建和使用均无需 Node.js、Electron、Blockbench、浏览器、Qt 开发包、GPU 或 C/C++ 工具链。

## 目录和开发依赖

- `src/bbmodel/model.go` 读取模型、规范化旧版字段和组层级，并收集可见几何。
- `src/bbmodel/geometry.go` 计算组与元素的变换、展开立方体 UV，并将三角形和四边形网格转成带 UV 的三角形。
- `src/bbmodel/texture.go` 解析贴图索引和 UUID，读取内嵌或本地贴图并确定 UV 尺寸。
- `src/bbmodel/render.go` 提供内嵌贴图用的 `Render(io.Reader, int)` 和支持本地文件的 `RenderWithLocalTextures(io.Reader, string, int)`。两者都返回指定尺寸的透明方形图像。
- `src/cmd/kde-blockbench-thumbnailer/` 实现 KIO 的 `INPUT OUTPUT SIZE` 命令。
- `src/packaging/` 包含 MIME XML、`.thumbnailer` 和 Arch `PKGBUILD`。根目录 `build.sh` 构建，产物位于已忽略的 `bin/`。

开发依赖为 Linux、Go 1.22+（以 `go.mod` 为准）、Bash 和 GNU coreutils。Debian 构建需 `dpkg` 和 `findutils`。Arch 构建需 `pacman` 和 `makepkg`、`base-devel`、GNU tar、gzip，以及 `kio` 和 `shared-mime-info`。Git 用于从当前提交读取版本标签。更新构建依赖时同步更新 README。

## 模型和贴图约定

4.x 组属性与子项一起写在 `outliner` 中。5.x 拆成按 UUID 查找的 `groups` 表和 `outliner` 树。两种语法采用同样的可见性继承和支点变换。坐标系为右手、Y 向上，组与立方体用文件中的绝对支点进行 `ZYX` 欧拉旋转。网格顶点在元素局部坐标中。立方体支持 `inflate`、`stretch`、`rescale`、盒式 UV 和每面 UV，带 `null` 贴图或显式禁用的面跳过。网格限三角面与四边面。

贴图可按索引或 UUID 寻址。全局 UV 尺寸和按贴图 UV 尺寸根据模型格式选择。CLI 优先读取内嵌 PNG/JPEG，然后尝试 `relative_path`，最后尝试 `path`。4.10 起的 `relative_path` 以模型目录为基准。旧版先按把模型文件视为目录的规则解析，再尝试模型所在目录。本地相对路径可以包含 `..`，`path` 也可以是 Linux 绝对路径。网址和网络共享路径会被跳过。外链只读取普通文件，单个文件最多 64 MiB，无法读取时以中性色渲染。Dolphin 的缩略图缓存按模型文件更新，单独修改贴图可能继续显示已缓存的图像。

动画图集采样第一格，模型动画、Molang、材质特效和 `<lz>` 压缩项目超出当前范围。没有任何可渲染表面时，CLI 返回错误，Dolphin 使用项目图标。

## 渲染约定

从默认正面 `-Z` 偏转 45°、俯视 30°，按投影包围盒自动居中、等比适配和留边。默认静态姿态无需骨架求值。面法线决定环境光和方向光的组合，`shade:false` 保留原色。贴图使用最近邻采样。每像素深度比较处理不透明遮挡，全透明像素跳过颜色和深度写入。半透明面按三角形中心深度从远到近混合，交叉半透明几何的排序为近似。共享三角形边只着色一次。

限制不可信输入的资源消耗。当前 JSON 上限 32 MiB、每张贴图单边上限 4,096 像素、所有解码贴图合计 16 Mi 像素、场景上限 50,000 个三角形、输出单边上限 1,024 像素。光栅化还限制候选像素总数。格式错误通过错误返回。

## 构建、安装和验证

- `./build.sh raw` 使用 `CGO_ENABLED=0`，生成 `bin/raw/kde-blockbench-thumbnailer`。
- `./build.sh deb --version X.Y.Z` 生成 `bin/deb/` 下的 `.deb`。
- `./build.sh arch --version X.Y.Z` 使用 `makepkg` 生成 `bin/arch/` 下的 x86-64 `.pkg.tar.zst`。在 Arch 环境以普通用户构建。
- 软件包版本接受 `X.Y.Z` 或 `vX.Y.Z`。未显式指定时依次读取 `RELEASE_TAG` 和 `HEAD` 标签，交互终端也可以输入。二进制发布时同时提供对应源码和构建配方。
- 包管理器安装 CLI、`blockbench.thumbnailer`、`kde-blockbench-thumbnailer.xml` 和许可声明。KIO 要求 6.6+。MIME 类型使用上游的 `model/vnd.blockbench.bbmodel`，数据库由 `shared-mime-info` 更新。
- Dolphin 管理缩略图设置和缓存，一切特权操作必须用户运行。
- 用 `CGO_ENABLED=0 GOPROXY=off go test ./src/bbmodel ./src/cmd/kde-blockbench-thumbnailer` 验证不同版本组结构、UV、深度、透明度和外链贴图。用真实模型检查取景和贴图。打包后检查文件清单、版本、运行依赖和许可正文。使用临时目录验证隔离安装或桌面行为。

## GitHub Release

`.github/workflows/release.yml` 监听远端 `vX.Y.Z` 或 `X.Y.Z` 标签。GitHub runner 使用 Docker 在 Debian 13 和 Arch Linux 的 x86-64 容器中准备发行版构建依赖，使用普通用户运行离线 Go 测试与 `./build.sh <target> --version <tag>`。构建任务验证包内版本、CLI、Dolphin 注册资源和许可文件。Debian 任务同时以 `git archive` 从标签对应的源码生成归档，包含 GPLv3 正文及第三方许可声明。

两个构建任务都成功后，发布任务用 `gh release create --verify-tag` 创建 Release，并附上两个软件包和对应源码。发布从本地 Git 标签推送触发，同一标签的 Release 由工作流创建。仅发布任务拥有 `contents: write` 权限。

## 源码与许可证

项目许可证见 [LICENSE](LICENSE)。移植参考保留 [three-blockbench 的 MIT 声明](LICENSES/three-blockbench.txt)。Go 标准库许可随软件包附带。

- [Blockbench v5.2.4 保存逻辑](https://github.com/JannisX11/blockbench/blob/v5.2.4/js/formats/bbmodel.js)
- [Blockbench v5.2.4 立方体几何和 UV](https://github.com/JannisX11/blockbench/blob/v5.2.4/js/outliner/types/cube.js)
- [Blockbench 格式兼容记录](https://www.blockbench.net/wiki/docs/bbmodel/)
- [three-blockbench 几何与层级架构](https://github.com/Hoodgail/three-blockbench/blob/main/docs/architecture.md)
