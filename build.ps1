$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path bin | Out-Null
Write-Host '==> 运行测试（使用模拟打印机，不调用本机打印机）'
go test ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Host '==> 构建 Wails v3 桌面应用'
go build -tags production -trimpath -buildvcs=false -ldflags "-w -s -H windowsgui" -o bin\label-editor.exe .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Host '==> 已生成 bin\label-editor.exe'
