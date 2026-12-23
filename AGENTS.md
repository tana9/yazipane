# AGENTS.md

yazipane のコードを変更するエージェント向けの注意点。プロジェクトの目的・使い方・仕組みは README.md を参照（ここには README に無い制約だけを書く）。
今後の改善候補は TODO.md にある（git の管理外。無い環境もあり、ワークツリーからは元のチェックアウトのものを見る）。調査済みの実装方針は `docs/` に置く（実装したら内容が仕組みの説明として
ここや README に移っていないか確かめ、古いままなら消す）。

## ビルド・テスト

- 起動中の yazipane は WezTerm の終了まで exe をロックしているので、`task build` / `go build -o bin/yazipane.exe .` は失敗することがある。
  - 動作確認込みなら `task restart`（終了 → ビルド → 起動）。
  - ビルドが通るかだけ確かめるなら、別の出力先へ: `go build -o <一時フォルダ>/yazipane.exe .`。
- 単体テストは `task test`（`tools/test.ps1`。Go の `testing` と、プラグインの Lua テストを実行する）。
- Go のテストは対象のソースファイルと同じパッケージに `<ファイル名>_test.go` を置く（`internal/commands/fileops.go` → `internal/commands/fileops_test.go`）。
  - 環境変数・PATH・ホームフォルダを読む処理は、それらを引数で受け取る形（`FindExe(name, path string)` など）を作ってテストする。
  - 一時フォルダは `t.TempDir()`、シェルの COM（IFileOperation など）は `internal/testutil.StaRun` で STA 相当のゴルーチンから使う。
  - クリップボードや環境変数など、プロセス全体で共有されるものはテストで書き換えない（`go test` も並列に動く）。
    環境変数を読む処理は、`buildEnvironment(base, ...)` のように元の値を引数で受け取る形にする。
  - `internal/commands` のテストでは、サブコマンドが stderr に書くエラーを `TestMain`（`folderpairs_test.go`）で捨てている。
    エラーの文言を確かめるときは `errOut` を差し替える。
  - テストしたい非公開の関数は、テストファイルを対象と同じパッケージに置けば直接呼べる（Go の標準の仕組み。`InternalsVisibleTo` 相当の設定は不要）。
  - カバレッジは `task coverage`（単体テストだけ）と `task coverage-all`（スモークテストも。`tools/coverage.ps1 -Smoke`）。
    スモークテストは `-cover` 付きでビルドした exe を `GOCOVERDIR` 付きで実行して測る。`GOCOVERDIR` は子プロセス
    （yazi から呼ばれた yazipane.exe 自身の再帰呼び出しなど）にも引き継がれるため、WezTerm → yazi → yazipane.exe と
    起動されたものも合算できる。右クリックメニューやドラッグなど、どちらでも動かないものは対象外。
- `wezterm.lua` は `lua/wezterm_test.lua` で、WezTerm の API を偽物に差し替えてイベント（gui-startup / update-status など）やキーの処理を確かめる。
- Lua のテストの枠組み（`test` / `eq` / `finish`）は `lua/testing.lua`。
- `main.lua` は `lua/plugin_test.lua` で、yazi の API を偽物に差し替えて操作ごとの動き（呼ぶサブコマンド・emit・通知）を確かめる。操作を足したり変えたりしたらテストも足す。
  - キーを足したら、HELP と keymap.toml がそろっているかのテストのため、テスト内の `names` にもキーの表記を足す。
