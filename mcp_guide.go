package main

const mcpGuide = `# 标签工坊 MCP 使用指南

本 MCP 服务提供「标签编辑与本机打印系统」的模板、数据源、图片、渲染预览与打印能力。所有长度单位为毫米（mm）。

## 推荐流程
1. 需要图片时：先 list_uploads 查看已有图片，或用 upload_image 上传。
2. create_template / update_template 传入标签文档 doc（见下方结构）。
3. 需要批量数据时：save_data_source 或 import_csv_data_source 创建数据源，在模板内容中使用 {{字段名}} 占位符。
4. render_label_image 生成当前标签 PNG 预览（工具会直接返回图片内容，便于检查排版）。
5. print_label 提交打印任务（打印设置可在应用「打印设置」页调整；打印任务提交后不代表已确认出纸，用 list_print_jobs 查询状态）。

## 文档结构 doc
{
  "page": { "widthMm": 60, "heightMm": 40, "gapMm": 2, "dpi": 203 },
  "objects": [ /* 对象按数组顺序从下到上绘制 */ ]
}
- page.widthMm / heightMm：5–1000；gapMm：0–100；dpi：100–1200 整数，通常 203 或 300。
- 每个对象必须有唯一 id（1–64 位字母、数字、下划线、点、短横线，可用 "t1"、"logo" 等）。
- 公共字段：type、x、y（-1000–1000）、w、h（0–2000）、rotation（仅 0 / 90 / 180 / 270，顺时针）。
- 坐标原点在标签左上角，x 向右、y 向下；对象框在旋转前定义，绕自身中心旋转。

## 对象类型与字段

### text 文本
{
  "id": "t1", "type": "text", "x": 4, "y": 3, "w": 50, "h": 10,
  "rotation": 0, "content": "品名：{{品名}}", 
  "fontSize": 3.5, "fontWeight": "normal", "lineHeight": 1.25,
  "align": "left", "valign": "top", "wrap": true
}
- content：必填字符串（≤5000 字符），支持换行与占位符；所有空格完整保留（行首/连续空格/行尾），可用空格对齐排版。
- fontSize：0.5–300（mm，字高），默认 3.5；fontWeight：normal | bold。
- lineHeight：0.5–5；align：left | center | right；valign：top | middle | bottom；wrap：是否按 w 自动换行（默认 true）。
- 字体固定为内置 Noto Sans SC（中文/英文统一），超宽无空格长词会按字符折行。

### barcode 一维条码
{
  "id": "b1", "type": "barcode", "x": 4, "y": 25, "w": 40, "h": 12,
  "rotation": 0, "content": "{{条码}}", "symbology": "code128", "humanReadable": true
}
- content 必填（≤1000 字符）；内容必须符合码制要求，例如 EAN-13 为 12/13 位数字、UPC-A 为 11/12 位数字、ITF 为偶数位数字。
- symbology 可选值：code128、code39、code93、ean13、ean8、upca、upce、interleaved2of5、itf14、rationalizedCodabar。
- humanReadable：是否显示可读文本（默认 true）。旋转、非 ASCII 或超宽时打印/预览会自动使用高分辨率位图。

### qr 二维码
{
  "id": "q1", "type": "qr", "x": 46, "y": 3, "w": 12, "h": 12,
  "rotation": 0, "content": "https://example.com/{{条码}}", "ecc": "M"
}
- content 必填（≤2000 字符）；ecc：L | M | Q | H（默认 M）。
- 二维码在对象框内保持正方形居中。

### line 直线
{
  "id": "l1", "type": "line", "x": 4, "y": 18, "w": 52, "h": 0,
  "rotation": 0, "strokeWidth": 0.4,
  "lineStyle": "dashed", "dashLength": 1.5, "gapLength": 1.0
}
- 直线从对象框左上角 (x, y) 连接到右下角 (x+w, y+h)；水平线 h=0，垂直线 w=0，斜线同时设 w、h。
- strokeWidth：0.05–20；lineStyle：solid（实线）| dashed（虚线）| dotted（点线）| dashdot（点划线）。
- dashLength：0.1–100（线段长度，点线不使用）；gapLength：0.1–100（间隔/点间距）。

### rect 矩形
{
  "id": "r1", "type": "rect", "x": 2, "y": 2, "w": 56, "h": 36,
  "rotation": 0, "strokeWidth": 0.4, "fill": false
}
- fill=true 为黑色实心；false 为边框。strokeWidth：0.05–20。

### image 图片
{
  "id": "i1", "type": "image", "x": 44, "y": 18, "w": 14, "h": 12,
  "rotation": 0, "src": "/uploads/img_xxx.png",
  "fit": "contain", "threshold": 128, "dither": true, "invert": false
}
- src 必须为空字符串或当前本机 data\uploads 下存在的图片路径（用 list_uploads / upload_image 获取）。
- fit：contain（完整显示）| cover（裁剪填满）| fill（拉伸填满）。
- threshold：0–255（0 最黑/255 最白阈值）；dither：误差扩散抖动（照片建议 true）；invert：反色。
- 图片按黑白抖动算法处理（热敏打印效果）；PDF 导出保留原图。

## 占位符（text / barcode / qr 的 content 均支持）
- {{字段名}}：数据源当前行对应列的值，字段名区分大小写。
- {{@seq}}：序列号，每张标签自增 1，起始值取打印设置；
- {{@seq:100:2}}：从 100 开始每张 +2；
- {{@date}} / {{@date:yyyy年MM月dd日}}：日期；
- {{@time}} / {{@time:H:mm:ss}}：时间；
- {{@datetime}} / {{@now:yyyy-MM-dd HH:mm}}：日期时间。
格式 token：yyyy yy MM M dd d HH H mm m ss s SSS。

## 导出与打印说明
- export_template_json 导出格式为 tsc-label-template v1（导出文件名 tsc-标签名称.json），包含内嵌图片；可用 import_template_json 导入（严格校验）。
- render_label_image 支持 templateId、dataSourceId、recordRange（1 起始，如 "1" 或 "1-3,5"）、sequenceStart、scale（1–4，默认 2）、rotation（整张标签顺时针旋转 0/90/180/270）；只允许生成单张标签。
- print_label 参数：templateId、dataSourceId?、recordRange?、copies?、sequenceStart?、rotation?（整张标签旋转 0/90/180/270，默认 0）；提交后进入 Windows 打印队列，状态：queued → sent → done / failed。
- 整张旋转 90°/270° 会交换标签宽高；打印、PDF、PNG 导出效果一致。
- 模板顺序可通过 list_templates 查看、reorder_templates 调整（自定义排序保存在服务端，模板库拖拽排序使用同一顺序）。
- 模板更新会保留历史快照；重要修改前可用 list_template_versions / restore_template_version。
`
