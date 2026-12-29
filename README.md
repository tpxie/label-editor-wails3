# 标签工坊 · Go + Wails v3 桌面标签编辑与打印

基于 **Go + Wails v3.2.0** 的 Windows 桌面标签编辑与打印应用：浏览器式的标签模板编辑体验，直接调用宿主机打印机出纸，支持导出带中文字体的矢量 PDF 与模板 JSON 导入导出。

- **无登录**：去掉账号、会话、权限和用户管理，打开即用。
- **宿主机直打**：通过 Windows `winspool.drv` 以 RAW 方式把 TSPL 指令发送到本机已安装的打印机，不依赖 SMB / `smbclient`。
- **单文件 exe**：前端静态资源、字体、图标全部内嵌，数据默认放在 exe 同级 `data\` 目录。
- **无边框桌面窗口**：自定义标题栏，支持拖拽移动、双击最大化/还原、最小化/关闭，窗口边缘可缩放；自动记住窗口大小、位置与最大化状态，下次启动恢复（离屏时自动移回可见屏幕）。

![模板库](docs/screenshots/templates.png)

## 界面预览

| 标签编辑器 | 数据源管理 |
|---|---|
| ![标签编辑器](docs/screenshots/editor.png) | ![数据源管理](docs/screenshots/datasources.png) |
| **打印记录** | **打印设置** |
| ![打印记录](docs/screenshots/print.png) | ![打印设置](docs/screenshots/settings.png) |

---

## 功能特性

- **模板库**：搜索、分类筛选、新建、重命名、复制、删除、JSON 导入/导出、历史版本计数；支持拖动卡片左上角 `⠿` 自定义模板排序并持久化。
- **整张标签旋转**：打印 / PDF / PNG 导出支持整张标签 0°/90°/180°/270° 顺时针旋转（不修改模板本身，90°/270° 自动交换宽高，打印任务重试沿用旋转角度）。
- **可视化编辑器**：Canvas 2D 引擎，支持文本、一维条码、二维码、直线、矩形、图片；属性面板、图层面板、点吸附/对齐参考线、撤销重做、快捷键、原位文本编辑、历史版本查看与回滚。
- **条码码制**：Code 128 / Code 39 / Code 93 / EAN-13 / EAN-8 / UPC-A / UPC-E / ITF / ITF-14 / Codabar / QR（L/M/Q/H）。
- **数据绑定**：数据源支持手动表格与 CSV 导入；模板支持 `{{字段名}}`、`{{@seq}}`、`{{@date}}`、`{{@time}}` 等占位符。
- **批量打印**：按数据源、记录范围、份数生成 TSPL 任务；服务端串行队列执行，可在「打印记录」查看状态、失败原因、重试、下载 `.tspl` 载荷。
- **PDF 导出**：文本/矩形/直线为矢量，中文字体自动子集嵌入；条码/二维码/图片以高分辨率图片嵌入，每条标签一页。
- **图片导出**：编辑器顶栏「导出图片」导出当前预览的单张标签 PNG（默认 2× DPI，与编辑器预览/热敏打印效果一致）。
- **MCP 接口**：内置本机 Streamable HTTP MCP 服务器（默认 `http://127.0.0.1:3000/mcp`，Bearer 令牌认证），提供 23 个 AI 工具：模板 CRUD / 自定义排序 / 历史版本、JSON 导入导出、数据源与 CSV、图片上传、PNG 预览渲染（支持整张旋转）、打印任务提交（支持整张旋转） / 查询 / 重试。
- **JSON 迁移**：导出 `tsc-标签名称.json`，自动内嵌模板引用的图片；导入时严格校验并重新落盘图片。
- **打印参数**：浓度、速度、默认 DPI、默认份数、文本模式（混合 / 全部位图）、序列号起始值。

---

## 快速开始

### 环境要求

- Windows 10 / 11（WebView2 Runtime）
- Go 1.26+
- Wails v3 CLI v3.2.0（可选，用于 `wails3 task` 与图标生成）