- `yazipane-text.yazi`（UTF-8 以外のテキストのプレビュー）は `lua/text_test.lua` で確かめる。
- yazi 本体での表示・動作と、`init.lua` / `wezterm.lua` は単体テストできない。変更したら `task smoke` で確かめる。
- Lua や Go を変更したら `task lint` も通す。
  - Lua は lua-language-server で、yazi / WezTerm の型定義（`tools/lua-check.ps1` でコミットを固定して `.cache/` に取得）を使い、未定義の変数や存在しない API を調べる。
  - yazi の型定義に無い UI の部品（`Status`、`Current` など）は、スクリプトの `$yaziGlobals` に足す。
  - Go の書式は `gofmt` が強制する（ゆらぎの余地が無いので提案レベルの確認は不要）。`go vet -unsafeptr=false ./...` も通す
    （`-unsafeptr=false` の理由は次節）。
  - 名前の付け方は Go の標準（export する識別子は `PascalCase`、しないものは `camelCase`）。`s_` / `_` のような接頭辞は使わない。
    Win32 の識別子（GUID など）も変数名はそのまま Go の命名規則に合わせる。
  - パッケージはフォルダごと（`internal/commands` / `common` / `interop` / `launch`）。
  - smoke は WezTerm のウィンドウを実際に開く。実行前のユーザー確認は不要。
  - 右クリックメニュー・ドラッグ・キー操作そのものは smoke の対象外。変更したらユーザーに手動確認を頼む。
  - 手動確認を頼む前に、自分で `task restart` して変更後の版を起動しておく（ユーザーに再起動を任せない）。
- exe のサブコマンド（`--transfer` など）は、`go build -o <一時フォルダ>/yazipane.exe .` でビルドした exe を一時フォルダの小さなファイルに対して直接呼んで確かめられる。

## Win32 / COM 相互運用の制約

- リフレクションに頼るコードは書かない（Go では元々一般的ではないが、将来の依存先選びでも避ける）。
- TOML は `go-toml/v2` 経由で読み書きし、`map[string]any` / `[]any` の汎用構造として操作する（`internal/launch/yaziconfig.go`）。
- COM の Windows 標準インターフェースは `github.com/zzl/go-win32api/v2/win32` の型・メソッドを使う。
  独自の `IFileOperationProgressSink` は同ライブラリの vtable 型を使って実装する（`internal/commands/sink.go`）。
  COM の初期化・スレッド・参照・コールバックの寿命は呼び出し側で管理する。
  ライブラリは 64-bit のみを公式のサポート・テスト対象としている。386 や ARM 系を変更するときは対象環境でも検証する。
- P/Invoke は `golang.org/x/sys/windows` の関数、無ければ `windows.NewLazySystemDLL` + `LazyProc.Call`。
  複数のファイルで使う Win32 API・構造体（`POINT` / `RECT` など）は `internal/interop/native.go` に置き、ファイル固有のものだけ各ファイルに置く。
- ダイアログやメニューの持ち主になる見えないウィンドウは `interop.CreateOwnerWindow`（前面化・中央寄せも `interop` 側）を使う。
- 起動速度（約 0.15 秒）が重要。右クリックのたびに exe が起動されるため、起動時に重い処理を足さない。
- `go vet` の `unsafeptr` 警告は、vtable やポインタ引数を `uintptr` に変換して syscall 経由で渡すコード全般で必ず出るため、
  `task lint` / CI では `-unsafeptr=false` で無効にしている。ネイティブのメモリと Go が管理するメモリを区別し、
  新しく同種のコードを書くときはそれぞれの参照とメモリの寿命を確認する（構造体内の Go ポインタもポインタ型で保持する）。
  `uintptr` は参照を保持しないため、Go のメモリを指す引数はライブラリの型付きメソッドを使うか、
  `syscall.SyscallN` の引数式で直接変換する。`runtime.KeepAlive` だけではスタック移動の対策にならない。

## 方針: yazi / WezTerm でできることはそちらに任せる

- 機能を足す前に、yazi（既定のキー・コマンド・opener・組み込みのプラグイン）と WezTerm（既定のキー・アクション・設定項目）で
  できないかを確かめる（`wezterm -n show-keys` で WezTerm の既定のキー、yazi の既定の設定は yazi リポジトリの
  `yazi-config/preset/*.toml`）。できるなら、yazipane はキーを割り当てるか呼び出すだけにする。
  - 例: Enter で開く（yazi の opener）、y / p の共有（yazi の session プラグイン）、Alt+E（yazi の shell で reveal と同じコマンド）、
    Ctrl+Shift+Z の 1 画面（WezTerm の TogglePaneZoomState）、幅の調整（WezTerm 既定の Ctrl+Shift+Alt+矢印）。
