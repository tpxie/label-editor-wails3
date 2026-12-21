# 标签工坊 · Go + Wails v3 桌面版

参考原 Node.js / Express 项目（`E:\code\ai\tsc`）改写为 **Go + Wails v3.1.0** 的 Windows 桌面应用：

- **移除登录与用户体系**：无登录页、会话 Cookie、用户管理、管理员权限；打开即用。
- **打印调用宿主机打印机**：应用运行在 Windows 本机，通过 `winspool.drv`（Windows 打印后台处理程序）把 TSPL 原始指令以 `RAW` 数据类型发送到当前电脑已安装的打印机，不再使用 `smbclient` / SMB 共享。
- **保留原有业务能力**：模板库、Canvas 可视化编辑器（文本 / 条码 / 二维码 / 直线 / 矩形 / 图片）、占位符、数据源（手动表格 / CSV 导入）、模板历史版本与回滚、批量打印、打印记录 / 重试 / 下载 TSPL 载荷、导出带中文字体的矢量 PDF、**模板 JSON 导入导出（内嵌图片）**。
- **单文件桌面程序**：前端静态资源、Noto Sans SC 字体全部内嵌进 exe；数据默认保存在 exe 同级目录的 `data` 文件夹下。
- **无边框窗口**：Wails 窗口启用 `Frameless: true`，各页面通过 `frontend/dist/js/windowchrome.js` 注入自定义标题栏，支持拖拽移动、双击最大化/还原、最小化、最大化/还原与关闭按钮；窗口边缘仍可拖拽缩放。
- **exe 图标与版本信息**：`build/windows/icon.ico`（多尺寸图标，源图 `build/appicon.png`）、`build/windows/info.json`、`build/windows/wails.exe.manifest` 通过 `wails3 generate syso` 生成 `label-editor_windows_amd64.syso`，`go build` 会自动将其链接进 exe（任务栏、Alt+Tab、资源管理器图标与文件属性均生效）。重新生成：`wails3 task icons`。

> ⚠️ 开发约定：开发与自动化测试期间**严禁调用真实本地打印机**。`go test ./...` 中的打印相关测试全部使用模拟发送器（`PrintQueue.sender` 桩）和桩打印机列表，不会访问 `winspool.drv` 的打印接口。实际出纸测试由使用者在真实环境中进行。

---

## 1. 构建与运行

环境要求：Go 1.26+（本机使用 Go 1.27）、Windows 10/11、WebView2 Runtime（Win11 自带，Win10 可安装 Evergreen Runtime）、Wails v3 CLI（v3.1.0，可选）。

```powershell
# 方式一：脚本构建（会先跑测试，再构建）
.\build.ps1

# 方式二：直接 go build
go build -tags production -trimpath -buildvcs=false -ldflags "-w -s -H windowsgui" -o bin\label-editor.exe .

# 方式三：wails3 task
wails3 task build
wails3 task run

# 运行
.\bin\label-editor.exe
```

