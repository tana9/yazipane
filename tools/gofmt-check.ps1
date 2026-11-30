# Git の管理対象と新規の Go ファイルだけを調べる。
$files = @(git ls-files --cached --others --exclude-standard -- '*.go')
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$files = @($files | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf })
if ($files.Count -eq 0) { exit 0 }
$unformatted = @(gofmt -l $files)
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
if ($unformatted.Count -gt 0) {
    $unformatted | ForEach-Object { Write-Host $_ }
    Write-Error 'Go の書式を gofmt で整えてください'
    exit 1
}