- 自前で作るのは、どちらにも無いもの（Windows のシェルとの連携、2 つのペインの連携、ウィンドウのアイコンなど）だけ。
- 例外: F5 / F6 は yazi の yank / paste を使わず IFileOperation で行う（yank の内容を消さないため。yazi にはヤンクを元に戻す API が無い）。
- yazi / WezTerm に任せた結果、yazipane の状態（1 画面 / 2 画面など）と食い違う場合は、キーを横取りせず、変化を見つけて合わせる（`wezterm.lua` の定期的な確認）。

## 守ること

- ユーザーの普段の yazi / WezTerm 設定には書き込まない。生成先は `%LOCALAPPDATA%\yazipane` 以下だけ。
- `assets/` は exe にそのまま埋め込まれる（`//go:embed`）。改行は LF（`.gitattributes`）。
- `--context-menu` / `--clipboard` / `--drag` / `--transfer` / `--paste` / `--drives` / `--shares` / `--network` / `--free` / `--restart` / `--decode` は yazi のプラグインから呼ばれ、
  標準出力（UTF-8）で結果を返す（`main.go` の `pluginCommands` に一覧があり、実装は `internal/commands/`）。
  新しいサブコマンドは `pluginCommands` に 1 行足す。出力の形式や終了コードを変えるときは `main.lua` 側も合わせる。
  エラーは stderr にメッセージだけを書き、終了コードで知らせる。
  選択したパスを渡すものは `main.lua` の `run_exe_with_paths` で呼ぶ。多いとコマンドラインの上限を超えるので、最後の引数を
  `--paths-from-stdin` にして標準入力で渡す（`internal/commands/stdinpaths.go`）。
  結果は出せたが知らせたいこと（`--pairs list` で読めない組を除いた件数など）は、終了コード 0 のまま stderr に書き、`main.lua` 側で警告として通知する。
- ファイルのコピー / 移動（F5 / F6 / Ctrl+V）は yazi の yank / paste ではなく `internal/commands/fileops.go`（IFileOperation）で行う。
  ユーザーの yank の内容に触れないため。
  - 件数は進み具合の通知（`IFileOperationProgressSink`。`internal/commands/sink.go` で vtable を自前で組み立てている）で、
    渡した項目ごとに「できた / スキップ / 失敗」を数える。
  - IFileOperation は STA のスレッドでしか動かない。テスト（`fileops_test.go`）は `testutil.StaRun` で専用のゴルーチンを作り、
    ダイアログを出さないフラグ（`FOFSilent` など）を付けて実行する。
- 新しいキーを足したら、`keymap.toml`、README のショートカット表、`main.lua` の `HELP`（Alt+H の一覧）の 3 か所を更新する。
- ログは `--debug` のときだけ（`internal/common.Write`）。ログの失敗でアプリ本体の操作を失敗させない。

## はまりどころ

- WezTerm (Windows) は起動時にレジストリのユーザー環境変数で自身の環境を上書きする。WezTerm 経由で yazi に渡す環境変数は
  `YAZIPANE_*` の別名で渡し、`wezterm.lua` の `pane_env` で詰め替える（新しい変数を足すときは `internal/launch/launcher.go` の
  `buildEnvironment` と `pane_env` の両方に足す）。