### 构建与运行

```powershell
# 方式一：脚本（自动先跑测试）
.\build.ps1

# 方式二：直接 go build
go build -tags production -trimpath -buildvcs=false -ldflags "-w -s -H windowsgui" -o bin\label-editor.exe .

# 方式三：wails3 task
wails3 task build
wails3 task run

# 运行
.\bin\label-editor.exe
```

调试时可用 `go run .`（此时 exe 位于 Go 临时目录，建议设置 `DATA_DIR` 指向项目目录）。

### 数据目录

默认数据保存在 **exe 同级目录的 `data\` 文件夹**，例如 `bin\label-editor.exe` 对应 `bin\data\`；可用环境变量 `DATA_DIR` 覆盖。

```text
bin\
├─ label-editor.exe
└─ data\
   ├─ label-editor.db      SQLite 数据库（模板、版本、数据源、打印任务、设置）
   ├─ window-state.json    窗口位置、大小与最大化状态（下次启动恢复）
   ├─ uploads\             上传的图片
   └─ jobs\                打印任务 TSPL 载荷（job-<id>.tspl）
```

> 备份或迁移只需复制整个 `data\` 目录。`data\` 与 `bin\` 已加入 `.gitignore`。

### MCP 相关环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `MCP_LISTEN` | `127.0.0.1:3000` | 外部 MCP 服务监听地址（仅暴露 `/mcp`）；如需局域网访问可设为 `0.0.0.0:3000`（注意防火墙与令牌安全） |
| `MCP_API_KEY` | 自动生成并保存在 `data\label-editor.db` | MCP 接口 Bearer 访问令牌；设置后优先于设置页生成的令牌，且不能在设置页轮换（需修改环境变量并重启应用） |
| `MCP_PUBLIC_URL` | 按监听地址推导 | 设置页展示/客户端示例中使用的 MCP 地址（如反向代理或局域网 IP 场景，可填 `http://192.168.1.10:3000/mcp`） |

---

## 使用指南

### 首次使用流程

1. 打开应用进入「模板」页。
2. 到「打印设置」选择宿主机上已安装的打印机（留空则跟随 Windows 默认打印机），按现场标签纸调整浓度、速度、DPI、份数等并保存。
3. 到「数据源」手动新建表格或导入 CSV（第一行作为列名，支持逗号/分号/Tab、引号字段、UTF-8 BOM）。
4. 回到「模板」新建模板，填写名称、分类、标签宽高（mm）、间隙与 DPI，进入编辑器；拖动卡片左上角 `⠿` 可调整模板显示顺序（搜索/分类筛选下拖动也会保存）。
5. 添加对象、绑定占位符，顶部「预览数据」可逐条查看替换效果。
6. 保存模板（生成历史快照），点击「打印」选择数据源、记录范围、份数、**整张标签旋转**提交打印，或导出 PDF。
7. 在「打印记录」查看任务状态与失败原因，支持重试与下载 TSPL 载荷。

### 占位符语法

| 写法 | 说明 |
|---|---|
| `{{字段名}}` | 数据源当前行的字段值 |
| `{{@seq}}` | 序列号：每张标签自增 1（起始值取打印设置，可在打印弹窗临时修改） |
| `{{@seq:100:2}}` | 自定义序列号：从 100 开始，每张 +2 |
| `{{@date}}` / `{{@date:yyyy年MM月dd日}}` | 日期，格式可自定义 |
| `{{@time}}` / `{{@time:HH:mm:ss}}` | 时间 |
| `{{@datetime}}` / `{{@now:yyyy/MM/dd HH:mm}}` | 日期时间 |

格式 token：`yyyy yy MM M dd d HH H mm m ss s SSS`。

### 编辑器快捷键

