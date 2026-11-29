# Go のカバレッジを測り、パッケージごとの行カバレッジを表示する。
#   pwsh tools/coverage.ps1          単体テストだけ（task coverage）
#   pwsh tools/coverage.ps1 -Smoke   単体テスト + スモークテスト（task coverage-all。WezTerm のウィンドウが開く）
# 単体テストは go test -cover で、スモークテストは -cover 付きでビルドした exe を GOCOVERDIR 付きで
# 実行して測る（GOCOVERDIR は子プロセス（yazi から呼ばれた yazipane.exe 自身の再帰呼び出しなど）にも
# 引き継がれるため、WezTerm → yazi → yazipane.exe と起動されたものも合算できる）。
# 結果は .cache/coverage に残す。
param([switch]$Smoke)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$out = Join-Path $root '.cache/coverage'
if (Test-Path $out) { Remove-Item $out -Recurse -Force }
New-Item -ItemType Directory -Force $out | Out-Null

Push-Location $root
try {
    # ---- 単体テスト ----
    $unitDir = Join-Path $out 'unit-gocoverdir'
    New-Item -ItemType Directory -Force $unitDir | Out-Null
    # -test.gocoverdir=値 の形だと PowerShell がネイティブコマンドへの引数渡しで分割してしまうことがあるため、
    # フラグと値は別トークンで渡す
    go test ./... -cover '-test.gocoverdir' $unitDir
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    $dirs = @($unitDir)
    $smokeExit = 0
    if ($Smoke) {
        # ---- スモークテスト ----
        $coverExe = Join-Path $out 'cover-bin/yazipane.exe'
        go build -cover -o $coverExe .
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

        $smokeDir = Join-Path $out 'smoke-gocoverdir'
        New-Item -ItemType Directory -Force $smokeDir | Out-Null
        $oldGoCoverDir = $env:GOCOVERDIR
        $env:GOCOVERDIR = $smokeDir
        try {
            pwsh -NoProfile -File (Join-Path $PSScriptRoot 'smoke.ps1') -Exe $coverExe
            $smokeExit = $LASTEXITCODE
        }
        finally {
            $env:GOCOVERDIR = $oldGoCoverDir
        }
        $dirs += $smokeDir
    }

    # ---- 集計 ----
    $merged = Join-Path $out 'merged'
    New-Item -ItemType Directory -Force $merged | Out-Null
    $inputArg = "-i=$($dirs -join ',')"
    $outputArg = "-o=$merged"
    go tool covdata merge $inputArg $outputArg
    Write-Host ''
    go tool covdata percent $inputArg
    Write-Host "結果: $out"

    if ($smokeExit -ne 0) {
        Write-Warning "スモークテストが失敗しました（終了コード $smokeExit）。カバレッジはその時点までのもの"
        exit $smokeExit
    }
}
finally {
    Pop-Location
}
