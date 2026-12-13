# 対話可能な Windows デスクトップで実際のキー操作を試す。
# 既存の smoke と同様に yazipane の状態を分離する。
param([string]$Exe, [switch]$PreviewOnly)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class YazipaneUiInput {
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool IsWindow(IntPtr hWnd);
}
'@

$root = Split-Path $PSScriptRoot -Parent
$exePath = if ($Exe) { (Resolve-Path -LiteralPath $Exe).Path } else { Join-Path $root 'bin/yazipane.exe' }
if (-not (Test-Path -LiteralPath $exePath)) { throw "$exePath がありません。先に task build を実行してください。" }
$session = [guid]::NewGuid().ToString('N')
$stateRoot = [IO.Path]::GetFullPath((Join-Path $env:LOCALAPPDATA 'yazipane/smoke'))
$state = [IO.Path]::GetFullPath((Join-Path $stateRoot $session))
$work = Join-Path ([IO.Path]::GetTempPath()) "yazipane-ui-$session"
$leftDir = Join-Path $work 'left'
$rightDir = Join-Path $work 'right'
$oldSession = $env:YAZIPANE_TEST_SESSION
$oldUiSession = $env:YAZIPANE_UI_TEST_SESSION
$oldSocket = $env:WEZTERM_UNIX_SOCKET
$oldUserConfig = $env:YAZIPANE_USER_CONFIG_HOME
$wezClass = "yazipane-test-$session"
$wez = $null
$launcher = $null
$passed = 0
$clipboard = $null
$clipboardSaved = $false

function Wait-Until([string]$description, [scriptblock]$condition, [int]$seconds = 15) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if (& $condition) { Write-Host "OK: $description"; $script:passed++; return }
        Start-Sleep -Milliseconds 200
    } while ($timer.Elapsed.TotalSeconds -lt $seconds)
    throw "失敗: $description"
}

function Send-Key([string]$keys) {
    if (-not [YazipaneUiInput]::IsWindow($script:window)) { throw 'テスト対象のウィンドウがありません' }
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        [void][YazipaneUiInput]::SetForegroundWindow($script:window)
        Start-Sleep -Milliseconds 200
    } while ([YazipaneUiInput]::GetForegroundWindow() -ne $script:window -and $timer.Elapsed.TotalSeconds -lt 5)
    if ([YazipaneUiInput]::GetForegroundWindow() -ne $script:window) { throw 'テスト対象のウィンドウを前面にできません' }
    [Windows.Forms.SendKeys]::SendWait($keys)
}

function Reveal([string]$name) {
    & ya emit-to $script:leftId reveal (Join-Path $leftDir $name)
    if ($LASTEXITCODE -ne 0) { throw 'ファイルの選択に失敗しました' }
    Start-Sleep -Milliseconds 500
}