| 操作 | 快捷键 |
|---|---|
| 撤销 / 重做 | `Ctrl+Z` / `Ctrl+Y`（或 `Ctrl+Shift+Z`） |
| 复制 / 剪切 / 粘贴 / 复制一份 | `Ctrl+C` / `Ctrl+X` / `Ctrl+V` / `Ctrl+D` |
| 全选 / 取消选择 | `Ctrl+A` / `Esc` |
| 删除选中 | `Delete` / `Backspace` |
| 微调位置 | 方向键（`Shift` 为 10 倍步长） |
| 保存模板 | `Ctrl+S` |
| 置顶 / 置底 | `Ctrl+]` / `Ctrl+[` |
| 平移画布 | 滚轮，或空格 + 拖拽，或鼠标中键拖拽 |
| 缩放画布 | `+` / `-`（或 `Ctrl+滚轮`、工具栏 −/＋）；`0` 回到 100%；`F` 适应窗口 |
| 编辑文本 | 双击文本对象原位编辑（`Ctrl+Enter` 或点击空白完成，`Esc` 取消） |
| 右键菜单 | 复制/粘贴/层级/居中/删除/适应窗口等 |

- 拖拽时按住 `Alt` 可临时关闭吸附。
- 所有下拉选择器均为自研 `cselect` 组件，未使用原生 `<select>`。
- 文本保留全部空格（行首缩进、连续空格、行尾空格）；含特殊空格排版的文本在 TSPL 中自动走位图渲染，保证与预览一致。

---

## 打印链路

```text
POST /api/print
  → Go 服务端解析模板 / 数据源，展开占位符、记录范围与份数
  → 生成 TSPL（原生 TEXT/BARCODE/QRCODE/BAR/BOX + 1bit BITMAP 回退）
  → 任务入库 print_jobs（queued），载荷写入 data\jobs\job-<id>.tspl
  → 串行队列：queued → sent
  → winspool.drv:
       OpenPrinterW(打印机名)
       StartDocPrinterW(docName, "RAW")
       StartPagePrinter → WritePrinter(TSPL 字节) → EndPagePrinter → EndDocPrinter → ClosePrinter
  → done / failed（error 记录失败原因）
```

### 打印机选择

- 目标打印机优先使用「打印设置」里的 `printerName`；留空时使用 Windows 默认打印机；都没有则任务失败并提示配置。
- 打印机列表通过 `EnumPrintersW`（本地 + 已连接，Level 4）枚举，默认打印机通过 `GetDefaultPrinterW` 获取。
- 应用重启时：`sent` 任务标记为失败「应用重启，任务中断」，`queued` 任务重新入队。
- 所有打印任务在应用内串行提交，避免多任务并发操作同一台打印机。

### TSPL 混合渲染策略

| 对象 | 打印方式 |
|---|---|
| 一维码 / 二维码（未旋转、内容为可安全写入 TSPL 双引号的 ASCII） | 原生 `BARCODE` / `QRCODE` 指令 |
| 旋转、含中文/引号等或原生模块装不下 | Go 服务端渲染 1bit 位图 → `BITMAP` |
| 英文/数字文本（纯 ASCII、无引号/反斜杠、未旋转、混合模式） | 原生 `TEXT` 内置点阵字体 |
| 中文 / 特殊字符 / 旋转文本 / 特殊空格 / 全部位图模式 | Noto Sans SC 渲染为 1bit 位图 → `BITMAP` |
| 矩形 | 填充 `BAR` / 边框 `BOX` |
| 水平/垂直实线 | `BAR` |
| 虚线/点线/点划线/斜线/图片 | `BITMAP`（图片按阈值 + 误差扩散抖动） |

