# 片側のフォルダ移動とブックマークの調査

確認日: 2026-11-30。yazi 26.9.1 と WezTerm の 2 ペイン構成を対象とする。

- yazi 既定の `H` / `L` は前 / 次のフォルダへ移動する。Windows 上の yazipane のスモークテストで、左ペインだけが移動し右ペインが変わらないことを確認した。
- yazi 既定の `z` / `Z` はそれぞれ fzf / zoxide を使う。両実行ファイルが調査環境の PATH にあることは確認済み。対話的な選択と 2 ペインでの動作は未確認。
- [dedukun/bookmarks.yazi](https://github.com/dedukun/bookmarks.yazi) は永続化に yazi の DDS 状態を使う。README によれば Windows では普段の yazi と共有する状態ファイルに保存され、他のプラグインのデータも含まれうる。
- [h-hg/yamb.yazi](https://github.com/h-hg/yamb.yazi) の README の Windows 向け設定例は `%APPDATA%\yazi\config\bookmark` を指定する。yazipane は普段の設定に書き込まないため、この設定例をそのまま組み込まない。

2026-11-30 に [yamb の main.lua](https://github.com/h-hg/yamb.yazi/blob/971b85862a1a2c5b8133da88b0dd4569adff296e/main.lua) を確認した。`setup` は保存ファイルを各 yazi プロセスのメモリに読み込み、以後の保存・削除ではそのメモリ上の全件を `io.open(..., "w")` で書き直す。固定コミット `971b85862a1a2c5b8133da88b0dd4569adff296e` と一時ファイル、2 つの模擬状態を使い、片側の保存後にもう片側で別の項目を保存すると先の項目が消えることを再現した。これは Lua の偽物の yazi API による検証であり、実際の 2 ペインの画面での検証ではない。起動時にもファイルを書き直すため、同じ保存先を指定しただけでは安全な分離にならない。

検証用の一時ファイルは `%TEMP%\yazipane-yamb-cb3458a8bb2c4979a7760f6012b2a306` に残してある。

上記プラグインは未導入・未実機検証。導入する場合は、利用するバージョンの保存先・依存関係・ライセンスと、既存の yazi 状態への影響を確認し、テスト用の状態を分離して 2 ペインで検証する。普段の設定を書き換える導入方法は採用しない。
