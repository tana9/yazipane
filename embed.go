package main

import "embed"

// assetsFS は WezTerm / yazi の設定とプラグイン（assets/ 以下）を exe に埋め込む。
//
//go:embed assets
var assetsFS embed.FS