- 每个标签输出 `CLS ... PRINT 1,1`，任务头包含 `SIZE` / `GAP` / `DIRECTION 1` / `REFERENCE 0,0` / `DENSITY` / `SPEED`。
- **整张标签旋转**：`POST /api/print`、`POST /api/export/pdf`、`POST /api/export/image` 均支持 `rotation` 参数（0/90/180/270，默认 0）。旋转时坐标系与页面一起顺时针旋转，90°/270° 交换宽高（TSPL `SIZE`、PDF/PNG 页面尺寸同步交换），对象自身旋转角度累加；打印任务会记录旋转角度并在重试时沿用。
- `BITMAP` 第 3 个参数为行宽字节数，位极性 `0 = 黑点、1 = 空白`，行末填充位为 1，并自动裁剪到页面范围。
- **状态口径**：`done` 表示 Windows 打印后台处理程序接受了 RAW 数据写入，**不代表打印机已确认出纸**；请到打印机旁确认。

---

## 模板 JSON 导入导出

- **导出入口**：模板库卡片「导出 JSON」、编辑器顶栏 `{}` 按钮。
- **导出文件名**：`tsc-标签名称.json`（自动替换 `/\:*?"<>|` 等非法字符，中文和空格保留）。
- **导出格式**（version=1）：

```json
{
  "format": "tsc-label-template",
  "version": 1,
  "exportedAt": "2026-12-21T08:00:00.000Z",
  "name": "标签名称",
  "category": "分类",
  "doc": { "page": { "widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203 }, "objects": [] },
  "images": {
    "/uploads/img_xxx.png": { "mime": "image/png", "data": "data:image/png;base64,..." }
  }
}
```

- 导出时自动读取模板引用的图片并以 base64 data URL 内嵌到 `images`，换一台电脑导入不会丢图。
- **导入入口**：模板库「导入 JSON」选择 `tsc-*.json`（最大 35MB）→ 前端校验并弹出摘要确认 → `POST /api/templates/import` 创建新模板并打开编辑器。
- **校验规则**（前端 `shared/templateJson.js` 与 Go 端 `template_import.go` 共用规则，服务端为最终权威）：
  - `format` 必须为 `tsc-label-template`，`version` 必须为 `1`；
  - `name` 必填（≤100 字符），`category` 可选（≤50 字符）；`doc.page` 宽高 5–1000mm、间隙 0–100mm、DPI 100–1200 整数；
  - `objects` 最多 1000 个，`id` 唯一且为 1–64 位合法字符，`type` 为 text/barcode/qr/line/rect/image，`x/y` -1000–1000，`w/h` 0–2000，`rotation` 仅 0/90/180/270；
  - 按类型严格校验内容长度、字号、字重、对齐、线型线宽、条码码制、二维码纠错等级、图片适配方式与阈值等；
  - `images` 最多 50 张，`mime` 与 data URL 一致，单张 ≤15MB、总大小 ≤25MB；服务端会真正解码校验图片；
  - 导入时内嵌图片重新落盘并改写对象 `src`；引用了未内嵌的图片时要求当前 `data\uploads\` 已存在该文件；
  - 导入失败会清理本次已写入的新图片；错误按字段路径列出（如前 8 条）。

---

## MCP 接口（AI 助手集成）

系统内置一个 **MCP（Model Context Protocol）Streamable HTTP 无状态服务器**，AI 助手 / Agent 可以直接读取与编辑标签模板、管理数据源与图片、渲染标签 PNG 预览，以及提交 TSPL 打印任务。

### 连接方式

- **传输**：Streamable HTTP（无状态，仅支持 `POST`），默认监听独立的本机端口 `http://127.0.0.1:3000/mcp`（仅暴露 `/mcp`，不暴露 `/api/*` 与本机设置配置）。
- **监听地址**：默认 `127.0.0.1:3000`，可用环境变量 `MCP_LISTEN` 修改（如 `0.0.0.0:3000` 允许局域网客户端访问）；端口被占用时服务启动失败，设置页 MCP 卡片会显示错误提示。
- **认证**：请求头 `Authorization: Bearer <MCP 令牌>`；令牌不对或缺失返回 `401`；接口关闭时所有 `/mcp` 请求返回 `403`。
- **令牌管理**：在「打印设置 → 🔌 MCP 接口」可查看/复制服务地址与令牌、启用或关闭接口、重新生成令牌（旧令牌立即失效）、复制客户端配置示例。首次启动自动生成令牌并保存在本机 SQLite `settings` 表（`mcpToken` / `mcpEnabled`）。
- 也可通过环境变量 `MCP_API_KEY` 指定令牌（优先级高于页面生成，适合固定部署）；使用环境变量时页面不可轮换，修改后需重启应用。
- 客户端配置示例（设置页可一键复制；不同客户端字段名略有差异，如 VS Code 使用 `servers`，OpenCode 使用 `mcp` 配置段，请按客户端文档调整）：