function Get-TestPaneText {
    $panes = & wezterm cli --class $script:wezClass list --format json | ConvertFrom-Json
    $target = ([string]$script:leftDir).Replace('\', '/')
    $pane = $panes | Where-Object { ([string]$_.cwd).Replace('\', '/').Contains($target) } | Select-Object -First 1
    if (-not $pane) { return $null }
    & wezterm cli --class $script:wezClass get-text --pane-id $pane.pane_id
}

try {
    New-Item -ItemType Directory -Force $leftDir, $rightDir | Out-Null
    Set-Content -LiteralPath (Join-Path $leftDir 'copy.txt') -Value 'preview-f3-content'
    Set-Content -LiteralPath (Join-Path $leftDir 'move.txt') -Value 'move'
    if ($PreviewOnly) {
        Add-Type -AssemblyName System.Drawing
        $bitmap = [Drawing.Bitmap]::new(2400, 1600)
        try {
            $graphics = [Drawing.Graphics]::FromImage($bitmap)
            try { $graphics.Clear([Drawing.Color]::CornflowerBlue) }
            finally { $graphics.Dispose() }
            $bitmap.Save((Join-Path $leftDir 'preview.png'), [Drawing.Imaging.ImageFormat]::Png)
        }
        finally { $bitmap.Dispose() }
        $env:YAZIPANE_USER_CONFIG_HOME = Join-Path $work 'config'
        New-Item -ItemType Directory -Force $env:YAZIPANE_USER_CONFIG_HOME | Out-Null
    }
    $env:YAZIPANE_TEST_SESSION = $session
    $env:YAZIPANE_UI_TEST_SESSION = $session
    $launcher = Start-Process -FilePath $exePath -ArgumentList '--debug', "`"$leftDir`"", "`"$rightDir`"" -PassThru
    $yazis = @()
    Wait-Until 'テスト用の 2 ペインが起動' {
        $script:yazis = @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" | Where-Object { $_.CommandLine -like "*$work*" -and $_.CommandLine -match '--client-id (\d+)' })
        $script:yazis.Count -eq 2
    } 30
    $leftYazi = $yazis | Where-Object { $_.CommandLine -like "*$leftDir*" } | Select-Object -First 1
    $leftId = [uint64]($leftYazi.CommandLine -replace '.*--client-id (\d+).*', '$1')
    $wez = $leftYazi.ParentProcessId
    Wait-Until 'WezTerm のウィンドウが表示' {
        $script:window = (Get-Process -Id $wez -ErrorAction SilentlyContinue).MainWindowHandle
        $script:window -ne [IntPtr]::Zero
    }
    $env:WEZTERM_UNIX_SOCKET = Join-Path $env:USERPROFILE ".local\share\wezterm\gui-sock-$wez"
    Wait-Until '左ペインの初期化' { Test-Path -LiteralPath (Join-Path $state 'last-left.txt') }
    Start-Sleep -Seconds 2

    $logDir = Get-ChildItem (Join-Path $state 'logs') -Directory | Where-Object Name -Like "*-$($launcher.Id)-*" | Select-Object -First 1
    if (-not $logDir) { throw 'テストのログディレクトリが見つかりません' }
    $plog = Join-Path $logDir.FullName 'plugin-left.log'
    $leftPane = (& wezterm cli --class $wezClass list --format json | ConvertFrom-Json | Where-Object { ([string]$_.cwd).Replace('\', '/').Contains($leftDir.Replace('\', '/')) } | Select-Object -First 1).pane_id
    $zoomed = { @(& wezterm cli --class $wezClass list --format json | ConvertFrom-Json | Where-Object { $_.pane_id -eq $leftPane -and $_.is_zoomed }).Count -gt 0 }
    Reveal 'copy.txt'
    Send-Key '{F3}'
    Wait-Until 'F3 でペインとプレビューを最大化' { (& $zoomed) -and (Test-Path $plog) -and (Select-String -Path $plog -Pattern 'preview-max on -> ratio .*9999' -Quiet) }
    Wait-Until '最大化したプレビューにファイルの内容が表示される' { (Get-TestPaneText) -match 'preview-f3-content' }
    Send-Key '{F3}'
    Wait-Until 'F3 でもとの 2 画面に戻る' { -not (& $zoomed) -and (Select-String -Path $plog -Pattern 'preview-max off -> ratio 0,3,2' -Quiet) }
    if ($PreviewOnly) {
        Reveal 'preview.png'
        Send-Key '{F3}'
        $cache = Join-Path $state 'preview-cache\3840x2160'
        Wait-Until '画像を高解像度でキャッシュする' {
            if (-not (Test-Path -LiteralPath $cache)) { return $false }
            foreach ($file in Get-ChildItem -LiteralPath $cache -File) {
                try {
                    $image = [Drawing.Image]::FromFile($file.FullName)
                    try { if ($image.Width -ge 2400 -and $image.Height -ge 1600) { return $true } }
                    finally { $image.Dispose() }
                }
                catch [System.ArgumentException] { }
                catch [System.IO.IOException] { }
            }
            return $false
        } 30
        Send-Key '{F3}'
        Wait-Until '画像プレビューから元の 2 画面に戻る' { -not (& $zoomed) }
    }
    & wezterm cli --class $wezClass zoom-pane --pane-id $leftPane --zoom
    Wait-Until '1 画面に切り替える' { & $zoomed }
    $onCount = @(Select-String -Path $plog -Pattern 'preview-max on').Count
    Send-Key '{F3}'
    Wait-Until '1 画面でも F3 でプレビューを最大化' { @(Select-String -Path $plog -Pattern 'preview-max on').Count -gt $onCount }
    $offCount = @(Select-String -Path $plog -Pattern 'preview-max off').Count
    Send-Key '{F3}'
    Wait-Until 'F3 で元の 1 画面に戻る' { (& $zoomed) -and @(Select-String -Path $plog -Pattern 'preview-max off').Count -gt $offCount }
    & wezterm cli --class $wezClass zoom-pane --pane-id $leftPane --unzoom
    Wait-Until '2 画面に戻す' { -not (& $zoomed) }
    if ($PreviewOnly) {
        Write-Host "すべて成功しました（$passed 件）" -ForegroundColor Green
        return
    }

    Reveal 'copy.txt'
    Send-Key '{F5}'
    Wait-Until 'F5 の確認画面が表示される' { (Get-TestPaneText) -match '反対ペインへコピー' }
    Send-Key '{ESC}'
    Wait-Until 'Esc で F5 の確認画面が閉じる' { (Get-TestPaneText) -notmatch '反対ペインへコピー' }
    if (Test-Path -LiteralPath (Join-Path $rightDir 'copy.txt')) { throw '失敗: Esc でコピーをキャンセル' }
    Write-Host 'OK: Esc でコピーをキャンセル'; $passed++
    Send-Key '{F5}'
    Wait-Until 'F5 の確認画面が再表示される' { (Get-TestPaneText) -match '反対ペインへコピー' }
    Send-Key '{ENTER}'
    Wait-Until 'Enter でコピーを実行' { Test-Path -LiteralPath (Join-Path $rightDir 'copy.txt') }

    Reveal 'move.txt'
    Send-Key '{F6}'
    Wait-Until 'F6 の確認画面が表示される' { (Get-TestPaneText) -match '反対ペインへ移動' }
    Send-Key '{ENTER}'
    Wait-Until 'Enter で移動を実行' { (Test-Path -LiteralPath (Join-Path $rightDir 'move.txt')) -and -not (Test-Path -LiteralPath (Join-Path $leftDir 'move.txt')) }

    Reveal 'copy.txt'
    $clipboard = [Windows.Forms.Clipboard]::GetDataObject()
    $clipboardSaved = $true
    Send-Key '^c'
    Wait-Until 'Ctrl+C でファイルをクリップボードにコピー' {
        [Windows.Forms.Clipboard]::ContainsFileDropList() -and
        [Windows.Forms.Clipboard]::GetFileDropList().Contains((Join-Path $leftDir 'copy.txt'))
    }

    Send-Key '+{F10}'
    Wait-Until 'Shift+F10 で Windows のメニュー処理を起動' {
        @(Get-CimInstance Win32_Process -Filter "Name='yazipane.exe'" | Where-Object { $_.CommandLine -like '*--context-menu*' -and $_.CommandLine -like "*$work*" }).Count -gt 0
    }
    Start-Sleep -Seconds 3
    [Windows.Forms.SendKeys]::SendWait('{ESC}')
    Wait-Until 'Esc で Windows のメニューを閉じる' {
        @(Get-CimInstance Win32_Process -Filter "Name='yazipane.exe'" | Where-Object { $_.CommandLine -like '*--context-menu*' -and $_.CommandLine -like "*$work*" }).Count -eq 0
    }

    Write-Host "すべて成功しました（$passed 件）" -ForegroundColor Green
}
catch {
    if ($plog -and (Test-Path -LiteralPath $plog)) {
        Get-Content -LiteralPath $plog | Write-Host
    }
    throw
}
finally {
    if ($clipboardSaved) {
        try {
            if ($null -eq $clipboard) { [Windows.Forms.Clipboard]::Clear() }
            else { [Windows.Forms.Clipboard]::SetDataObject($clipboard, $true) }
        }
        catch { Write-Warning "クリップボードを復元できませんでした: $_" }
    }
    if ($wez) { Stop-Process -Id $wez -ErrorAction SilentlyContinue }
    Get-CimInstance Win32_Process -Filter "Name='yazipane.exe'" | Where-Object { $_.CommandLine -like '*--context-menu*' -and $_.CommandLine -like "*$work*" } | ForEach-Object { Stop-Process -Id $_.ProcessId -ErrorAction SilentlyContinue }
    if ($launcher -and -not $launcher.HasExited) { [void]$launcher.WaitForExit(5000) }
    $env:YAZIPANE_TEST_SESSION = $oldSession
    $env:YAZIPANE_UI_TEST_SESSION = $oldUiSession
    $env:WEZTERM_UNIX_SOCKET = $oldSocket
    $env:YAZIPANE_USER_CONFIG_HOME = $oldUserConfig
    if ((Split-Path $state -Parent) -eq $stateRoot -and (Test-Path -LiteralPath $state)) { Remove-Item -LiteralPath $state -Recurse -Force -ErrorAction SilentlyContinue }
    if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue }
}
