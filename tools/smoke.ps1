# yazipane の連携機能のスモークテスト。
# 一時フォルダで yazipane を起動し、ya emit-to で操作して、ファイル / ウィンドウタイトル / プラグインのログで結果を確かめる。
#   task smoke（bin/yazipane.exe を最新にしてから実行する）
# - yazipane の設定・状態・ログはテスト専用フォルダに生成し、最後に片付ける。yazi 本体のログは通常の保存先を使う。
# - マウス / キー操作が必要なもの（右クリックメニュー、ドラッグ、Ctrl+Shift+Z のキー自体）は対象外。

#   -Exe: 試す yazipane.exe（既定は bin/yazipane.exe。カバレッジを測るときは Debug のビルドを渡す: tools/coverage.ps1 -Smoke）
param([string]$Exe)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$exe = if ($Exe) { (Resolve-Path $Exe).Path } else { Join-Path $root 'bin/yazipane.exe' }
$testSession = [guid]::NewGuid().ToString('N')
$state = Join-Path $env:LOCALAPPDATA "yazipane/smoke/$testSession"
$oldTestSession = $env:YAZIPANE_TEST_SESSION
$work = Join-Path ([System.IO.Path]::GetTempPath()) ("yazipane-smoke-" + [guid]::NewGuid().ToString('N'))
$L = Join-Path $work 'left'
$R = Join-Path $work 'right'
$pairName = 'smoke-' + [guid]::NewGuid().ToString('N')
$pairKey = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($pairName))) + '.txt'
$pairFile = Join-Path $state "pairs/$pairKey"

if (-not (Test-Path $exe)) { throw "$exe がありません。先に task build を実行してください。" }
if (-not (Get-Command ya -ErrorAction SilentlyContinue)) { throw 'ya.exe が見つかりません。' }

$results = [System.Collections.Generic.List[object]]::new()

# 条件が満たされるまで最大 $timeout 秒待って判定する。満たされればすぐ次へ進むので、長くしても成功時は遅くならない。
# 混雑時はファイル操作や画面の更新に 15 秒以上かかることがある。
function Test-Step([string]$name, [scriptblock]$condition, [double]$timeout = 30) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    do {
        if (& $condition) {
            $results.Add([pscustomobject]@{ Test = $name; Result = 'OK'; Seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) })
            return
        }
        Start-Sleep -Milliseconds 200
    } while ($sw.Elapsed.TotalSeconds -lt $timeout)
    $results.Add([pscustomobject]@{ Test = $name; Result = 'NG'; Seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) })
    Write-Host "失敗時の状態: $name" -ForegroundColor Yellow
    if ($leftPane -ne $null) { wezterm cli --no-auto-start get-text --pane-id $leftPane }
    if ($plog -and (Test-Path -LiteralPath $plog)) { Get-Content -LiteralPath $plog -Tail 30 }
}

function Send-Emit([uint64]$id, [string[]]$action) {
    # 別の yazi が終了した直後は、残った yazi が通信をつなぎ直すまで送れない。送れなかったときだけやり直す
    for ($try = 1; $try -le 20; $try++) {
        & ya emit-to $id @action
        if ($LASTEXITCODE -eq 0) { return }
        Start-Sleep -Milliseconds 250
    }
    if ($LASTEXITCODE -ne 0) { throw "ya emit-to $id $action に失敗しました" }
}

# ---- 準備 ----
New-Item -ItemType Directory -Force $L, $R, (Join-Path $L 'sub') | Out-Null
'a', 'b', 'c', 'd' | ForEach-Object { Set-Content (Join-Path $L "$_.txt") $_ }
Set-Content -LiteralPath (Join-Path $L '長いファイル名のテスト.txt') 'title'
Set-Content -LiteralPath (Join-Path $R 'right-title.txt') 'title'

