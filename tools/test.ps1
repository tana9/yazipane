# 単体テスト（Go の testing パッケージと、yazi のプラグインの Lua テスト）を実行する。
$root = Split-Path $PSScriptRoot -Parent

Push-Location $root
try {
    go test ./...
    $goExit = $LASTEXITCODE
}
finally {
    Pop-Location
}

# yazi / WezTerm の API を偽物に差し替えて操作ごとの動きを確かめる。
$lua = 0
if (Get-Command lua -ErrorAction SilentlyContinue) {
    lua (Join-Path $root 'lua/init_test.lua') (Join-Path $root 'assets/yazi/init.lua')
    if ($LASTEXITCODE -ne 0) { $lua = $LASTEXITCODE }
    lua (Join-Path $root 'lua/plugin_test.lua') (Join-Path $root 'assets/yazi/plugins/yazipane.yazi/main.lua')
    if ($LASTEXITCODE -ne 0) { $lua = $LASTEXITCODE }
    lua (Join-Path $root 'lua/text_test.lua') (Join-Path $root 'assets/yazi/plugins/yazipane-text.yazi/main.lua')
    if ($LASTEXITCODE -ne 0) { $lua = $LASTEXITCODE }
    lua (Join-Path $root 'lua/wezterm_test.lua') (Join-Path $root 'assets/wezterm.lua')
    if ($LASTEXITCODE -ne 0) { $lua = $LASTEXITCODE }
} else {
    Write-Error 'lua が見つかりません（scoop install lua）'
    $lua = 1
}

exit ($goExit -ne 0 ? $goExit : $lua)
