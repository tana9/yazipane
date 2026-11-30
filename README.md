# yazipane

WezTerm 上で [yazi](https://github.com/sxyazi/yazi) を左右 2 画面に並べて起動する、Windows 用のランチャー（非公式）。

## 必要なもの

- [WezTerm](https://wezterm.org/)（`wezterm-gui.exe` が PATH 上にあること）
- [yazi](https://yazi-rs.github.io/)（`yazi.exe` が PATH 上にあること）

動作を確認した組み合わせは Windows 上の yazi `26.9.1` と WezTerm `20240203-110809-5046fc22`。ほかの版では yazi の内部 UI や WezTerm の動作が異なる場合がある。
Windows API の定義に使う go-win32api は 64-bit のみを公式のサポート・テスト対象としている。

## インストール

[GitHub Releases](https://github.com/tana9/yazipane/releases) の `yazipane-<版>-windows-amd64.zip`（64-bit 版のみ）を展開し、
`yazipane.exe` を PATH の通ったフォルダに置く。zip には exe・LICENSE・THIRD-PARTY-NOTICES.md だけが入っている。

[Scoop](https://scoop.sh/) を使う場合は、リリースに添付した定義から入れられる:

```powershell
scoop install https://github.com/tana9/yazipane/releases/latest/download/yazipane.json
```

## ビルド

[Go](https://go.dev/) 1.27 以降が必要（ビルド専用ツールチェーンのみで、Visual Studio Build Tools などは不要）。

```powershell
go build -ldflags="-H=windowsgui -s -w" -o bin/yazipane.exe .
```

テストは `task test`。Go の単体テスト（`go test ./...`）に加えて、yazi のプラグインのテスト
（`lua/plugin_test.lua`。yazi の API を偽物に差し替えて操作ごとの動きを確かめる。`lua` が必要: `scoop install lua`）も実行する。
Go のテストでは一時フォルダに exe をビルドし、サブコマンドの出力と終了コードも確認する。

GitHub Actions の CI は push とプルリクエストで Windows 上の Go / Lua テスト、書式・静的チェック、ビルド確認を実行する（`v` で始まるタグの push では、下の「リリースの手順」のとおり配布物も作る）。WezTerm を開くスモークテストと手動操作の確認は含まない。

```
go.mod
├─ main.go / embed.go      エントリポイント（サブコマンドの振り分け、assets/ の埋め込み）
├─ internal/
│  ├─ commands/             プラグインから呼ばれるサブコマンド（右クリックメニュー、クリップボード、ドラッグ、コピー / 移動、ドライブ、フォルダの組、エクスプローラー）
│  ├─ common/                補助（ファイル操作、ログ）
│  ├─ interop/                Win32 / COM の共通部品（vtable 呼び出し、ShellItems、OwnerWindow）
│  ├─ launch/                 ランチャー（起動処理、設定の合成、ウィンドウのアイコンと位置、--reuse 用の記録）
│  └─ testutil/                テスト用（STA スレッドでの実行）
├─ assets/                 exe に埋め込む WezTerm / yazi の設定とプラグイン
├─ icon/                   アイコン（tools/make-icon.ps1 で生成）
├─ lua/                    yazi プラグイン / wezterm.lua のテスト
└─ tools/                  開発用スクリプト（Taskfile から呼ぶ）
```

[Task](https://taskfile.dev)（`scoop install task`）を使う場合:

| コマンド | 内容 |
|---|---|
| `task restart [-- 左 右]` | 起動中の yazipane を終了 → ビルド → 起動（開発中はこれ） |
| `task build` | ビルド（変更が無ければ省略） |
| `task test` | 単体テスト |
| `task coverage` | 単体テストのカバレッジ（パッケージごとのカバレッジ） |
| `task coverage-all` | 単体テストとスモークテストのカバレッジを合算する（スモークテストは `-cover` 付きでビルドした exe で動かし、GOCOVERDIR で子プロセスも含めて測る。WezTerm のウィンドウが開く） |
| `task ui-smoke` | 実際のキー入力でコピー・移動・クリップボード・メニュー操作を試す（ウィンドウが前面になり、クリップボードを一時的に使う） |
| `task lint` | 書式と静的チェック（Go が `gofmt` / `go vet` のとおりか、Lua を lua-language-server と yazi / WezTerm の型定義で。`scoop install lua-language-server` が必要） |
| `task smoke` | テスト専用の状態フォルダで起動し、ペイン間の連携などを `ya emit-to` で確かめる（WezTerm のウィンドウが開く） |
| `task run [-- 左 右]` / `task debug` | 起動 / `--debug` 付きで起動 |
| `task log` | `--debug` 時のログを表示 |
| `task stop` | 起動中の yazipane を終了（普段使いの WezTerm / yazi には触れない） |
| `task icon` | アイコン（icon/yazipane.ico）の再生成 |
| `task versioninfo` | exe に埋め込むアイコン・バージョン情報・マニフェスト（resource_windows_\*.syso）の再生成 |
| `task package` | 配布用の zip と scoop の定義を `dist/` に作る |
| `task clean` | ビルド成果物（`bin/`・`dist/`）の削除 |

リリースの手順: `main.go` の `version` と `versioninfo.json` の版を上げて `task versioninfo` を実行し、コミットしてから
`v<版>` のタグを push する。`.github/workflows/release.yml` がテストの後に `tools/package.ps1` で zip と scoop の定義を作り、
下書きのリリースに添付する（タグ・`main.go`・`versioninfo.json`・exe に埋め込まれた版が食い違うと失敗する）。内容を確かめてから GitHub の画面で公開する。

yazipane.exe は WezTerm の終了まで待機するため、起動中は exe を上書きできない。ビルドし直すときは `task restart` を使う。

`bin\yazipane.exe`（単一のネイティブ exe、約 3.7MB）ができる。ランタイムのインストールは不要。
右クリックのたびに起動されるため、起動の速いコンパイル言語にしている。

## 使い方

```powershell
yazipane                 # 前回終了時のフォルダを開く（初回はカレントディレクトリ、ダブルクリック時はホーム）
yazipane .               # 両ペインともカレントディレクトリ
yazipane C:\work         # 両ペインとも C:\work
yazipane C:\src D:\dst   # 左 C:\src / 右 D:\dst
yazipane --debug ...     # %LOCALAPPDATA%\yazipane\logs に起動ごとのログを書き、yazi のログも有効にする
yazipane --reuse ...     # yazipane が起動中なら、新しいウィンドウを開かずにそのウィンドウで開く（フォルダの指定が無ければ前面に出すだけ）
yazipane --register      # エクスプローラーの右クリックメニューに「yazipane で開く」を追加する
yazipane --unregister    # 上で追加したメニューを消す
```

ウィンドウの位置・大きさ（最大化しているかどうかも）は終了時の状態を覚えておき、次回の起動時に戻す（初回は最大化）。
複数起動している場合は、最後に動かしたウィンドウの状態が残る。

`--reuse` は、起動中のウィンドウが複数あるときは最後に起動したものを使う。`ya.exe` が見つからないときは、フォルダを指定しても新しく起動する。

`--register` は現在のユーザーだけに登録する（管理者権限は不要）。フォルダ・フォルダの背景・ドライブの右クリックメニューに出る
（Windows 11 では「その他のオプションを確認」の中）。登録されるのは実行した exe の場所なので、exe を移動したら登録し直す。

`task log` は最新のデバッグ起動のログを表示する。ログは起動ごとのフォルダ内でプロセスとペイン別に保存される。
ログのフォルダは新しいもの 20 回分だけを残し、それより古いものは `--debug` で起動したときに消す。
ログにはユーザー名を含むパスや操作したファイル名が記録されるため、共有する前に内容を確認する。

普段の `yazi.toml` / `keymap.toml` が読めない場合は、yazipane の設定だけで起動し、左ペインに警告を表示する。
警告に表示された設定ファイルの内容やアクセス権を直してから yazipane を再起動する。反対ペインの応答がない場合は、起動を待って再試行し、解消しなければ再起動する。

## ショートカット

### ペインの操作（WezTerm）

| キー | 動作 |
|---|---|
| `Ctrl+Tab` | 次のペインへ移動 |
| `Ctrl+Shift+Tab` | 前のペインへ移動 |
| `Ctrl+Shift+Z` | 1 画面（今のペインを最大化）/ 2 画面を切り替える（WezTerm の既定のキー） |
| `Ctrl+Shift+Alt+←` / `→` | ペインの境目を左右に動かす（WezTerm の既定のキー） |
| `Ctrl+Shift+E` | 左右のペインを同じ幅に戻す |

- マウスでペインをクリックしても切り替えられる。非アクティブなペインは暗く表示され、アクティブなペインのステータスバーに `▶` が付く（目印には `ya.exe` が必要）。
- ウィンドウタイトルに左右のフォルダ名（1 画面のときは `[1画面]` と表示中のフォルダ名）が出る。
- 1 画面のときは yazi が普段の 3 列表示（普段の `yazi.toml` の `ratio`）になり、2 画面に戻すと 2 画面用の表示に戻る。
- 1 画面のときに `Ctrl+Tab` を押すと 2 画面に戻ってからペインを移動する。
- yazi からエディタなど（普段の `yazi.toml` の opener で `block = true` のもの。nvim など）を開くと、開いている間だけそのペインが 1 画面になり、閉じると 2 画面に戻る。
  - 開く前から自分で 1 画面にしていた場合と、開いている途中で自分で 2 画面に戻した場合は、閉じてもそのまま。
  - 画像や PDF など別のアプリで開くもの（`orphan = true`）では切り替わらない。
- 自動 1 画面を無効にするには、普段の WezTerm 設定に `require('wezterm').GLOBAL.yazipane_auto_zoom = false` を追加する。元に戻すときは `true` にする。手動の `Ctrl+Shift+Z` は引き続き使える。
- yazipane のウィンドウでは、普段の WezTerm 設定を書き換えても自動では読み直さない（`Ctrl+Shift+R` で読み直せる）。
- `Ctrl+Tab` / `Ctrl+Shift+Tab` / `Ctrl+Shift+E` は WezTerm が処理するため、ペイン内で開いたエディタでもペイン操作になる。
- 1 画面のときも反対ペインは裏で動いているので、F5 / F6 で見えていない反対ペインへコピー / 移動できる。

### 2 画面の連携（yazipane プラグイン）

| キー | 動作 |
|---|---|
| `q` | 両方のペインを終了する（片方だけ残らないように） |
| `F5` | 選択ファイル（選択がなければカーソル位置）を反対ペインへコピー（件数とコピー先を確認してから） |
| `F6` | 同じく反対ペインへ移動 |
| `=` | 反対ペインを、こちらと同じフォルダで開く |
| `Alt+O` | こちらを、反対ペインと同じフォルダにする |
| `Alt+S` | 左右のフォルダを入れ替える |
| `Alt+I` | カーソル位置のフォルダを反対ペインで開く |
| `Alt+N` | 同じ左右のフォルダで新しいウィンドウを開く |
| `Alt+B` | 左右のフォルダの組に名前を付けて保存 / 復元 / 削除する（最大 360 件） |
| `Alt+D` | ドライブの一覧を表示し、英字キーまたは `↑` / `↓` と `Enter` で選んで移動する |
| `Alt+E` | 今のフォルダをエクスプローラーで開く（カーソル位置の項目を選択した状態で。yazi の既定の opener の reveal と同じ `explorer /select,…`） |
| `!` | 今のフォルダで Windows Terminal を開く（yazi の shell で `wt -d .` を実行する。Windows Terminal が必要）。新しいウィンドウにするか、開いているウィンドウのタブにするかは Windows Terminal の設定（スタートアップ →「新しいインスタンスの動作」）に従う |
| `Ctrl+C` | 選択ファイル（選択がなければカーソル位置）をクリップボードにコピー（エクスプローラーや Teams などで `Ctrl+V`） |
| `Alt+X` | 選択ファイルをクリップボードに切り取り（エクスプローラーなどで貼り付けると移動） |
| `Ctrl+V` | エクスプローラーなどでコピー / 切り取りしたファイルを今のフォルダに貼り付け |
| ドラッグ | ファイルをほかのアプリへドラッグ&ドロップ（試作。コピーかショートカットの作成のみで、移動はしない） |
| `Alt+L` | 列の表示を「2 画面用（親フォルダ列なし）」/「yazi 本来の 3 列」で切り替え（このペインのみ） |
| `Alt+P` | プレビュー列（各ペインの右の列）の表示 / 非表示を切り替え（両ペイン同時） |
| `Alt+C` | 左右の違いを一覧表示する。`S` でこちらにしかない項目・こちらの方が新しいファイルを選択できる |
| `Alt+H` | yazipane のキーの一覧を表示する（WezTerm 側のキーも含む。yazi のキーは `F1`） |
| 右クリック / `Shift+F10` | Windows の右クリックメニュー（先頭に「反対ペインへコピー / 移動」「パスをコピー」） |

- `Alt+B` では `s` で保存、`o` で復元、`d` で削除、`f` で名前を絞り込んで復元、`r` で最近復元を指示した順に表示する。絞り込みは部分一致（英字の大文字・小文字を区別しない）。36 件を超える一覧は `PageUp` / `PageDown` でページを切り替える。組の名前は英字の大文字・小文字を区別しない（`Work` で保存すると `work` の組を上書きする）。保存先は `%LOCALAPPDATA%\yazipane\pairs`。復元時は両方のフォルダを確かめ、開けない側とパスを通知する。
- `Alt+C` の一覧は `↑` / `↓` と `PageUp` / `PageDown` で行を選び、`Tab` ですべて / 左のみ / 右のみ / 新旧 / 種類・サイズ / 情報取得失敗を切り替える。`Enter` で選択行の項目を表示し、`Esc` で閉じる。反対側にしかない項目は反対ペインに表示する。`S` を押すと選択中の分類に含まれるこちら側の「こちらのみ」「こちらが新しい」を選び、`F5` でコピーできる。隠しファイルを含む直下を比較する。ファイルは名前・種類・更新日時・サイズを比べ、フォルダは名前と種類（存在するか）だけを比べる。ファイルの内容やサブフォルダの中は比較しない。移動・選択の対象は各ペインの一覧に表示されている項目だけ。
- 右クリックとドラッグは、現在のフォルダの列（中央の列）だけが対象。親フォルダ / プレビューの列は yazi の既定の動作のまま。
- ドラッグは、ファイルの行の上でボタンを押して始めたときだけ。選択項目のうち別フォルダにあるものは対象外になり、件数を通知する。
- 外部から WezTerm へのドロップは、ファイルのパスを端末に入力する WezTerm の機能であり、ファイルのコピー / 移動ではない。ファイルを現在のフォルダに取り込むには `Ctrl+V` を使う。
- 右クリックした項目が選択に含まれていれば選択全体、含まれていなければ選択を解除してその項目だけが対象になる（エクスプローラーと同じ）。
- メニューの「名前の変更」はエクスプローラーの外では動かないため、yazi の名前変更（`r` と同じ）になる。
- `Shift+F10` のときは、カーソル位置のファイルの上にメニューを表示する（WezTerm が記録したそのウィンドウのペイン位置から計算する。分からなければ今のマウス位置になる）。
- Windows のメニューは 1 つのフォルダの中身にしか出せないため、別のフォルダにある選択項目は対象外になる（件数を通知する）。
- 1 画面のときの `Alt+P` は表示中のペインだけを切り替える。
- 2 画面のときの `Alt+P` の状態（プレビュー列を隠しているか）は `%LOCALAPPDATA%\yazipane\preview.txt` に保存し、次回起動時に復元する。1 画面のときの切り替えは保存しない。
- `Alt+L` の状態もペインごとに `%LOCALAPPDATA%\yazipane\layout-left.txt` / `layout-right.txt` に保存し、次回起動時に復元する。WezTerm で 1 画面にしている間の切り替えは保存しない（起動時は 2 画面のため）。

- F5 / F6 と `Ctrl+V` は、エクスプローラーと同じ Windows のファイル操作で行う。
  - F5 / F6 の確認画面には送り先、対象の例、現在の一覧に表示中の件数とその他の件数を表示する。
  - 同名のファイルがあるときは、エクスプローラーと同じダイアログで置き換え / スキップを選べる。進捗もエクスプローラーのダイアログに出る（yazi のタスク一覧には出ない）。
  - エクスプローラーの「元に戻す」（エクスプローラー上で `Ctrl+Z`）で取り消せる。
  - `y` / `x` でヤンクした内容には影響しない。
  - 確認なしでコピー / 移動したい場合は、普段の `keymap.toml` で `plugin yazipane copy-now` / `plugin yazipane move-now` を割り当てる。
  - 右クリックメニューの「反対ペインへコピー / 移動」は確認を出さない。
- 両ペインが同じフォルダのときは、コピー / 移動せずに警告を出す。
- ステータスバーの右側に、今のドライブの空き容量を表示する（ネットワークパス `\\server\share` では表示しない）。
- `Ctrl+V` で切り取ったファイルをすべて移動できた後はクリップボードを空にする。スキップや失敗がある場合や、移動中に内容が変わった場合は残す。同じフォルダへコピーを貼り付けると「- コピー」の付いた名前で複製する。
- `y` / `x` でヤンクした内容は反対ペインにも引き継がれるので、左で `y` → 右で `p` のようにも使える（yazi 組み込みの `session` プラグインの `sync_yanked`）。

### よく使う yazi の基本操作（既定のキー）

| キー | 動作 |
|---|---|
| `j` / `k`、`↓` / `↑` | カーソルを上下に移動 |
| `h` / `l`、`←` / `→` | 親フォルダへ戻る / フォルダに入る |
| `H` / `L` | このペインの移動履歴を戻る / 進む |
| `z` / `Z` | fzf で項目を探す / zoxide の履歴からフォルダへ移動する（それぞれ `fzf` / `zoxide` が必要） |
| `Enter` | 開く |
| `Space` | 選択を切り替え |
| `Ctrl+A` | すべて選択 |
| `v` | 範囲選択モード |
| `y` / `x` / `p` | コピー / 切り取り / 貼り付け（同じペイン内） |
| `d` / `D` | ごみ箱へ移動 / 完全に削除 |
| `a` | ファイルを作成（名前の最後に `\` を付けるとフォルダ） |
| `r` | 名前を変更（複数選択時は一括変更） |
| `/` | 今のフォルダ内を検索 |
| `f` | 今のフォルダ内の表示を絞り込む |
| `s` / `S` | ファイル名 / 内容を検索（それぞれ `fd` / `ripgrep` が必要） |
| `c` → `c` | カーソル位置のパスをコピー |
| `,` → `m` / `M` | 更新日時順 / 逆順に並べ替え |
| `.` | 隠しファイルの表示を切り替え |
| `F1` または `~` | ヘルプ（yazi のキーの一覧） |
| `q` | 終了（yazipane では両方のペインを終了する） |

普段の `keymap.toml` に書いたキーもそのまま使える（yazipane のキーと重なった場合は yazipane が優先）。
`Ctrl+C` は yazi の既定の「タブを閉じる」を置き換える。タブを閉じるには `Ctrl+C` 以外のキーを普段の `keymap.toml` で `close` に割り当てる。
WezTerm 側のキー（`Ctrl+Tab` など）は yazi のヘルプには表示されない（`Alt+H` で確認できる）。

### 操作例

- 左から右にコピー: 左でファイルを `Space` で選び、`F5` → コピー先を確認して決定する。
- エクスプローラーのファイルを貼り付け: エクスプローラーでコピーし、移動先のペインで `Ctrl+V` を押す。
- 左右の場所を保存: 両ペインを目的のフォルダに移動し、`Alt+B` → `s` → 名前を入力する。復元は `Alt+B` → `o`。
- 違いを確認: `Alt+C` で一覧を開き、`S` でこちら側の候補を選択してから `F5` でコピーする。
- 一括リネーム: `Space` や `v` で複数の項目を選び、`r` を押す。開いたエディタで名前の一覧を編集し、保存して終了する。
  エディタは普段の yazi の opener 設定で決まる。一括リネーム専用のエディタは [yazi の設定例](https://yazi-rs.github.io/docs/tips/#specify-a-different-editor-for-bulk-renaming) を参照。

### yazi / WezTerm の更新後

バージョンを `yazi --version` と `wezterm --version` で確認し、`task test`、`task lint`、`task smoke` を実行する。実画面では `Alt+D`、`Alt+C`、右クリック、ペインの切り替えも確認する。`task smoke` は `%LOCALAPPDATA%\yazipane\smoke` の一時フォルダを使い、普段の yazipane の位置・デバッグログ・保存したフォルダの組には触れない。yazi 本体のログは通常の保存先を使う。

右クリック、ドラッグ、Windows の確認ダイアログやクリップボードは [実機での確認](MANUAL_TEST.md) の手順で一時ファイルを使って試せる。

`task ui-smoke` はロックされていない Windows デスクトップで実行する。テスト中はウィンドウが前面になり、キー入力とクリップボードを使うため、他の操作を控える。クリップボードは終了時に復元を試みるが、アプリ独自の形式などは復元できない場合がある。テストは一時ファイルを使い、F5 のキャンセルとコピー、F6 の移動、Ctrl+C、Shift+F10 によるメニュー処理の起動と Esc による終了を確認する。ドラッグやマウスの右クリック、Windows の同名ファイル確認ダイアログは対象外。

## アイコン

`icon/yazipane.ico` は `pwsh tools/make-icon.ps1`（`task icon`）で生成する（ターミナルのプロンプトとフォルダ。配色は tokyonight 系）。

- exe のアイコンとして埋め込む（`versioninfo.json` + `goversioninfo` が生成する `resource_windows_*.syso`。`task versioninfo` で作り直す）。
- 起動した WezTerm のウィンドウにも同じアイコンを設定し（`WM_SETICON`）、ウィンドウ単位の AppUserModelID で
  タスクバー上は普段の WezTerm と別のグループにする（ピン留めすると yazipane.exe が起動される）。
- アイコンは読み込んだプロセスが持ち主なので、yazipane.exe は WezTerm が終了するまで裏で待機する。

## 仕組み

- `assets/` 以下を exe に埋め込みリソース（`//go:embed`）として持ち、起動時に `%LOCALAPPDATA%\yazipane\` へ書き出す。
- ソースは `main.go`（引数の振り分け。yazi のプラグインから呼ばれるサブコマンドか、ランチャーか）と `internal/` 以下:
  - `launch/`: ランチャー（`launcher.go` 起動処理、`yaziconfig.go` 設定の合成、`windowicon.go` / `windowplacement.go` ウィンドウのアイコンと位置、`instances.go` `--reuse` 用の記録）
  - `commands/`: プラグインから呼ばれるサブコマンド（右クリックメニュー、クリップボード、ドラッグ、コピー / 移動、ドライブ、フォルダの組、エクスプローラー）
  - `interop/`: Win32 / COM の共通部品（型付き COM 呼び出しの補助 `com.go`、`shellitems.go`、`ownerwindow.go`）
  - `common/`: 補助（ファイル操作、ログ）
- WezTerm を `--config-file` 付きの新しいプロセスとして起動し、2 つの yazi を別々の `--client-id` で起動する。
- WezTerm の設定は、普段の設定（`WEZTERM_CONFIG_FILE`、`~/.config/wezterm/wezterm.lua`、`~/.wezterm.lua` の順に探す）を読み込んだうえで、
  yazipane に必要なもの（タブバー、スクロールバー、終了時の動作、`Ctrl+Tab` / `Ctrl+Shift+Tab` / `Ctrl+Shift+E`）を上書きする。
  yazi の入力欄で記号を入力できない場合があるため、`enable_kitty_keyboard` は無効にする。
  `Ctrl+Shift+Z`（1 画面 / 2 画面）などは WezTerm の既定のキーをそのまま使う。フォントや配色は普段のものが使われる。
  - 注意: 普段の設定で `wezterm.on('gui-startup', ...)` などのイベント処理を書いていると、yazipane の処理と一緒に動く
    （起動時にウィンドウを開く処理があると、yazipane のウィンドウとは別にもう 1 つ開く）。
    また、普段の設定を読み込む分だけ起動が 1〜2 秒遅くなる。
- yazi の設定は、起動のたびに普段の設定（`YAZI_CONFIG_HOME`、未設定なら `%APPDATA%\yazi\config`）を土台にして
  `%LOCALAPPDATA%\yazipane\yazi` に組み立て直し、`YAZI_CONFIG_HOME` でそちらを使わせる。普段の設定ファイル自体は変更しない。
  個々のファイルは一時ファイルから置き換える。生成中にエラーが起きた場合、それまでに更新されたファイルは残る。
  - `plugins/` `flavors/` `vfs.toml` `package.toml`: そのままコピー（プラグインには yazipane 用のものを追加）
    ディレクトリへのシンボリックリンクはリンク先の内容をコピーし、循環するリンクはエラーにする。
  - `init.lua`: yazipane の初期化の後ろに普段の `init.lua` を連結
  - `yazi.toml` `keymap.toml` `theme.toml`: `assets/yazi/` の内容を TOML として重ねる。キー一覧は狭いペインでも読みやすいよう 1 列にする。
    （テーブルは再帰マージ、`prepend_*` は先頭に連結、`append_*` は末尾に連結、それ以外は上書き）
  - WezTerm (Windows) は起動時にレジストリのユーザー環境変数で自身の環境を上書きするため、
    ランチャーからは `YAZIPANE_CONFIG_HOME` という別名で渡し、`wezterm.lua` で詰め替えている。
- 2 つの yazi はプラグイン `yazipane.yazi` が DDS（`ps.pub_to` / `ps.sub_remote`）で互いのカレントディレクトリを通知し合う。
  候補一覧は `yazipane-picker.yazi`、フォルダの組の操作は `yazipane-pairs.yazi`、比較一覧は `yazipane-report.yazi` に分ける。
  反対ペインへのコピー/移動は、相手のディレクトリを問い合わせてから `yazipane.exe --transfer` が
  Windows のファイル操作（`IFileOperation`、go-win32api の型付き API）で行う。相手から応答がなければ操作を中止する。`Ctrl+V` の貼り付け（`--paste`）も同じ。
  問い合わせごとの識別子で応答を照合し、以前の通知を転送先に使わない。
  項目ごとの結果を受け取り、「2 件をコピーしました（1 件はスキップ）」のように通知する。
  スキップ・失敗・未処理の項目は一覧で確認でき、F5 / F6 では `S` で現在表示中の失敗・未処理の項目を選び直せる。
  途中で失敗した場合は完了件数と失敗・未処理の件数を通知し、選択を残す。比較で情報を取得できなかった項目やリンク先の無いリンクはコピー候補にしない。
  - 260 文字を超えるパスを含むフォルダは、エクスプローラーと同じく途中で中止になる。

## ライセンス

[MIT License](LICENSE)。yazipane.exe に組み込まれているソフトウェアのライセンスは [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) を参照。
