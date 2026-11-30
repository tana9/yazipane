# ビルドで作られたファイル（bin・dist）を消す。
# resource_windows_*.syso と icon/yazipane.ico は生成物だがコミットしているので対象外（task versioninfo / task icon で作り直す）。
$root = Split-Path $PSScriptRoot -Parent
foreach ($dir in 'bin', 'dist') {
    $path = Join-Path $root $dir
    if (Test-Path $path) {
        Remove-Item $path -Recurse -Force
        Write-Host "removed $dir"
    }
}