- Wails v3 依赖固定为 `github.com/wailsapp/wails/v3 v3.1.0`（见 `go.mod`）。
- 应用入口 `main.go`：使用 `application.New` 创建 Wails 应用，把 Go 的 `http.Handler` 挂到 `Assets.Handler`，因此前端仍通过同源 `/api/...` 调用后端，无需额外生成 Wails 绑定。
- 数据目录：默认 `<exe 所在目录>\data`（例如 `bin\label-editor.exe` 对应 `bin\data\`），包含 `label-editor.db`（SQLite）、`uploads/`、`jobs/`。可用环境变量 `DATA_DIR` 覆盖（`go run` 调试时 exe 位于临时目录，建议设置 `DATA_DIR` 指向项目目录）。

### 调试（带控制台日志）

```powershell
go run .
```

---

## 2. 首次使用流程

1. 打开应用即进入「模板」页（无登录）。
2. 打开「**打印设置**」：页面会枚举当前 Windows 已安装的打印机，选择目标打印机（留空则跟随系统默认打印机），按现场标签纸调整浓度、速度、默认 DPI、默认份数、序列号起始值，保存。
3. 打开「**数据源**」：手动新建表格，或导入 CSV（第一行作为列名，支持逗号 / 分号 / Tab、带引号字段、UTF-8 BOM）。
4. 回到「**模板**」→「新建模板」：填写名称、分类、标签宽高（mm）、间隙、DPI。
5. 在编辑器添加文本 / 条码 / 二维码 / 直线 / 矩形 / 图片，右侧属性面板调整内容与样式；顶部「预览数据」可按记录查看占位符替换效果。
6. 点击「**保存**」生成历史快照；点击「**打印**」选择数据源、记录范围、份数，提交打印或导出批量 PDF。
7. 「**打印记录**」查看任务状态与错误，失败/已完成任务可重试（复用原始 TSPL 载荷），可下载 `.tspl` 排查。

### 占位符语法（与原项目一致）

| 写法 | 说明 |
|---|---|
| `{{字段名}}` | 数据源当前行的字段值 |
| `{{@seq}}` | 序列号：每张标签自增 1（起始值取打印设置，可在打印弹窗临时修改） |
| `{{@seq:100:2}}` | 自定义序列号：从 100 开始，每张 +2 |
| `{{@date}}` / `{{@date:yyyy年MM月dd日}}` | 日期，格式可自定义 |
| `{{@time}}` / `{{@time:HH:mm:ss}}` | 时间 |
| `{{@datetime}}` / `{{@now:yyyy/MM/dd HH:mm}}` | 日期时间 |

格式 token：`yyyy yy MM M dd d HH H mm m ss s SSS`。

---

## 3. 打印链路

```
前端提交打印 POST /api/print
  → Go 服务端解析模板 / 数据源，展开占位符、记录范围与份数
  → 生成 TSPL（混合渲染：原生 TEXT/BARCODE/QRCODE/BAR/BOX + 1bit BITMAP 回退）
  → 任务入库 print_jobs（queued），载荷写入 jobs/job-<id>.tspl
  → 串行队列取出任务：queued → sent
  → winspool.drv:
       OpenPrinterW(打印机名)
       StartDocPrinterW(docName, "RAW")
       StartPagePrinter → WritePrinter(TSPL 字节) → EndPagePrinter → EndDocPrinter → ClosePrinter
  → done / failed（error 记录失败原因）
```

- 目标打印机：优先使用「打印设置」里的 `printerName`；留空时使用 Windows 默认打印机；都没有则任务失败并提示到设置页配置。
- 打印机列表枚举：`EnumPrintersW`（本地 + 已连接打印机，Level 4）；默认打印机：`GetDefaultPrinterW`。
- 应用重启时：`sent` 状态任务标记为失败「应用重启，任务中断」，`queued` 任务重新入队。
- 打印任务在应用内串行提交，避免多任务并发操作同一台打印机。
- TSPL 渲染策略：
  - 一维码 / 二维码（未旋转且内容为可安全写入 TSPL 双引号的 ASCII）→ 原生 `BARCODE` / `QRCODE`；
  - 旋转、含中文/引号等 → Go 服务端编码为 1bit 位图 → `BITMAP`；
  - 英文/数字文本（纯 ASCII、无引号/反斜杠、未旋转，且混合模式）→ 原生 `TEXT`；含中文、旋转、特殊空格或「全部位图」模式 → Noto Sans SC 渲染为 `BITMAP`；
  - 矩形 → `BAR` / `BOX`；水平/垂直实线 → `BAR`；虚线/点线/点划线/斜线/图片 → `BITMAP`。
- `BITMAP` 按 TSPL 手册输出：第 3 个参数为行宽字节数，位极性 0 = 黑点、1 = 空白，行末填充位为 1，并自动裁剪到页面范围内。

> 状态口径：`done` 表示 Windows 打印后台处理程序接受了 RAW 数据写入，**不代表打印机已确认出纸**；请到打印机旁确认。失败原因会写入打印记录，可一键重试。

---

## 4. 模板 JSON 导入导出

- **导出入口**：模板库卡片「导出 JSON」、编辑器顶栏 `{}` 按钮。
- **导出文件名**：`tsc-标签名称.json`（自动替换 `/\:*?"<>|` 等非法文件名字符；中文、空格保留）。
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