```json
{
  "mcpServers": {
    "label-editor": {
      "type": "http",
      "url": "http://127.0.0.1:3000/mcp",
      "headers": { "Authorization": "Bearer <MCP 令牌>" }
    }
  }
}
```

### 可用工具（23 个）

| 类别 | 工具 |
|---|---|
| 指南 | `get_guide`（首次使用先调用：文档结构、对象字段、占位符语法、推荐流程） |
| 模板 | `list_templates`、`get_template`、`create_template`、`update_template`、`delete_template`、`duplicate_template`、`reorder_templates`（自定义排序）、`list_template_versions`、`restore_template_version` |
| JSON 导入导出 | `export_template_json`（返回 `tsc-标签名称.json` 与 JSON 对象）、`import_template_json`（严格校验并导入） |
| 数据源 | `list_data_sources`、`get_data_source`、`save_data_source`、`import_csv_data_source`、`delete_data_source` |
| 图片 | `list_uploads`、`upload_image`（base64，支持 PNG/JPEG/GIF/BMP/WEBP，≤15MB） |
| 渲染 | `render_label_image`（单张标签 PNG 预览，默认 2 倍分辨率，支持 `rotation` 整张旋转，直接返回图片内容） |
| 打印 | `print_label`（提交打印任务，支持 `rotation` 整张旋转）、`list_print_jobs`、`retry_print_job` |

- 所有 `doc` 与编辑器文档结构一致，`create_template` / `update_template` / `import_template_json` 均执行严格校验；`render_label_image` 只支持单张标签（`recordRange` 限定为 1 条且份数为 1）。
- `print_label` 会真实提交到本机打印机队列，AI 客户端请确认文案后再调用；打印任务状态 `done` 仅表示已成功提交到 Windows 打印队列。

### 手动验证

```bash
curl -s http://127.0.0.1:3000/mcp \
  -H "Authorization: Bearer <MCP 令牌>" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'
```

### 安全说明

- MCP 令牌等同于可操作全部模板 / 数据源 / 打印能力的服务账号，请仅在可信环境使用，不要提交到代码库；泄露后请立即在设置页重新生成或关闭 MCP 接口。
- 本应用无登录体系，`/api/mcp/config` 仅通过 Wails 应用内部页面访问；外部独立监听的 MCP 服务只暴露 `/mcp`。默认仅绑定 `127.0.0.1`；若绑定 `0.0.0.0`，请自行配置防火墙和可信网络。

---

## PDF 导出

- 使用 `github.com/go-pdf/fpdf`，嵌入 Noto Sans SC Regular / Bold（自动字体内嵌），`mm → pt` 精确换算，每条标签一页。
- 文本为矢量可复制/可搜索；矩形与直线为矢量；条码/二维码/图片以高分辨率 PNG 嵌入。
- 入口：编辑器「导出 PDF」（当前预览的 1 张）；打印弹窗「导出 PDF」（按所选数据源/范围/份数/整张标签旋转批量导出，页面尺寸与内容方向同步变化）。
- 接口 `POST /api/export/pdf` 支持 `rotation`（0/90/180/270，默认 0）。

### 图片导出（PNG）