try {
    $env:YAZIPANE_TEST_SESSION = $testSession
    $launcher = Start-Process -FilePath $exe -ArgumentList '--debug', "`"$L`"", "`"$R`"" -PassThru

    # yazi が 2 つ起動するまで待つ（普段の WezTerm 設定の読み込みで数秒かかる。マシンが重いと 30 秒を超えたことがある）
    $yazis = @()
    $sw = [Diagnostics.Stopwatch]::StartNew()
    while ($yazis.Count -lt 2 -and $sw.Elapsed.TotalSeconds -lt 90) {
        Start-Sleep -Milliseconds 500
        $yazis = @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" |
            Where-Object { $_.CommandLine -like "*$work*" -and $_.CommandLine -match '--client-id (\d+)' })
    }
    if ($yazis.Count -lt 2) { throw 'yazi が起動しませんでした' }

    $idOf = { param($dir) [uint64](($yazis | Where-Object { $_.CommandLine -like "*$dir*" }).CommandLine -replace '.*--client-id (\d+).*', '$1') }
    $left = & $idOf $L
    $right = & $idOf $R
    $wez = ($yazis | Select-Object -First 1).ParentProcessId
    $title = { (Get-Process -Id $wez -ErrorAction SilentlyContinue).MainWindowTitle }
    $dirsAre = {
        param($expectedLeft, $expectedRight)
        $leftPath = Join-Path $state 'last-left.txt'
        $rightPath = Join-Path $state 'last-right.txt'
        (Test-Path -LiteralPath $leftPath) -and (Test-Path -LiteralPath $rightPath) -and
            (Get-Content -LiteralPath $leftPath -Raw).Trim() -eq $expectedLeft -and
            (Get-Content -LiteralPath $rightPath -Raw).Trim() -eq $expectedRight
    }
    Start-Sleep 2   # プラグインの初期化と、ペイン同士の接続を待つ

    Send-Emit $left reveal, (Join-Path $L '長いファイル名のテスト.txt')
    Test-Step 'ウィンドウタイトルにカーソル位置のファイル名' { (& $title) -eq '長いファイル名のテスト.txt — yazipane' } 30
    Test-Step '左右のペイン位置をクライアント ID ごとに記録する' {
        (Test-Path -LiteralPath (Join-Path $state "pane-$left.txt")) -and
        (Test-Path -LiteralPath (Join-Path $state "pane-$right.txt"))
    }

    # Shift_JIS のテキストのプレビュー（bat の有無に関係なく文字は読める）
    $sjis = Join-Path $L 'sjis.txt'
    [IO.File]::WriteAllBytes($sjis, [Text.CodePagesEncodingProvider]::Instance.GetEncoding(932).GetBytes("日本語の表示`r`n"))
    $env:WEZTERM_UNIX_SOCKET = Join-Path $env:USERPROFILE ".local\share\wezterm\gui-sock-$wez"
    $leftPane = (wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object { $_.cwd -like '*left*' } | Select-Object -First 1).pane_id
    Test-Step 'プレビュー: テスト用ファイルが表示される' { (wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String) -match 'sjis\.txt' }
    Send-Emit $left reveal, $sjis
    Test-Step 'プレビュー: Shift_JIS を文字化けせずに表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String) -match '日本語の表示' }
    Remove-Item -LiteralPath $sjis -Force
    $utf16 = Join-Path $L 'utf16.txt'
    [IO.File]::WriteAllText($utf16, "ユニコードの表示`r`n", [Text.Encoding]::Unicode)
    Test-Step 'プレビュー: UTF-16 のファイルが表示される' { (wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String) -match 'utf16\.txt' }
    Send-Emit $left reveal, $utf16
    Test-Step 'プレビュー: UTF-16 を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String) -match 'ユニコードの表示' }
    Remove-Item -LiteralPath $utf16 -Force

    # Alt+T（ターミナルに切り替え、シェルで移動して戻る。シェルは普段の WezTerm の default_prog）
    $screen = { wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String }
    Send-Emit $left plugin, yazipane, terminal
    Test-Step 'Alt+T: ターミナルに切り替わる' { (& $screen) -notmatch 'sjis\.txt|a\.txt' -and (& $screen).Trim() }
    Start-Sleep 2   # シェルの初期化を待つ
    $cwdFollows = (& $screen) -notmatch 'Microsoft Windows \[Version'   # cmd ではフォルダを引き継がない
    # シェルの中で起動した yazi は普段の設定で動き、ペインの yazi に成り代わらない（1 画面のまま、q で反対ペインを巻き込まない）
    $paneCount = { @(wezterm cli --no-auto-start list --format json | ConvertFrom-Json).Count }
    $anyZoomed = { @(wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object is_zoomed).Count -gt 0 }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "yazi`r"
    Test-Step 'Alt+T: シェルの中で yazi を開ける' { (& $screen) -match 'a\.txt' }
    Start-Sleep 3   # 2 画面に戻してしまう確認（0.3 秒ごと）が何度か動くのを待つ
    Test-Step 'Alt+T: シェルの中で yazi を開いている間も 1 画面のまま' { & $anyZoomed } 0
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'q'
    Test-Step 'Alt+T: q で中の yazi だけがすぐ終わる' { (& $screen) -notmatch 'a\.txt' } 2
    Test-Step 'Alt+T: 中の yazi の q で反対ペインを終了しない' { (& $paneCount) -eq 2 } 0
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "cd sub`r"
    Start-Sleep 1
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "exit`r"
    if ($cwdFollows) {
        Test-Step 'Alt+T: exit で戻り、シェルで最後にいたフォルダへ移る' { & $dirsAre (Join-Path $L 'sub') $R }
        Send-Emit $left cd, $L
    }
    Test-Step 'Alt+T: 元のフォルダの一覧に戻る' { (& $dirsAre $L $R) -and (& $screen) -match 'a\.txt' }

    # F5 / F6（確認ダイアログを出さない copy-now / move-now を使う）
    Send-Emit $left reveal, (Join-Path $L 'a.txt'); Send-Emit $left plugin, yazipane, copy-now
    Test-Step 'F5: 反対ペインへコピー' { (Test-Path "$R/a.txt") -and (Test-Path "$L/a.txt") }
    Send-Emit $left reveal, (Join-Path $L 'b.txt'); Send-Emit $left plugin, yazipane, move-now
    Test-Step 'F6: 反対ペインへ移動' { (Test-Path "$R/b.txt") -and -not (Test-Path "$L/b.txt") }

    # コマンドラインの上限（約 32,000 文字）を超える数を選んでもコピーできる（パスを標準入力で渡す）
    $manySrc = Join-Path $work 'many-src'
    $manyDst = Join-Path $work 'many-dst'
    New-Item -ItemType Directory $manySrc, $manyDst | Out-Null
    1..400 | ForEach-Object { [IO.File]::WriteAllText((Join-Path $manySrc ('{0:000}-{1}.txt' -f $_, ('長' * 30))), '') }
    Send-Emit $left cd, $manySrc
    Send-Emit $right cd, $manyDst
    Test-Step 'F5: ファイルの多いフォルダを開く' { (& $dirsAre $manySrc $manyDst) -and (& $screen) -match '001-長' }
    Send-Emit $left toggle_all, '--state=on'; Send-Emit $left plugin, yazipane, copy-now
    Test-Step 'F5: 400 件を選んでもコピーできる' { @(Get-ChildItem $manyDst).Count -eq 400 }
    Start-Sleep 1   # 結果の通知と選択の解除を待つ
    Send-Emit $left cd, $L
    Send-Emit $right cd, $R
    Test-Step 'F5: 元のフォルダに戻る' { (& $dirsAre $L $R) -and (& $screen) -match 'a\.txt' }

    # y / p の共有。間に F5 を挟んでも y の内容は消えない
    Send-Emit $left reveal, (Join-Path $L 'c.txt'); Send-Emit $left yank; Start-Sleep 0.5
    Send-Emit $left reveal, (Join-Path $L 'd.txt'); Send-Emit $left plugin, yazipane, copy-now
    Test-Step 'F5: 2 回目のコピー' { Test-Path "$R/d.txt" }
    Send-Emit $right paste
    Test-Step '左で y → F5 → 右で p（F5 の後も y の内容が残る）' { Test-Path "$R/c.txt" }

    # 入れ替え / 反対ペインで開く / 同じ場所へ
    Send-Emit $left plugin, yazipane, swap
    Test-Step 'Alt+S: 左右の入れ替え' { & $dirsAre $R $L }
    Send-Emit $left plugin, yazipane, swap
    Test-Step 'Alt+S: もう一度で元に戻る' { & $dirsAre $L $R }
    Send-Emit $left reveal, (Join-Path $L 'sub'); Send-Emit $left plugin, yazipane, open-peer
    Test-Step 'Alt+I: カーソル位置のフォルダを反対ペインで開く' { & $dirsAre $L (Join-Path $L 'sub') }
    Send-Emit $left plugin, yazipane, push
    Test-Step '=: 反対ペインをこちらと同じ場所へ' { & $dirsAre $L $L }
    & ya pub-to $right yazipane-cd --str $R | Out-Null
    Test-Step '反対ペインを元の場所へ戻す' { & $dirsAre $L $R }
    Send-Emit $right plugin, yazipane, pull
    Test-Step 'Alt+O: こちらを反対ペインと同じ場所へ' { & $dirsAre $L $L }
    & ya pub-to $right yazipane-cd --str $R | Out-Null
    Test-Step '反対ペインを復元してから次の操作に進む' { & $dirsAre $L $R }
    Send-Emit $left reveal, (Join-Path $L 'sub'); Send-Emit $left plugin, yazipane, enter
    Test-Step 'Enter: フォルダに入る' { & $dirsAre (Join-Path $L 'sub') $R }
    Send-Emit $left cd, $L
    Test-Step 'Enter: 元のフォルダへ戻してから次の操作に進む' { & $dirsAre $L $R }

    # この起動の左ペインのログを使う（別の yazipane のログとは混ぜない）
    $logDir = Get-ChildItem (Join-Path $state 'logs') -Directory | Where-Object Name -Like "*-$($launcher.Id)-*" | Select-Object -First 1
    if (-not $logDir) { throw 'テストのログディレクトリが見つかりません' }
    $plog = Join-Path $logDir.FullName 'plugin-left.log'
    Test-Step '起動時に yazi の版を確かめる' { (Test-Path $plog) -and (Select-String -Path $plog -Pattern 'yazi version \d+\.\d+\.\d+' -Quiet) }
    # F3 は yazi のキーとして受け、WezTerm に知らせてペインも最大化する（実際の F3 をペインに送る）
    $f3 = [string][char]27 + 'OR'
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $f3
    Test-Step 'F3: プレビューの領域とペインを最大化する' { (& $anyZoomed) -and (Test-Path $plog) -and (Select-String -Path $plog -Pattern 'preview-max on -> ratio .*9999' -Quiet) }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $f3
    Test-Step 'F3: プレビューの領域と 2 画面を元に戻す' { -not (& $anyZoomed) -and (Select-String -Path $plog -Pattern 'preview-max off -> ratio 0,3,2' -Quiet) }
    Send-Emit $left plugin, yazipane, layout-single
    Test-Step '1 画面: yazi 本来の列の比率になる' { (Test-Path $plog) -and (Select-String -Path $plog -Pattern 'left layout single -> ratio' -Quiet) }
    Send-Emit $left plugin, yazipane, layout-dual
    Test-Step '2 画面: 2 画面用の比率に戻る' { Select-String -Path $plog -Pattern 'left layout dual -> ratio 0,' -Quiet }

    # 画面を止めて開くもの（エディタなど）の間は 1 画面になり、終わると 2 画面に戻る。
    # エディタは人によって違うので、数秒で終わるコマンドを yazi の shell --block で開いて確かめる。
    # 1 画面になったことを、コマンドが終わる前（約 9 秒）に確かめる
    $layouts = @(Select-String -Path $plog -Pattern 'left layout').Count
    Send-Emit $left shell, 'ping -n 10 127.0.0.1', '--block'
    Test-Step 'エディタなど（shell --block）を開いている間は 1 画面' { & $anyZoomed } 8
    Test-Step '閉じたら 2 画面に戻る' { -not (& $anyZoomed) } 25
    Start-Sleep -Seconds 1
    Test-Step 'エディタなどの開閉では yazi の列を切り替えない' { @(Select-String -Path $plog -Pattern 'left layout').Count -eq $layouts } 1

    # エディタなどを閉じた後は、WezTerm の報告する前面のプロセスが古いことがある。それでも F3 で 2 画面に戻る
    $offs = @(Select-String -Path $plog -Pattern 'preview-max off').Count
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $f3
    Test-Step 'F3: エディタなどを閉じた後もペインごと最大化する' { & $anyZoomed }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $f3
    Test-Step 'F3: エディタなどを閉じた後も 2 画面に戻る' { @(Select-String -Path $plog -Pattern 'preview-max off').Count -gt $offs -and -not (& $anyZoomed) }

    # エディタのターミナルなど、Alt+T 以外から yazi を起動すると yazipane の設定のまま動く。それでも反対ペインと連携しない
    Send-Emit $left shell, 'yazi', '--block'
    Start-Sleep 4
    Test-Step '入れ子の yazi: 開いている間も 1 画面のまま' { & $anyZoomed } 0
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'q'
    Test-Step '入れ子の yazi: q で自分だけ終わり、2 画面に戻る' { (& $paneCount) -eq 2 -and -not (& $anyZoomed) } 5

    # 1 画面 / 2 画面の切り替え（Ctrl+Shift+Z）は WezTerm に任せている。WezTerm 側で切り替えても yazi の列が追従する
    $leftPane = (wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object { $_.cwd -like '*left*' } | Select-Object -First 1).pane_id
    $rightPane = (wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object { $_.cwd -like '*right*' } | Select-Object -First 1).pane_id
    Send-Emit $left reveal, (Join-Path $L '長いファイル名のテスト.txt')
    Test-Step '左ペインのファイル名を表示する' { (& $title) -eq '長いファイル名のテスト.txt — yazipane' }
    Send-Emit $right reveal, (Join-Path $R 'right-title.txt')
    Start-Sleep -Seconds 1
    Test-Step '右ペインのカーソル移動ではタイトルを変えない' { (& $title) -eq '長いファイル名のテスト.txt — yazipane' }
    wezterm cli --no-auto-start activate-pane --pane-id $rightPane
    Test-Step 'フォーカスした右ペインに目印を出す' { (wezterm cli --no-auto-start get-text --pane-id $rightPane) -match '(?m)^ ▶ ' }
    Test-Step 'ウィンドウタイトルが右ペインの名前に変わる' { (& $title) -eq 'right-title.txt — yazipane' }
    wezterm cli --no-auto-start activate-pane --pane-id $leftPane
    Test-Step 'フォーカスを左へ戻すと目印も移る' {
        (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^ ▶ ' -and
        (wezterm cli --no-auto-start get-text --pane-id $rightPane) -notmatch '(?m)^ ▶ '
    }
    Test-Step 'ウィンドウタイトルが左ペインの名前に戻る' { (& $title) -eq '長いファイル名のテスト.txt — yazipane' }

    # 実際の Tab をペインに送り、yazi → WezTerm の知らせでペインが移ることを確かめる
    $activePane = { (wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object is_active).pane_id }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]9)
    Test-Step 'Tab: 左から右のペインへ移動する' { (& $activePane) -eq $rightPane }
    wezterm cli --no-auto-start send-text --pane-id $rightPane --no-paste ([string][char]9)
    Test-Step 'Tab: 右から左のペインへ戻る' { (& $activePane) -eq $leftPane }

    # yazi の既定の履歴移動は対象ペインだけに作用する。
    Send-Emit $left cd, (Join-Path $L 'sub')
    Test-Step '履歴: 左ペインの子フォルダを開く' { & $dirsAre (Join-Path $L 'sub') $R }
    Test-Step '空のフォルダではウィンドウタイトルを消す' { (& $title) -eq 'yazipane' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'H'
    Test-Step '履歴: H で左だけ前のフォルダに戻る' { & $dirsAre $L $R }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'L'
    Test-Step '履歴: L で左だけ次のフォルダに進む' { & $dirsAre (Join-Path $L 'sub') $R }
    Send-Emit $left cd, $L
    Test-Step '履歴: 左ペインを元の場所に戻す' { & $dirsAre $L $R }

    # 確認画面を開いている間に対象を消し、処理時に見つからない場合の一覧を実画面で確かめる。
    $vanished = Join-Path $L 'vanished.txt'
    Set-Content -LiteralPath $vanished -Value 'temporary'
    Test-Step '失敗一覧: テスト用ファイルが表示される' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match 'vanished\.txt' }
    Send-Emit $left reveal, $vanished
    Send-Emit $left plugin, yazipane, copy
    Test-Step '失敗一覧: コピーの確認画面が表示される' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '反対ペインへコピー' }
    Test-Step 'F5: 確認画面に対象と送り先が表示される' {
        $screen = wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String
        $screen -match '送り先:' -and $screen -match 'vanished\.txt' -and $screen -match '一覧に表示中'
    }
    Remove-Item -LiteralPath $vanished -Force
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "`r"
    Test-Step '失敗一覧: 消えた対象が失敗として表示される' {
        $screen = wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String
        $screen -match 'コピー・移動の結果' -and $screen -match '失敗\s+.*vanished\.txt'
    }
    if ($results[-1].Result -eq 'NG') { wezterm cli --no-auto-start get-text --pane-id $leftPane }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27)
    Test-Step '失敗一覧: Esc で閉じる' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -notmatch 'コピー・移動の結果' }

    Set-Content (Join-Path $L 'compare-left.txt') 'left'
    Set-Content (Join-Path $L 'compare-left2.txt') 'left2'
    Set-Content (Join-Path $R 'compare-right.txt') 'right'
    Set-Content (Join-Path $L 'compare-size.txt') 'short'
    Set-Content (Join-Path $R 'compare-size.txt') 'longer content'
    Set-Content (Join-Path $L 'compare-newer.txt') 'same'
    Set-Content (Join-Path $R 'compare-newer.txt') 'same'
    $compareTime = [DateTime]::UtcNow.AddMinutes(-10)
    [IO.File]::SetLastWriteTimeUtc((Join-Path $L 'compare-size.txt'), $compareTime)
    [IO.File]::SetLastWriteTimeUtc((Join-Path $R 'compare-size.txt'), $compareTime)
    [IO.File]::SetLastWriteTimeUtc((Join-Path $L 'compare-newer.txt'), $compareTime)
    [IO.File]::SetLastWriteTimeUtc((Join-Path $R 'compare-newer.txt'), $compareTime.AddMinutes(1))
    Send-Emit $left plugin, yazipane, compare
    Test-Step 'Alt+C: 左右の違いを一覧表示する' {
        $screen = wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String
        $screen -match '左のみ\s+compare-left.txt' -and $screen -match '右のみ\s+compare-right.txt' -and
        $screen -match 'サイズが違う\s+compare-size.txt' -and $screen -match '右が新しい\s+compare-newer.txt'
    }
    if ($results[-1].Result -eq 'NG') { wezterm cli --no-auto-start get-text --pane-id $leftPane }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]9)
    Test-Step 'Alt+C: Tab で左のみを表示する' {
        $screen = wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String
        $screen -match 'Tab: 左のみ' -and $screen -match '左のみ\s+compare-left.txt' -and $screen -notmatch '右のみ\s+compare-right.txt'
    }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27)
    Test-Step 'Alt+C: Esc で一覧を閉じる' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -notmatch '左のみ\s+compare-left.txt' }
    Send-Emit $left plugin, yazipane, compare
    Test-Step 'Alt+C: 反対側の項目を表示する前に一覧を開く' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '右のみ\s+compare-right.txt' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]9)
    Test-Step 'Alt+C: 左のみの分類を再表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match 'Tab: 左のみ' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]9)
    Test-Step 'Alt+C: 右のみの分類を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match 'Tab: 右のみ' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]13)
    # 結果の通知は数秒で消え、マシンが重いと画面から読み損ねるので、プラグインのログでも確かめる
    Test-Step 'Alt+C: 反対側の項目を表示する' {
        (Select-String -Path $plog -Pattern 'compare peer reveal true' -Quiet) -or
        (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '反対ペインに項目を表示しました'
    }
    Send-Emit $left plugin, yazipane, compare
    Test-Step 'Alt+C: 選択の前に一覧を再表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '左のみ\s+compare-left.txt' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 's'
    Test-Step 'Alt+C: S でこちら側の項目を選択する' {
        (Select-String -Path $plog -Pattern 'compare selected \d+' -Quiet) -or
        (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '選択しました'
    }
    Send-Emit $left plugin, yazipane, copy-now
    Test-Step 'Alt+C: 複数選択した差分を F5 でコピーできる' {
        (Test-Path -LiteralPath (Join-Path $R 'compare-left.txt')) -and
        (Test-Path -LiteralPath (Join-Path $R 'compare-left2.txt'))
    }
    if ($results[-1].Result -eq 'NG') {
        wezterm cli --no-auto-start get-text --pane-id $leftPane
        Get-ChildItem (Join-Path $state 'logs') -Recurse -Filter 'transfer-*.log' | ForEach-Object { Get-Content -LiteralPath $_.FullName }
    }
    Send-Emit $left plugin, yazipane, folder-pairs
    Test-Step 'Alt+B: 保存 / 復元メニューを表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^│> s\s+' }
    $wezLog = Join-Path $logDir.FullName 'wezterm.log'
    $otherPattern = "ime: layer pane $leftPane other"
    $mgrPattern = "ime: layer pane $leftPane mgr"
    $otherCount = if (Test-Path -LiteralPath $wezLog) { @(Select-String -LiteralPath $wezLog -SimpleMatch $otherPattern).Count } else { 0 }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 's'
    Test-Step 'Alt+B: 名前の入力欄を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match 'フォルダの組の名前' }
    Test-Step 'IME: 入力画面への遷移を WezTerm が受け取る' { @(Select-String -LiteralPath $wezLog -SimpleMatch $otherPattern).Count -gt $otherCount }
    $mgrCount = @(Select-String -LiteralPath $wezLog -SimpleMatch $mgrPattern).Count
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $pairName
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "`r"
    Test-Step 'Alt+B: フォルダの組を保存する' { Test-Path -LiteralPath $pairFile }
    Test-Step 'IME: 一覧への復帰を WezTerm が受け取る' { @(Select-String -LiteralPath $wezLog -SimpleMatch $mgrPattern).Count -gt $mgrCount }
    Send-Emit $left cd, $R
    Send-Emit $right cd, $L
    Test-Step 'Alt+B: 復元前に左右を入れ替える' { & $dirsAre $R $L }
    Send-Emit $left plugin, yazipane, folder-pairs
    Test-Step 'Alt+B: メニューを再表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^│> s\s+' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'o'
    Test-Step 'Alt+B: 保存した組を一覧に出す' {
        $pairText = wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String
        $script:pairMatch = [regex]::Match($pairText, '(?m)^│(?:> |  )([a-z0-9])[^\r\n]*?' + [regex]::Escape($pairName))
        $script:pairMatch.Success
    }
    if ($pairMatch.Success) { wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $pairMatch.Groups[1].Value }
    Test-Step 'Alt+B: 保存した左右のフォルダを復元する' { & $dirsAre $L $R }
    Send-Emit $left plugin, yazipane, folder-pairs
    Test-Step 'Alt+B: 最近使った順の確認前にメニューを表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^│> s\s+' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'r'
    Test-Step 'Alt+B: 最近復元した組を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match ('(?m)^│(?:> |  )[a-z0-9].*?' + [regex]::Escape($pairName)) }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27)
    Send-Emit $left plugin, yazipane, folder-pairs
    Test-Step 'Alt+B: 絞り込み前にメニューを表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^│> s\s+' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'f'
    Test-Step 'Alt+B: 絞り込みの入力欄を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '組の名前で絞り込み' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $pairName
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "`r"
    Test-Step 'Alt+B: 絞り込んだ組を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match ('(?m)^│(?:> |  )[a-z0-9].*?' + [regex]::Escape($pairName)) }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27)
    # 一時状態内に 36 件を追加して、実際の yazi で次ページと前ページを確かめる。
    $extraPairs = @(1..36 | ForEach-Object {
        $name = 'zz-smoke-{0:D2}' -f $_
        $path = Join-Path $state "pairs/$name.txt"
        [IO.File]::WriteAllText($path, "$name`n$L`n$R`n", [Text.UTF8Encoding]::new($false))
        $path
    })
    Send-Emit $left plugin, yazipane, folder-pairs
    Test-Step 'Alt+B: ページ確認前にメニューを表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^│> s\s+' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'o'
    Test-Step 'Alt+B: 1 ページ目を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '開く組 \(1/2\)' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27 + '[6~')
    Test-Step 'Alt+B: PageDown で 2 ページ目に移る' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '開く組 \(2/2\)' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27 + '[5~')
    Test-Step 'Alt+B: PageUp で 1 ページ目に戻る' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '開く組 \(1/2\)' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27)
    foreach ($path in $extraPairs) { Remove-Item -LiteralPath $path -ErrorAction Stop }
    Send-Emit $left plugin, yazipane, folder-pairs
    Test-Step 'Alt+B: 削除メニューを表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '(?m)^│> s\s+' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'd'
    Test-Step 'Alt+B: 削除する組を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match ('(?m)^│(?:> |  )[a-z0-9].*?' + [regex]::Escape($pairName)) }
    $pairText = (wezterm cli --no-auto-start get-text --pane-id $leftPane | Out-String)
    $pairMatch = [regex]::Match($pairText, '(?m)^│(?:> |  )([a-z0-9])[^\r\n]*?' + [regex]::Escape($pairName))
    if ($pairMatch.Success) { wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste $pairMatch.Groups[1].Value }
    Test-Step 'Alt+B: 削除の確認を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match '削除' }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste 'y'
    Test-Step 'Alt+B: 確認した組を削除する' { -not (Test-Path -LiteralPath $pairFile) }
    $driveRoot = [IO.Path]::GetPathRoot($L)
    $drivePattern = '(?im)^│> ' + [regex]::Escape($driveRoot.Substring(0, 1)) + '[^\r\n]*?' + [regex]::Escape($driveRoot)
    Send-Emit $left plugin, yazipane, drives
    Test-Step 'Alt+D: ドライブの一覧を左寄せで表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match $drivePattern }
    if ($results[-1].Result -eq 'NG') { wezterm cli --no-auto-start get-text --pane-id $leftPane }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]27)
    Test-Step 'Alt+D: Esc で一覧を閉じる' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -notmatch $drivePattern }
    Send-Emit $left plugin, yazipane, drives
    Test-Step 'Alt+D: 再び一覧を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match $drivePattern }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ($driveRoot.Substring(0, 1).ToLowerInvariant())
    Test-Step 'Alt+D: 英字キーでドライブへ移動する' { (Get-Content (Join-Path $state 'last-left.txt') -Raw).Trim() -eq $driveRoot }
    Send-Emit $left cd, $L
    Test-Step 'ドライブ選択後に元の場所へ戻る' { (Get-Content (Join-Path $state 'last-left.txt') -Raw).Trim() -eq $L }
    Send-Emit $left plugin, yazipane, drives
    Test-Step 'Alt+D: 矢印操作の前に一覧を表示する' { (wezterm cli --no-auto-start get-text --pane-id $leftPane) -match $drivePattern }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "`e[A"
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste "`r"
    Test-Step 'Alt+D: 上矢印と Enter で先頭のドライブへ移動する' { (Get-Content (Join-Path $state 'last-left.txt') -Raw).Trim() -eq $driveRoot }
    Send-Emit $left cd, $L
    Test-Step '矢印操作後に元の場所へ戻る' { (Get-Content (Join-Path $state 'last-left.txt') -Raw).Trim() -eq $L }
    $singles = @(Select-String -Path $plog -Pattern 'left layout single').Count
    wezterm cli --no-auto-start zoom-pane --pane-id $leftPane --zoom
    Test-Step 'WezTerm で 1 画面にすると yazi が本来の 3 列になる' { @(Select-String -Path $plog -Pattern 'left layout single').Count -gt $singles }
    Send-Emit $left reveal, (Join-Path $L '長いファイル名のテスト.txt')
    Test-Step '1 画面でもファイル名をタイトルに表示する' { (& $title) -eq '長いファイル名のテスト.txt — yazipane' }
    $duals = @(Select-String -Path $plog -Pattern 'left layout dual').Count
    wezterm cli --no-auto-start zoom-pane --pane-id $leftPane --unzoom
    Test-Step 'WezTerm で 2 画面に戻すと yazi も 2 画面用の列に戻る' { @(Select-String -Path $plog -Pattern 'left layout dual').Count -gt $duals }

    wezterm cli --no-auto-start zoom-pane --pane-id $leftPane --zoom
    Test-Step 'Tab: 移動の前に 1 画面にする' { & $anyZoomed }
    wezterm cli --no-auto-start send-text --pane-id $leftPane --no-paste ([string][char]9)
    Test-Step 'Tab: 1 画面なら 2 画面に戻して移動する' { (& $activePane) -eq $rightPane -and -not (& $anyZoomed) }
    wezterm cli --no-auto-start send-text --pane-id $rightPane --no-paste ([string][char]9)
    Test-Step 'Tab: 左のペインに戻してから次の操作に進む' { (& $activePane) -eq $leftPane }

    # 前回のフォルダの記録
    Test-Step '今のフォルダを記録する' { (Get-Content (Join-Path $state 'last-left.txt') -Raw).Trim() -eq $L }

    # --reuse: 起動中のウィンドウで指定のフォルダを開き、新しいウィンドウは開かない
    $second = Start-Process -FilePath $exe -ArgumentList '--reuse', "`"$R`"", "`"$(Join-Path $L 'sub')`"" -PassThru
    $finished = $second.WaitForExit(15000)
    if (-not $finished) {
        # 新しいウィンドウを開いてしまった（WezTerm の終了を待っている）。後片付けして失敗にする
        Get-CimInstance Win32_Process -Filter "ParentProcessId=$($second.Id)" | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
        Stop-Process -Id $second.Id -Force -ErrorAction SilentlyContinue
    }
    Test-Step '--reuse: 2 回目の起動はすぐに終わる' { $finished } 0
    Test-Step '--reuse: 新しいウィンドウは開かない' {
        @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" | Where-Object { $_.CommandLine -like "*$work*" }).Count -eq 2
    } 0
    Test-Step '--reuse: 起動中のペインが指定のフォルダに移る' { & $dirsAre $R (Join-Path $L 'sub') }

    wezterm cli --no-auto-start activate-pane --pane-id $rightPane
    wezterm cli --no-auto-start zoom-pane --pane-id $rightPane --zoom
    $paneMode = Join-Path $state 'pane-mode.txt'
    Test-Step '右の 1 画面を保存する' { (Test-Path -LiteralPath $paneMode) -and (Get-Content -LiteralPath $paneMode -Raw).Trim() -eq 'right' }

    # q で両方のペインを終了する
    Send-Emit $left plugin, yazipane, quit
    Test-Step 'q: 両方のペインとウィンドウが終了する' {
        -not (Get-Process -Id $wez -ErrorAction SilentlyContinue) -and
        -not (Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" | Where-Object { $_.CommandLine -like "*$work*" })
    } 20
    Test-Step '終了時に右の 1 画面の記録を維持する' { (Get-Content -LiteralPath $paneMode -Raw).Trim() -eq 'right' }

    $env:WEZTERM_UNIX_SOCKET = $null
    $launcher = Start-Process -FilePath $exe -ArgumentList '--debug', "`"$L`"", "`"$R`"" -PassThru
    Test-Step '再起動後に 2 つの yazi が起動する' {
        $script:restarted = @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" |
            Where-Object { $_.CommandLine -like "*$work*" -and $_.CommandLine -match '--client-id (\d+)' })
        $script:restarted.Count -eq 2
    } 60
    if ($restarted.Count -ne 2) { throw '再起動した yazi の識別に失敗しました' }
    $leftYazi = $restarted | Where-Object { $_.CommandLine -like "*$L*" } | Select-Object -First 1
    $left = [uint64]($leftYazi.CommandLine -replace '.*--client-id (\d+).*', '$1')
    $wez = $leftYazi.ParentProcessId
    $env:WEZTERM_UNIX_SOCKET = Join-Path $env:USERPROFILE ".local\share\wezterm\gui-sock-$wez"
    Test-Step '右の 1 画面を復元する' {
        @(& wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object {
            $_.is_zoomed -and ([string]$_.cwd).Replace('\', '/').Contains($R.Replace('\', '/'))
        }).Count -eq 1
    }
    $newLog = Join-Path $state "logs"
    Test-Step '復元したペインを yazi の 3 列表示にする' {
        $dir = Get-ChildItem -LiteralPath $newLog -Directory | Where-Object Name -Like "*-$($launcher.Id)-*" | Select-Object -First 1
        $rightLog = if ($dir) { Join-Path $dir.FullName 'plugin-right.log' } else { $null }
        $rightLog -and (Test-Path -LiteralPath $rightLog) -and (Select-String -LiteralPath $rightLog -SimpleMatch 'startup single -> ratio' -Quiet)
    }
    $restoredPane = (& wezterm cli --no-auto-start list --format json | ConvertFrom-Json | Where-Object is_zoomed | Select-Object -First 1).pane_id
    & wezterm cli --no-auto-start zoom-pane --pane-id $restoredPane --unzoom
    Test-Step '2 画面への変更を保存する' { (Get-Content -LiteralPath $paneMode -Raw).Trim() -eq 'dual' }
    Send-Emit $left plugin, yazipane, quit
    Test-Step '復元を確認したウィンドウを終了する' { -not (Get-Process -Id $wez -ErrorAction SilentlyContinue) } 30
    $env:WEZTERM_UNIX_SOCKET = $null
    $launcher = Start-Process -FilePath $exe -ArgumentList '--debug', "`"$L`"", "`"$R`"" -PassThru
    Test-Step '2 画面で再起動するため yazi が起動する' {
        $script:restarted = @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" |
            Where-Object { $_.CommandLine -like "*$work*" -and $_.CommandLine -match '--client-id (\d+)' })
        $script:restarted.Count -eq 2
    } 60
    if ($restarted.Count -ne 2) { throw '再起動した yazi の識別に失敗しました' }
    $leftYazi = $restarted | Where-Object { $_.CommandLine -like "*$L*" } | Select-Object -First 1
    $left = [uint64]($leftYazi.CommandLine -replace '.*--client-id (\d+).*', '$1')
    $wez = $leftYazi.ParentProcessId
    $env:WEZTERM_UNIX_SOCKET = Join-Path $env:USERPROFILE ".local\share\wezterm\gui-sock-$wez"
    Test-Step '2 画面を復元する' {
        $panes = @(& wezterm cli --no-auto-start list --format json | ConvertFrom-Json)
        $panes.Count -eq 2 -and @($panes | Where-Object is_zoomed).Count -eq 0
    }

    # Alt+N: 新しいウィンドウが、呼び出したコマンドの終了に巻き込まれずに残る（yazi はコマンドの子孫をジョブで終了させる）
    Send-Emit $left plugin, yazipane, new-window
    $otherYazi = { @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" |
        Where-Object { $_.CommandLine -like "*$work*" -and $_.CommandLine -match '--client-id (\d+)' -and $_.ParentProcessId -ne $wez }) }
    Test-Step 'Alt+N: 同じ左右のフォルダで新しいウィンドウを開く' { @(& $otherYazi).Count -eq 2 } 60
    Start-Sleep -Seconds 3
    Test-Step 'Alt+N: 新しいウィンドウが開いたまま残る' { @(& $otherYazi).Count -eq 2 } 0
    $second = & $otherYazi | Select-Object -First 1
    if (-not $second) { throw 'Alt+N で開いた yazi の識別に失敗しました' }
    Send-Emit ([uint64]($second.CommandLine -replace '.*--client-id (\d+).*', '$1')) plugin, yazipane, quit
    Test-Step 'Alt+N: 新しいウィンドウだけを終了する' { @(& $otherYazi).Count -eq 0 -and (Get-Process -Id $wez -ErrorAction SilentlyContinue) } 30

    # Alt+R: 設定を組み立て直して開き直し、新しいウィンドウが出てから古いほうを閉じる
    $keymapOut = Join-Path $state 'yazi/keymap.toml'
    Set-Content -LiteralPath $keymapOut -Value '# 組み立て直されたことを確かめるための内容'
    Send-Emit $left plugin, yazipane, restart
    Test-Step 'Alt+R: 古いウィンドウを閉じる' { -not (Get-Process -Id $wez -ErrorAction SilentlyContinue) } 60
    Test-Step 'Alt+R: 同じ左右のフォルダで開き直す' {
        $script:restarted = @(Get-CimInstance Win32_Process -Filter "Name='yazi.exe'" |
            Where-Object { $_.CommandLine -like "*$work*" -and $_.CommandLine -match '--client-id (\d+)' -and $_.ParentProcessId -ne $wez })
        $script:restarted.Count -eq 2 -and
        @($script:restarted | Where-Object { $_.CommandLine -like "*$L*" }).Count -eq 1 -and
        @($script:restarted | Where-Object { $_.CommandLine -like "*$R*" }).Count -eq 1
    } 60
    Test-Step 'Alt+R: 設定を組み立て直す' { (Get-Content -LiteralPath $keymapOut -Raw) -match 'plugin yazipane restart' }
    if ($restarted.Count -ne 2) { throw '開き直した yazi の識別に失敗しました' }
    $leftYazi = $restarted | Where-Object { $_.CommandLine -like "*$L*" } | Select-Object -First 1
    $left = [uint64]($leftYazi.CommandLine -replace '.*--client-id (\d+).*', '$1')
    $wez = $leftYazi.ParentProcessId
    Start-Sleep -Seconds 3
    Test-Step 'Alt+R: 開き直したウィンドウが残る' { Get-Process -Id $wez -ErrorAction SilentlyContinue } 0
    Send-Emit $left plugin, yazipane, quit
    Test-Step 'Alt+R: 開き直したウィンドウを終了する' { -not (Get-Process -Id $wez -ErrorAction SilentlyContinue) } 30
}
finally {
    if (Test-Path -LiteralPath $pairFile) { Remove-Item -LiteralPath $pairFile -Force }
    # 失敗して残ったウィンドウを閉じる。起動を待つ途中で失敗すると $wez が分からないので、
    # このテストの作業フォルダ・状態フォルダを引数に持つプロセス（yazipane.exe / wezterm-gui.exe / yazi.exe）を探して終了する
    $leftovers = @(Get-CimInstance Win32_Process | Where-Object {
        $_.CommandLine -and ($_.CommandLine -like "*$work*" -or $_.CommandLine -like "*$testSession*")
    })
    foreach ($p in $leftovers) { Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue }
    foreach ($p in $leftovers) { Wait-Process -Id $p.ProcessId -Timeout 10 -ErrorAction SilentlyContinue }
    $env:YAZIPANE_TEST_SESSION = $oldTestSession
    $resolvedRoot = [IO.Path]::GetFullPath((Join-Path $env:LOCALAPPDATA 'yazipane/smoke'))
    $resolvedState = [IO.Path]::GetFullPath($state)
    if ((Split-Path $resolvedState -Parent) -eq $resolvedRoot -and (Test-Path -LiteralPath $resolvedState)) {
        Remove-Item -LiteralPath $resolvedState -Recurse -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}

$results | Format-Table -AutoSize
$ng = @($results | Where-Object Result -eq 'NG').Count
if ($ng -gt 0) {
    Write-Host "$ng 件失敗しました" -ForegroundColor Red
    exit 1
}
Write-Host "すべて成功しました（$($results.Count) 件）" -ForegroundColor Green
