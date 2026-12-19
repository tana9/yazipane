# exe に埋め込むアイコン・バージョン情報・マニフェスト（resource_windows_*.syso）を作り直す。
# go build は同じフォルダの resource_windows_<arch>.syso を自動でリンクするため、追加の設定は不要。
#   pwsh tools/make-versioninfo.ps1   （task versioninfo）
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Push-Location $root
try {
    go tool goversioninfo -platform-specific -icon icon/yazipane.ico -manifest app.manifest versioninfo.json
    if ($LASTEXITCODE -ne 0) { throw 'goversioninfo に失敗しました' }
}
finally {
    Pop-Location
}