- **入口**：编辑器顶栏「导出图片」按钮，导出当前预览记录（含数据绑定结果；有未保存修改会先自动保存）。
- **文件名**：`tsc-标签名称.png`（非法文件名字符替换规则同 JSON 导出）。
- **渲染**：Go 服务端使用 `fogleman/gg` + Noto Sans SC 渲染，默认 `scale=2`（如 203 dpi 模板导出 406 dpi，60×40 mm → 959×639 px），单边最大 4096 px；效果与编辑器预览/热敏打印一致：白底黑字、框内裁剪、旋转、条码/二维码、虚线/点划线、图片阈值 + 抖动。
- **接口**：`POST /api/export/image`，参数同 PDF 导出（含 `rotation` 整张标签旋转），额外支持 `scale`（1–4，默认 2）与 `keepUnresolved`（编辑器导出传 `true`）。仅支持单张标签（记录范围 1 条且份数 1），多张请使用 PDF 导出；旋转 90°/270° 时输出图片宽高互换；返回头包含 `X-Image-Width` / `X-Image-Height` / `X-Image-Dpi`。

---

## 项目结构

```text
├─ main.go                 Wails v3 应用入口（无边框窗口、AssetServer、生命周期）
├─ window_state.go         窗口大小/位置/最大化状态持久化与屏幕边界校验
├─ assets.go               go:embed 前端资源与字体（字体 gzip 内嵌、运行时解压）
├─ config.go               数据目录（exe 同级 data/，支持 DATA_DIR）
├─ db.go                   SQLite（modernc.org/sqlite，纯 Go，无 CGO）建表与迁移
├─ server.go               HTTP 路由、静态资源、字体路由、错误处理
├─ model.go                条码码制、默认设置、TSPL 内置字体等常量
├─ docvalidation.go        文档 JSON 规范化校验
├─ placeholders.go         占位符解析与日期格式化
├─ textlayout.go           文本换行排版（服务端与 PDF 共用）
├─ printbits.go            灰度 / 抖动 / 1bit 打包、fitRect
├─ geometry.go / linestyle.go
├─ fonts.go                内嵌 Noto Sans SC 加载（opentype）
├─ barcode.go              条码/二维码编码（boombuler/barcode，含 UPC-A/UPC-E/ITF-14 适配）
├─ rendering.go            文本 / 条码 / 线条 / 图片 → 1bit 位图
├─ tspl.go                 TSPL 生成器（混合渲染、位图裁剪）
├─ print_service.go        占位符展开、记录范围、份数、批量标签构建
├─ print_transform.go      整张标签打印/导出旋转（0/90/180/270 坐标与页面尺寸变换）
├─ settings.go             设置读写（打印机名称 + TSPL 参数/默认值）
├─ printer.go / printer_windows.go / printer_other.go
│                          打印机枚举 / 默认打印机 / RAW 打印（winspool.drv）
├─ print_queue.go          SQLite 打印任务串行队列、重启恢复、状态更新
├─ routes_templates.go     模板 CRUD / 复制 / 自定义排序 / 历史版本 / 回滚
├─ template_import.go      模板 JSON 严格校验与导入（内嵌图片落盘、src 改写、失败清理）
├─ routes_datasources.go   数据源 CRUD / CSV 导入
├─ routes_uploads.go       图片上传 / 列表 / 删除 / 访问
├─ routes_settings.go      设置读取（含打印机列表）与保存
├─ routes_print.go         打印提交 / 任务列表 / 详情 / 载荷下载 / 重试 / PDF 导出
├─ mcp_guide.go            MCP 使用指南（get_guide 返回内容）
├─ mcp_config.go           MCP 开关与访问令牌管理（settings 表 / MCP_API_KEY）
├─ mcp_http.go             /mcp Streamable HTTP JSON-RPC 入口（Bearer 认证、无状态）
├─ mcp_tools.go            23 个 MCP 工具定义、JSON Schema 与处理器
├─ pdf.go                  PDF 生成（fpdf + 内嵌中文字体）
├─ image_export.go         单张标签 PNG 图片导出（gg 画布、2× 分辨率、单边最大 4096 px）
├─ csv.go                  CSV 解析
├─ assets/fonts/           Noto Sans SC Regular/Bold TTF 与 .ttf.gz（SIL OFL 1.1）
├─ build/                  exe 图标、manifest、版本信息
├─ docs/screenshots/       README 界面截图
├─ frontend/dist/          前端页面、JS、CSS、vendor、shared（已构建，直接内嵌）
├─ label-editor_windows_amd64.syso   Windows 图标/版本资源（自动链接进 exe）
└─ *_test.go               单元测试与接口端到端测试（模拟打印机）
```