- 导出时会读取模板中图片对象引用的上传图片并以 base64 data URL 内嵌到 `images`，换一台电脑/数据目录导入也不会丢图。
- **导入入口**：模板库页「导入 JSON」选择 `tsc-*.json`（最大 35MB）→ 浏览器先做一次校验并弹出摘要确认 → 确认后调用 `POST /api/templates/import` 创建一个新模板并直接进入编辑器。
- **校验规则**（前端 `shared/templateJson.js` 与 Go 后端 `template_import.go` 两端都会校验，服务端为最终权威）：
  - 必须是合法 JSON 对象，`format` 必须为 `tsc-label-template`，`version` 必须为 `1`，不支持的版本直接拒绝；
  - `name` 必填（≤100 字符），`category` 可选（≤50 字符）；`doc.page` 宽高 5–1000mm、间隙 0–100mm、DPI 为 100–1200 的整数；
  - `objects` 最多 1000 个；每个对象必填 `id`（唯一、1–64 位合法字符）、`type`（text/barcode/qr/line/rect/image）、`x`、`y`（-1000–1000）、`w`、`h`（0–2000）；`rotation` 只能是 0/90/180/270；
  - 按类型校验：文本内容 ≤5000 字符、字号 0.5–300、字重/对齐/行高/换行；条码码制必须为系统支持列表之一、内容 ≤1000；二维码纠错 L/M/Q/H、内容 ≤2000；直线线型 solid/dashed/dotted/dashdot 及线宽/虚线参数；矩形线宽与填充；图片路径必须为 `/uploads/...` 或空、适配方式、阈值 0–255 等；
  - `images` 最多 50 张，键必须为合法 `/uploads/...` 路径，`mime` 与 data URL 类型必须一致，单张不超过 15MB、总大小不超过 25MB，base64 格式严格检查；服务端还会真正解码图片验证是否有效；
  - 导入时内嵌图片会重新写入上传目录并分配新文件名，文档中的 `src` 自动改写；如果对象引用了未内嵌的图片路径，仅当该图片在当前本机上传目录已存在时才允许，否则拒绝导入；失败时会清理本次已写入的新图片；
  - 校验错误会按字段路径逐条列出（如 `doc.objects[2].fontSize：必须在 0.5–300 之间`），最多展示前 8 条。

---

## 5. PDF 导出

- 使用 Go 库 `github.com/go-pdf/fpdf`，嵌入 Noto Sans SC Regular / Bold TTF（自动子集化），页面按 `mm → pt` 精确换算，每条标签一页。
- 文本为矢量可复制/可搜索；矩形与直线为矢量；条码 / 二维码 / 图片以高分辨率 PNG 嵌入。
- 入口：编辑器顶部「导出 PDF」（当前预览的 1 张）；打印弹窗「导出 PDF」（按所选数据源/范围/份数批量导出）。

---

## 6. 后端结构（Go 单包 main）

```
├─ main.go                 Wails v3 应用入口（窗口、AssetServer、生命周期）
├─ assets.go               go:embed 前端静态资源与内嵌字体
├─ config.go               数据目录 / 数据库 / 上传 / 任务目录
├─ db.go                   SQLite（modernc.org/sqlite，纯 Go，无 CGO）建表与迁移
├─ server.go               HTTP 路由、静态资源、错误处理
├─ model.go                条码码制、默认设置、TSPL 内置字体等模型常量
├─ docvalidation.go        文档 JSON 规范化校验
├─ placeholders.go         占位符解析与日期格式化
├─ textlayout.go           文本换行排版（服务端与 PDF 共用）
├─ printbits.go            灰度 / 抖动 / 1bit 打包、fitRect
├─ geometry.go / linestyle.go
├─ fonts.go                内嵌 Noto Sans SC 加载（opentype）
├─ barcode.go              条码/二维码编码（boombuler/barcode，含 UPC-A/UPC-E/ITF-14 适配）
├─ rendering.go            文本/条码/线条/图片 → 1bit 位图
├─ tspl.go                 TSPL 生成器（混合渲染、位图裁剪）
├─ print_service.go        占位符展开、记录范围、份数、批量标签构建
├─ settings.go             设置读写（仅打印机名 + TSPL 参数/默认值）
├─ printer.go / printer_windows.go / printer_other.go
│                          Windows 打印机枚举 / 默认打印机 / RAW 打印（winspool.drv）
├─ print_queue.go          SQLite 打印任务串行队列、重启恢复、状态更新
├─ routes_templates.go     模板 CRUD / 复制 / 历史版本 / 回滚
├─ template_import.go      模板 JSON 严格校验与导入（内嵌图片解码落盘、src 改写、失败清理）
├─ routes_datasources.go   数据源 CRUD / CSV 导入
├─ routes_uploads.go       图片上传 / 列表 / 删除 / 访问
├─ routes_settings.go      设置读取（含打印机列表）与保存
├─ routes_print.go         打印提交 / 任务列表 / 详情 / 载荷下载 / 重试 / PDF 导出
├─ pdf.go                  PDF 生成（fpdf + 内嵌中文字体）
├─ csv.go                  CSV 解析
├─ assets/fonts/           Noto Sans SC Regular/Bold（SIL OFL 1.1，见 LICENSE.txt）；构建时内嵌 .ttf.gz 并在运行时解压
├─ frontend/dist/          前端静态页面、JS、CSS、vendor（已移除 login.html/login.js/usermenu.js）；shared/templateJson.js 为前后端共用 JSON 格式校验
└─ *_test.go               单元测试与接口端到端测试（模拟打印机）
```