- `wezterm.lua` の定期的な確認（1 画面 / 2 画面の検知、エディタを開いている間の自動 1 画面）について:
  - タブバーを隠しているので `update-status` は定期的には呼ばれない。`update-status` の中から `wezterm.time.call_after` のタイマーを始めて回している（`gui-startup` の中で始めたタイマーは動かなかった）。
  - 設定の Lua が作り直されるとタイマーも止まる。`automatically_reload_config = false` は、同じフォルダの `last-*.txt` などが cd のたびに書き換わって再読み込みが何度も起き、タイマーが止まるのを防ぐため。外さない。
  - 状態は `wezterm.GLOBAL` に置き、中身を書き換えずに毎回新しい表を入れ直す。
  - Windows の WezTerm は終了したプロセスを前面として報告し続けることがあるので、`wezterm.procinfo.get_info_for_pid` で生きているかも確かめる。yazi が裏で起動するもの（`file.exe`、`git.exe`、検索の `fd.exe` / `rg.exe`、プレビューの `7z.exe` / `ffmpeg.exe` など）は `BACKGROUND` に入れて数えない。
  - エディタの開閉は、前面のプロセスではなく yazi の画面の状態で先に見つける。前面のプロセスは古いことがある上、
    `get_foreground_process_info` に数百ミリ秒かかることがあり、待つとエディタが半分の幅で描画されてから広がって見える。
    開くとき: yazi が代替画面を抜ける（タイトルも変わるので `update-status` がすぐ来る。終了でも抜けるので `YIELD_DELAY` 後に確かめ直す）。
    閉じるとき: `init.lua` の `Root:redraw` が画面の幅の変化を `yazipane_width` で知らせる（画面を譲っている間は描画されない）。
    この 2 つの経路（`watch_yield` / `on_return`）では `foreground` を呼ばない。前面のプロセスの確認は、取りこぼしたときの備え。
  - 自動 1 画面は yazi に伝えない（`layout-single` を送ると、閉じた直後に 3 列表示が一瞬見える）。
  - `--debug` のときは `wezterm.log`（`task log` で見られる）に前面のプロセスの変化を書く。
- `Tab` のペイン移動は WezTerm のキーにしない（エディタや入力欄の Tab を奪うため）。yazi の一覧のキーで受け、
  `main.lua` の `switch_pane` が `yazipane_switch` で知らせ、`wezterm.lua` の `user-var-changed` が移動する。
- `F3` も同じく yazi のキーで受け、`yazipane_preview` で知らせて `wezterm.lua` の `on_preview` がペインを最大化する。以前は WezTerm のキーにして
  前面のプロセスで yazi かを見分けていたが、エディタを閉じた後も終了した `cmd.exe` が前面と報告され続けることがあり、
  F3 が yazi だけに届いて 1 画面のまま残った。キーの振り分けに前面のプロセスを使わない。
- `Alt+T` のシェルを開いている間は、前面のプロセスが yazi のまま報告され続けることがある（実機で確認）。その中で nvim や yazi が代替画面に入ると
  yazi に戻ったように見えるので、取りこぼしの備え（`auto_zoom`）で 2 画面に戻す前に、ペインの yazi の子プロセスを調べ直す（`has_children`）。
  `get_foreground_process_info` の `children` は古いことがあるので、`wezterm.procinfo.get_info_for_pid` で取り直す。
- ペインの中（エディタやシェル）で起動した yazi は `YAZIPANE_*` と `YAZI_CONFIG_HOME` を引き継ぐ。そのままだとペインの yazi に成り代わり、
  `q` で反対ペインを終了させ、返事を待つ 3 秒は固まって見える。`Alt+T` では設定の場所を普段のものに戻し、それ以外は `main.lua` の
  `NESTED`（`YAZI_ID` を引き継いでいるか。ペインの yazi には `pane_env` が空で渡す）で見分けて連携を止める。
- yazi（Windows）はプラグインの `Command` で起動したものをジョブに入れ、終わると子孫もすべて終了させる。起動したまま残したいもの
  （`Alt+N` / `Alt+R` の新しいウィンドウ）は、`internal/commands/newwindow.go` のように yazi を親にして起動する。
- `Alt+T` のターミナル（`main.lua` の `terminal`）も同じ理由で `Command` を使わず、yazi の `shell --block` に任せる（シェルから開いたアプリまで閉じないため）。
  `shell` は終わったことを知らせないので、最後に作られるファイルを待つ。コマンド行の `%` は yazi が置き換えるので使わない。
