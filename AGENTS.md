# 开发约定（Agent 须知）

本项目是参考 `E:\code\ai\tsc`（Node.js / Express + 静态前端）改写的 **Go + Wails v3.2.0** Windows 桌面应用。

## 1. 打印相关硬性约定

- **开发与自动化测试期间严禁调用真实本地打印机。**
- 不要运行会触发 `winspool.drv` 真实打印的代码或手动测试；实际出纸测试由用户在真实环境中完成。
- 所有打印相关测试必须继续使用桩实现：
  - `listSystemPrinters`、`getSystemDefaultPrinter`、`sendRawPrint` 在测试中被替换（见 `api_test.go` 的 `setupTestApp`）；
  - `PrintQueue.sender` 在测试中替换为模拟发送器；
  - 如新增打印路径，必须提供可注入/可替换的发送函数，并在测试中断言未触达真实打印机。
- 打印接口在 `printer_windows.go`（`OpenPrinterW` / `StartDocPrinterW("RAW")` / `WritePrinter`），非 Windows 桩在 `printer_other.go`，不要在业务代码里绕过队列直接打印。

## 2. 构建与测试

```powershell
# 跑全部测试（禁止触发真实打印机）
go test ./...

# 构建生产 exe（Wails production 标签 + 隐藏控制台 + strip 符号）
go build -tags production -trimpath -buildvcs=false -ldflags "-w -s -H windowsgui" -o bin\label-editor.exe .

# 或
wails3 task build
.\build.ps1
```

- 输出可执行文件：`bin\label-editor.exe`。
- Wails 依赖固定为 `github.com/wailsapp/wails/v3 v3.2.0`，升级需同步验证 Windows 无边框窗口、图标资源与 AssetServer 行为。
- exe 图标/版本信息由根目录 `label-editor_windows_amd64.syso` 自动链接；修改 `build/appicon.png`、`build/windows/icon.ico`、`build/windows/info.json`、`build/windows/wails.exe.manifest` 后执行 `wails3 task icons` 重新生成 syso。不要删除该 syso。

## 3. 数据目录与数据库

- 默认数据目录为 **exe 同级目录下的 `data\`**（`config.go`：`os.Executable()` 所在目录 + `data`），可用环境变量 `DATA_DIR` 覆盖。
  - `data\label-editor.db`（SQLite，WAL 模式）
  - `data\uploads\`（上传图片）
  - `data\jobs\`（打印载荷 `job-<id>.tspl`）
  - `data\window-state.json`（窗口位置、大小、最大化状态，见 `window_state.go`）
- `go run .` 调试时 exe 位于临时目录，建议显式设置 `DATA_DIR`。
- 测试必须使用 `t.TempDir()` 构造独立 `Config`，不要读写真实 `data` 目录或用户的 `%APPDATA%`。
- SQLite 连接池限制为单连接（`db.SetMaxOpenConns(1)`）：
  - **不要在 `rows.Next()` 遍历未关闭结果集时执行新的查询**（例如在循环内调用会查 `template_versions` 的 `templateSummary`），会死锁导致接口卡住、页面一直加载。
  - 先扫描并 `rows.Close()` 收集完数据，再执行依赖查询。
- 不引入登录/用户/会话功能；`/api/auth`、`/api/users`、`users` / `sessions` 表已按要求移除，不要恢复。

## 4. 前后端边界与资源

- Wails 入口 `main.go`：`application.New` 的 `Assets.Handler = srv.Handler()`；前端通过同源 `/api/...` 调后端，不生成 Wails 绑定。
- 前端是 `frontend/dist/` 下的纯静态页面 + Alpine.js + 原生 JS，**已构建好直接内嵌**（`assets.go` 的 `//go:embed all:frontend/dist`），没有 Vite/npm 构建步骤。修改前端后直接重新 `go build` 即可。
- 共用共享脚本位于 `frontend/dist/shared/`（`model.js`、`geometry.js`、`placeholders.js`、`textlayout.js`、`printbits.js`、`lineStyle.js`、`templateJson.js`）。其中 `templateJson.js` 与参考项目 `E:\code\ai\tsc\shared\templateJson.js` 保持同一份格式/校验逻辑；Go 端 `template_import.go` 为最终权威校验，两端规则需同步修改。
- 前端所有下拉框使用自定义 `cselect`（`cselect.js` / `App.createSelect`），不要新增原生 `<select>` / `<datalist>`。
- 每个页面 `head` 必须保留：
  - `<script defer src="/js/windowchrome.js?v=..."></script>`：无边框窗口自定义标题栏（拖拽/最小化/最大化/关闭），窗口 `Frameless: true`；
  - `<script type="module" src="/wails/runtime.js"></script>`：Wails 运行时（拖拽和窗口按钮依赖它）。
- 页面标题栏/正文顶部由 `app.css` 的 `--titlebar-h: 34px` 统一留出；新增页面时确保 `windowchrome.js` 与 `runtime.js` 已引入。

## 5. 字体与二进制体积

- 中文字体 Noto Sans SC Regular/Bold 以 gzip 形式内嵌：`assets/fonts/NotoSansSC-*.ttf.gz`，运行时在 `assets.go` 解压，后端渲染、PDF 导出与 `/fonts/*.ttf` 前端字体请求**共用同一份内存字节**。
- 不要把字体再复制到 `frontend/dist/fonts/`（会导致 exe 里重复塞入 ~21MB）；修改字体后重新生成 `.ttf.gz` 即可。
- 前端其他静态资源也走 `go:embed`，不要引入不需要的大文件到 `frontend/dist/`。