### SQLite 表

- `templates`：模板主表（名称、分类、doc_json、width_mm、height_mm、时间戳）；JSON 导入复用同一张表并生成首条历史快照
- `template_versions`：保存/恢复产生的历史快照
- `data_sources`：手动表格 / CSV 数据源（columns_json、rows_json）
- `print_jobs`：打印任务（模板/数据源快照、份数、标签总数、记录范围、状态、载荷摘要、错误、参数）
- `settings`：打印机名称、浓度/速度、默认 DPI/份数、文本模式、序列号起始值
- 原 `users` / `sessions` 表及登录、用户管理相关路由与前端脚本已全部移除。

### 主要 API

```
GET  /api/health
GET  /api/templates?q=&category=           GET  /api/templates/categories
POST /api/templates                        POST /api/templates/import
GET  /api/templates/{id}
PUT  /api/templates/{id}                   DELETE /api/templates/{id}
POST /api/templates/{id}/duplicate
GET  /api/templates/{id}/versions          POST /api/templates/{id}/versions/{vid}/restore
GET  /api/datasources                      POST /api/datasources
POST /api/datasources/import-csv           GET/PUT/DELETE /api/datasources/{id}
GET  /api/uploads                          POST /api/uploads
DELETE /api/uploads/{name}                 GET  /uploads/{name}
GET  /api/settings                         PUT  /api/settings   （返回/保存本机打印机列表与参数）
POST /api/print                            GET  /api/print-jobs?status=&limit=&templateId=
GET  /api/print-jobs/{id}                  GET  /api/print-jobs/{id}/payload
POST /api/print-jobs/{id}/retry            POST /api/export/pdf
```

---

## 7. 测试

```powershell
go test ./...
```

测试内容：

- 占位符解析、日期格式化、记录范围与份数解析；
- 文档规范化校验（默认值、范围裁剪、类型白名单）；
- 全部条码码制编码（Code128 / Code39 / Code93 / EAN-13 / EAN-8 / UPC-A / UPC-E / ITF / ITF-14 / Codabar / QR）；
- TSPL 生成（原生指令、位图回退、裁剪、旋转、文本模式）；
- CSV 解析（引号、换行、分隔符、错误处理）；
- 模板 JSON 解析校验（格式/版本/对象字段/图片 data URL 等错误路径）、导入接口端到端（内嵌图片落盘与 `src` 改写、已存在图片复用、非法图片拒绝、失败清理）；
- 接口端到端：设置读写、CSV 导入数据源、图片上传、模板 CRUD / 版本 / 回滚、打印任务提交 → 队列发送 → 完成 / 失败、载荷下载、重试、PDF 导出、错误分支。

**测试不会调用真实打印机**：`listSystemPrinters`、`getSystemDefaultPrinter`、`PrintQueue.sender` 在测试中均被替换为桩实现；若误调用真实打印接口测试会直接失败。