- プラグインから反対ペインへの送信は `main.lua` の `pub()` を使う（相手が未接続・終了済みでもエラーにしない）。`ps.pub_to` を直接呼ばない。
- yazi 同士の通信（DDS）は、起動中の yazi のどれか 1 つが中継する（普段使いの yazi も含む）。中継役が終了すると、残りがつなぎ直すまでの
  1 秒前後は `pub()` が黙って捨てられる。届かないと困るもの（`yazipane-quit`）は、返事を求めて送り直す（`main.lua` の `quit_both`）。
- `init.lua` は yazi の内部フィールド（`Current` の `_area` / `_folder.window`）に依存している。読めない場合は yazi の既定の動作に戻す作りを保つ。
- Shell の UI オブジェクト（右クリックメニュー / IDataObject）は 1 つのフォルダの中身にしか作れない（`interop.ParseShellItems`）。
- yazi のテーマ `th` の各部（`th.which`、`th.pick` など）は Lua の table ではなく userdata のことがある。`type(...) == "table"` で判定せず、
  `pcall` で項目を読み、読めなければ色なし（`ui.Style()`）にする（例: `yazipane-picker` の `theme()`）。
- 描画（`ya.sync` の中や部品の `redraw`）で別のプラグインを `require` しない。yazi では失敗し、`yazipane-report` が一覧を出せずに
  代わりの確認の画面になった（偽物の yazi を使うテストでは通ってしまう）。共通にしたい描画の関数は、各プラグインに同じものを置く。
- テキストのプレビューの割り当て（`text/*` → `yazipane-text`）は `assets/yazi/yazi.toml` ではなく `yaziconfig.go` の `addTextPreviewers` で足す。`prepend_*` の重ね方では
  yazipane 側が先頭に来て、普段の設定の `*.md` などのプレビューを隠してしまうため。`code` は元のファイルを直接読むので、変換後の一時ファイルを渡す方法は使えない（別ファイルの結果として捨てられる）。
- 独自の一覧などの画面は、自前の色を決めずにテーマの対応する項目（選択の一覧なら `[pick]`、キー候補なら `[which]`）を使う。
- `Shift+F10` の右クリックメニューをカーソル位置のファイルの上に出す仕組み:
  - `wezterm.lua` が定期的な確認（`check`）のたびに、各ペインの画面上の位置（セルの大きさ・左上の余白込み）を
    `%YAZIPANE_STATE_DIR%\pane-<yazi のクライアント ID>.txt` に書き出す（変わったときだけ。ウィンドウごとに分離し終了時に消す）。`internal/commands/shellmenu.go` の
    `screenPointForCell` はこれを読むだけで、`wezterm cli` 等のプロセスは起動しない
    （メニューのたびにプロセスが増える上、ソケットに繋がらないと `wezterm-mux-server` を裏で起動してしまうことがあり、調査の上でやめた）。
  - ファイルが無い・壊れている・col/row がペインの大きさに合わない（ウィンドウのリサイズ直後等）ときは `ok=false` を返し、
    呼び出し側（`ContextMenu`）はマウスの現在位置（今までどおりの動き）にフォールバックする。
  - セル位置は `init.lua` が覚える `self._area.x` / `self._area.y` と、`cx.active.current.cursor` / `.offset`
    （これは常に最新）を組み合わせて求めている（`yazipane.yazi/main.lua` の `get_hover_cell`）。
    `self._area` はクリックのたびに加え、`Current:redraw` をフックして描画のたびにも覚え直す
    （キーボードだけの操作でクリックが一度も無くても最新になるようにするため。`Current:redraw` が無い版では
    クリック時のキャッシュのみにフォールバックする）。

## コーディング方針

- コメント、ユーザー向けのメッセージ、README は日本語。
- テストは Go 標準の `testing`、関数名は日本語（例: `TestFiles_内容が同じなら書き換えない`）。
- エラーは想定する種類だけを扱う。ユーザーにそのまま見せるエラーは `common.UserFacingError`（`common.Errorf` で作る）。
- 挙動を変えたら README の該当箇所（ショートカット表、仕組み）も更新する。
