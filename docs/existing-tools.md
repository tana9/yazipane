# 既存ツールの調査

確認日: 2026-11-30。実行結果はこの Windows 環境でのもの。

## 長いパス

Windows 標準の [Robocopy](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/robocopy) は既定で長いパスを扱える。`/256` はその対応を無効にするオプション。一時フォルダに長さ 425 文字のファイルパスを作り、`robocopy <コピー元フォルダ> <コピー先フォルダ> /E /R:0 /W:0` でコピーしたところ、終了コード 1 でコピー先の内容が一致した。終了コード 1 は成功を示す。

この確認は通常のローカルファイル 1 件に限る。競合、アクセス拒否、リンク、ネットワーク、移動や中断は未確認。Robocopy はフォルダ単位のツールで、Windows の競合ダイアログや元に戻す操作を提供する IFileOperation の代替としては同じ挙動にならない。特に `/MIR` はコピー先の余分な項目を削除するため、通常のコピーの代替に使わない。自動フォールバックは導入しない。

一時ファイルは `%TEMP%\yazipane-longpath-2a168c141b7a466fb29b876063604b9f` に残してある。

## 再帰・内容比較

[WinMerge](https://manual.winmerge.org/en/Command_line.html) は左右のフォルダを引数に渡せ、`/r` で再帰比較、`/m Full` で内容比較できる。調査環境の PATH に `winmergeu.exe` がある。

一時フォルダのサブフォルダ内に内容の異なる同名ファイルを置き、設定を `/inifile` で一時ファイルに分離して `/noninteractive /enableexitcode /r /m Full /or <レポート> <左> <右>` を実行した。終了コードは 1、レポートにはサブフォルダが異なると出た。生成されたレポートにファイル名自体は出なかったため、個々の差分を yazipane に取り込めるとは判断しない。

進捗・中止・エラーの UI、ネットワークドライブでの性能、比較画面の操作は未確認。2026-11-30 に `Get-SmbMapping` で接続済みの SMB マッピングを確認したところ、対象はなかった。ユーザーの WinMerge 設定や履歴を変更せずに両ペインのパスを渡す方法と、結果をどこまで連携するかを検討する。比較機能を自前で重複実装しない。

一時ファイルは `%TEMP%\yazipane-compare-c92a0525a5dd47bf93759725b936dacb` に残してある。
