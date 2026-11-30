# 配布用の zip（yazipane.exe・LICENSE・THIRD-PARTY-NOTICES.md）を dist/ に作る。
#   pwsh tools/package.ps1                 （task package）
#   pwsh tools/package.ps1 -Tag v0.1.1     （リリースのワークフローから。タグと版が合わなければ失敗する）
#
# 版は main.go の version を正とし、versioninfo.json と、exe に埋め込まれた版（resource_windows_*.syso）が
# 一致することを確かめる（versioninfo.json を変えて task versioninfo を忘れた場合に気づくため）。
param(
    [string]$Tag = '',
    [string]$Arch = 'amd64'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Push-Location $root
try {
    $match = Select-String -Path main.go -Pattern '^const version = "([^"]+)"$'
    if (-not $match) { throw 'main.go に const version が見つかりません' }
    $version = $match.Matches[0].Groups[1].Value

    $info = Get-Content versioninfo.json -Raw | ConvertFrom-Json
    if ($info.StringFileInfo.ProductVersion -ne $version -or $info.StringFileInfo.FileVersion -ne $version) {
        throw "versioninfo.json の版（$($info.StringFileInfo.ProductVersion)）が main.go の版（$version）と一致しません"
    }
    if ($Tag -and $Tag -ne "v$version") {
        throw "タグ（$Tag）が main.go の版（v$version）と一致しません"
    }

    $dist = Join-Path $root 'dist'
    $stage = Join-Path $dist "yazipane-$version-windows-$Arch"
    if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
    New-Item -ItemType Directory -Force $stage | Out-Null

    $exe = Join-Path $stage 'yazipane.exe'
    $env:GOOS = 'windows'
    $env:GOARCH = $Arch
    $env:CGO_ENABLED = '0'
    # -trimpath: ビルドしたマシンのパスを exe に残さない
    go build -trimpath -ldflags="-H=windowsgui -s -w" -o $exe .
    if ($LASTEXITCODE -ne 0) { throw 'go build に失敗しました' }

    $embedded = (Get-Item $exe).VersionInfo.ProductVersion
    if ($embedded -ne $version) {
        throw "exe に埋め込まれた版（$embedded）が $version と一致しません。task versioninfo で resource_windows_*.syso を作り直してください"
    }

    Copy-Item LICENSE, THIRD-PARTY-NOTICES.md $stage

    $zip = "$stage.zip"
    if (Test-Path $zip) { Remove-Item $zip -Force }
    # フォルダを含めず、zip の直下にファイルを置く（scoop の展開先にそのまま並ぶように）
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
    Remove-Item $stage -Recurse -Force

    $hash = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    $name = Split-Path $zip -Leaf
    # sha256sum と同じ形式（scoop の autoupdate の hash.url からも読める）
    "$hash  $name" | Out-File "$zip.sha256" -Encoding ascii -NoNewline

    # scoop の定義。リリースに添付し、releases/latest/download/yazipane.json から入れられるようにする。
    # checkver / autoupdate は、将来 bucket に置く場合にそのまま使える形にしておく。
    $base = 'https://github.com/tana9/yazipane'
    $manifest = [ordered]@{
        version      = $version
        description  = 'WezTerm 上で yazi を左右 2 画面に並べて起動する、Windows 用のランチャー（非公式）'
        homepage     = $base
        license      = 'MIT'
        suggest      = [ordered]@{ WezTerm = 'extras/wezterm'; yazi = 'main/yazi' }
        architecture = [ordered]@{
            '64bit' = [ordered]@{ url = "$base/releases/download/v$version/$name"; hash = $hash }
        }
        bin          = 'yazipane.exe'
        shortcuts    = @(, @('yazipane.exe', 'yazipane'))
        checkver     = 'github'
        autoupdate   = [ordered]@{
            architecture = [ordered]@{
                '64bit' = [ordered]@{
                    url  = "$base/releases/download/v`$version/yazipane-`$version-windows-$Arch.zip"
                    hash = [ordered]@{ url = '$url.sha256' }
                }
            }
        }
    }
    $manifest | ConvertTo-Json -Depth 10 | Out-File (Join-Path $dist 'yazipane.json') -Encoding utf8NoBOM

    Write-Host "$name"
    Write-Host "sha256: $hash"
}
finally {
    Pop-Location
}