### SQLite 表

- `templates`：模板主表（名称、分类、doc_json、width_mm、height_mm、`sort_order` 自定义排序值、时间戳）
- `template_versions`：保存 / 恢复 / 导入产生的历史快照
- `data_sources`：手动表格 / CSV 数据源（columns_json、rows_json）
- `print_jobs`：打印任务（模板/数据源快照、份数、标签总数、记录范围、状态、载荷摘要、错误、参数）
- `settings`：打印机名称、浓度/速度、默认 DPI/份数、文本模式、序列号起始值

### 主要 API

```text
GET  /api/health
GET  /api/templates?q=&category=           GET  /api/templates/categories
POST /api/templates                        POST /api/templates/import
POST /api/templates/reorder                （自定义排序，ids 数组）
GET  /api/templates/{id}                   PUT  /api/templates/{id}
DELETE /api/templates/{id}                 POST /api/templates/{id}/duplicate
GET  /api/templates/{id}/versions          POST /api/templates/{id}/versions/{vid}/restore
GET  /api/datasources                      POST /api/datasources
POST /api/datasources/import-csv           GET/PUT/DELETE /api/datasources/{id}
GET  /api/uploads                          POST /api/uploads
DELETE /api/uploads/{name}                 GET  /uploads/{name}
GET  /api/settings                         PUT  /api/settings
GET  /api/mcp/config                       PUT  /api/mcp/config
POST /mcp                                   （Streamable HTTP MCP，Bearer 令牌；独立监听 MCP_LISTEN）
POST /api/print                            GET  /api/print-jobs?status=&limit=&templateId=
GET  /api/print-jobs/{id}                  GET  /api/print-jobs/{id}/payload
POST /api/print-jobs/{id}/retry            POST /api/export/pdf
POST /api/export/image
```

---

## 测试

```powershell
go test ./...
```

测试覆盖：占位符/日期格式化、记录范围与份数、文档规范化、全部条码码制编码、TSPL 生成（原生/位图/裁剪/旋转/文本模式）、CSV 解析、模板 JSON 校验与导入接口、设置读写、图片上传、模板 CRUD/版本/回滚、模板自定义拖拽排序与旧库 sort_order 迁移、整张标签旋转（坐标变换、TSPL/PDF/PNG 尺寸与任务重试）、打印任务提交→队列发送→完成/失败、载荷下载、重试、PDF 导出、单张 PNG 图片导出（尺寸/DPI 头/多张拒绝/空白条码错误）、窗口状态读写与多屏/离屏边界校验、MCP 配置/令牌/开关/协议（initialize / tools/list / tools/call / 通知 / 错误码）、23 个 MCP 工具端到端与独立监听端口访问、错误分支。

> 测试中的打印机枚举、默认打印机、打印发送全部使用桩实现（`PrintQueue.sender` 等）；若误触真实打印接口测试会直接失败。

---

## 开发约定

开发与协作约定（**严禁开发测试调用真实打印机**、构建、图标、字体、数据库、前后端/JSON 同步规则等）见 [AGENTS.md](AGENTS.md)。

## 许可与致谢

- 字体 Noto Sans SC 采用 SIL Open Font License 1.1，见 `assets/fonts/LICENSE.txt`。
- 前端依赖 Alpine.js（MIT）、bwip-js（MIT），已随项目放在 `frontend/dist/vendor/`，离线可用。