## 6. 常见功能约定

- 打印队列在 `print_queue.go`：串行处理 `queued → sent → done / failed`，启动时把 `sent` 标记失败、把 `queued` 重新入队；失败原因写入 `print_jobs.error`。
- TSPL 混合渲染规则在 `tspl.go`，位图约定：内部 `1 = 黑点`，输出 `BITMAP` 时取反（TSPL 0 = 黑点）并自动裁剪到页面内。
- 模板 JSON 导入导出：
  - 前端模板库「导入 JSON / 导出 JSON」、编辑器顶栏 `{}`；文件名 `tsc-标签名称.json`，导出内嵌图片 base64；
  - `POST /api/templates/import` 在 `template_import.go`，内嵌图片重新解码落盘、改写 `src`，失败清理新写入文件；
  - JSON 请求体上限 40MB（`server.go`）。
- 单张 PNG 图片导出：编辑器顶栏「导出图片」调用 `POST /api/export/image`，实现在 `image_export.go`（gg + 内嵌字体，默认 2×，单边 ≤4096px，仅允许 1 张标签；文件名 `tsc-标签名称.png`）；注意 gg 的 `Clip` 遮罩在 `Push/Pop` 后不会恢复，文本裁剪采用独立透明图层而不是 `Clip`。
- MCP 接口（与参考项目功能对齐）：
  - `POST /mcp` Streamable HTTP 无状态 JSON-RPC 2.0：支持 `initialize` / `notifications/*`（202 空响应）/ `ping` / `tools/list` / `tools/call`；工具错误以 `result.isError=true + "错误：..."` 返回；23 个工具定义与 `src/mcp/tools.js` 对齐（`mcp_tools.go`）。
  - 认证与开关：`/mcp` 先检查启用状态（关闭 403），再校验 `Authorization: Bearer` 令牌（失败 401 + `WWW-Authenticate`），非 POST 返回 405；令牌保存在 `settings` 表的 `mcpToken`，`MCP_API_KEY` 环境变量优先且禁止页面轮换；开关 `mcpEnabled` 默认开启。
  - 独立监听：Wails 桌面版在 `main.go` 调用 `srv.StartMCP("")`，默认监听 `127.0.0.1:3000`（`MCP_LISTEN` 可改），只暴露 `/mcp`；配置管理接口 `GET/PUT /api/mcp/config` 仅挂在 Wails 内部 AssetServer，不暴露到 MCP 监听端口。设置页地址使用接口返回的 `endpointUrl`（勿写死 `location.origin`，Wails 内为 `wails.localhost`）。
  - 测试必须继续使用模拟打印机；`mcp_test.go` 覆盖协议、认证、工具端到端与外部监听，禁止在测试中触发真实 `print_label` 出纸。
- 窗口状态持久化在 `window_state.go`：`data\window-state.json` 记录正常窗口的位置/尺寸与最大化标记（最大化时不覆盖正常 bounds）；启动时校验/钳制到可见屏幕 WorkArea，离屏时回退到主屏居中；窗口移动/缩放/最大化/还原经防抖写入，关闭前同步落盘，上次最大化则显示后自动最大化。注意 Wails Windows 会把初始 `(0,0)` 当作 `CW_USEDEFAULT`，保存坐标恰为 `(0,0)` 时由 `WindowShow` 钩子显式 `SetBounds` 修正。
- 整张标签旋转与模板自定义排序（与参考项目 `9079959` 对齐）：
  - `print_transform.go`：`normalizePrintRotation` 接受 0/90/180/270（360/-90 等规范化为对应角度，其余 400）；`rotateDoc` 生成旋转后的文档副本（页面宽高在 90/270 交换，对象中心坐标与 rotation 同步变换），不修改模板本身。`/api/print`、`/api/export/pdf`、`/api/export/image`、MCP `render_label_image`/`print_label` 共用；打印任务 `params_json` 记录 `rotation`，任务 DTO 返回 `rotation`，重试沿用。
  - 模板排序：`templates.sort_order`（旧库 `openDB` 自动补列并按 `updated_at DESC, id DESC` 初始化 1..n）；新建/复制/导入/MCP 创建均排在列表最前；`POST /api/templates/reorder` 与 MCP `reorder_templates` 按给定 IDs 重排，部分 ID 只占据原槽位；`list_templates` 统一 `ORDER BY sort_order ASC, id ASC`。
  - 前端模板库 `templates.js`/`index.html`/`app.css` 实现卡片左侧 `⠿` 拖拽与拖放指示；`printdialog.js` 增加整张标签旋转下拉（选项存入 `localStorage`），调用打印/PDF 时带上 `rotation`。
- 占位符语法、PDF 导出、TSPL 细节见 `README.md`。
- 界面/文档相关截图存放在 `docs/screenshots/`；如界面大改请更新截图。

## 7. 提交与远程

- 当前默认分支 `main`，远程 `label-editor-wails3` → `https://github.com/tpxie/label-editor-wails3.git`。
- 提交前至少运行 `go test ./... -count=1` 并重新构建 `bin\label-editor.exe`。
- 不要提交 `bin/`、`data/`、`*.exe`、`*.db*`（见 `.gitignore`）；`.syso` 需要提交以保留图标。
