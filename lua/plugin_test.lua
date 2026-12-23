-- yazipane.yazi/main.lua のテスト。
-- yazi の API（ya / ps / cx / Command など）を偽物に差し替えて main.lua を読み込み、
-- entry に操作名を渡したときに「どの yazipane.exe のサブコマンドを呼ぶか」「何を emit / 通知するか」を確かめる。
-- yazi 本体での表示や動作の確認ではない（そちらは task smoke と手作業）。
--
--   lua Yazipane.Tests/lua/plugin_test.lua <main.lua のパス>
--   （task test から tools/test.ps1 経由で実行される）

local PLUGIN = assert(arg[1], "main.lua のパスを指定してください")
local T = dofile((arg[0]:match("^(.*)[/\\]") or ".") .. "/testing.lua")("Lua（プラグイン）")
local test, eq = T.test, T.eq

-- ---- 偽の yazi ----

--- main.lua を新しく読み込み、偽の yazi を用意する。
--- opts.env: 環境変数 / opts.output: yazipane.exe の結果 { code, stdout, stderr }（関数なら引数ごとに返す）
--- opts.cwd / opts.hovered / opts.files / opts.peer_files: yazi の状態
local function load(opts)
	opts = opts or {}
	local ctx = { notes = {}, emits = {}, commands = {}, state = {}, subs = {}, remote = {}, pubs = {} }
	local env = opts.env or {}

	ya = {
		sync = function(f) return function(...) return f(ctx.state, ...) end end,
		notify = function(t) ctx.notes[#ctx.notes + 1] = t.level .. ":" .. t.content end,
		emit = function(name, args) ctx.emits[#ctx.emits + 1] = { name = name, args = args } end,
		sleep = function()
			if opts.on_sleep then opts.on_sleep(ctx) end
			if ctx.remote["yazipane-quit-accepted"] and #ctx.pubs > 0 and ctx.pubs[#ctx.pubs].kind == "yazipane-quit"
				and not opts.no_peer_response then
				ctx.remote["yazipane-quit-accepted"](true)
			end
			if ctx.state.peer_cwd and ctx.remote["yazipane-response"] and not opts.no_peer_response then
				ctx.remote["yazipane-response"]({ id = ctx.state.peer_request, cwd = ctx.state.peer_cwd })
			end
		end,
		confirm = function(args) ctx.last_confirm = args return opts.confirm ~= false end,
		input = function() return opts.input, opts.input and 1 or 2 end,
		which = function(args)
			ctx.which = args
			if type(opts.which) == "table" then return table.remove(opts.which, 1) end
			return opts.which
		end,
	}
	ps = {
		pub_to = function(peer, kind, value)
			ctx.pubs[#ctx.pubs + 1] = { peer = peer, kind = kind, value = value }
			if opts.send then opts.send(ctx, peer, kind, value) end
		end,
		sub = function(kind, f) ctx.subs[kind] = f end,
		sub_remote = function(kind, f) ctx.remote[kind] = f end,
	}
	ui = {
		render = function() end,
		Style = function() return {} end,
		Line = function(s) return s end,
		Text = function(s) return { value = s, wrap = function(self) return self end } end,
		Wrap = { YES = 1 },
	}
	Status = { RIGHT = 1, children_add = function() end }
	Modal = opts.modal and {
		children_add = function(_, component) ctx.modal = component return 1 end,
		children_remove = function(_, id) ctx.removed_modal = id end,
	} or nil
	rt = { mgr = { ratio = { 0, 3, 2 } } }
	cx = {
		active = {
			current = {
				cwd = opts.cwd or "C:\\work", hovered = opts.hovered, files = opts.files or {},
				cursor = opts.cursor, offset = opts.offset,
			},
			selected = opts.selected or {},
			mode = { is_normal = not opts.visual },
		},
	}
	local url_meta = {}
	url_meta.__tostring = function(u) return u.path end
	url_meta.__index = {
		join = function(u, child)
			return setmetatable({ path = u.path:gsub("[\\/]+$", "") .. "\\" .. child }, url_meta)
		end,
	}
	Url = function(s) return setmetatable({ path = s }, url_meta) end
	local peer_cwd = opts.peer_cwd or "C:\\peer"
	local function find_cha(files, name)
		for _, f in ipairs(files or {}) do
			if f.name:lower() == name:lower() then return f.cha end
		end
		return nil, { kind = "NotFound" }
	end
	fs = {
		read_dir = function(path, options)
			assert(options.resolve == true, "比較には日時とサイズの取得が必要")
			if tostring(path) == (opts.cwd or "C:\\work") then return opts.files or {} end
			return opts.peer_files or {}
		end,
		cha = function(path, follow)
			local p = tostring(path)
			if opts.cha then return opts.cha(p, follow) end
			if p == (opts.cwd or "C:\\work") or p == peer_cwd then
				if not opts.missing_folder then return { is_dir = true } end
				return nil
			end
			local parent, name = p:match("^(.*)\\([^\\]+)$")
			if parent == (opts.cwd or "C:\\work") then return find_cha(opts.files, name) end
			if parent == peer_cwd then return find_cha(opts.peer_files, name) end
			if parent and parent:match("^%a:$") and not opts.missing_folder then return { is_dir = true } end
		end,
	}
	Command = setmetatable({ PIPED = 1 }, {
		__call = function()
			local c, args = {}, nil
			function c:arg(a) args = a return self end
			function c:stdout() return self end
			function c:stderr() return self end
			function c:stdin() return self end
			function c:spawn()
				local child = {}
				function child:write_all(s)
					ctx.stdin = s
					if opts.write_error then return false, opts.write_error end
					return true
				end
				function child:start_kill() ctx.killed = true return true end
				function child:wait_with_output() return c:output() end
				return child
			end
			function c:output()
				ctx.commands[#ctx.commands + 1] = table.concat(args, " ")
				local o
				if type(opts.output) == "function" then o = opts.output(args)
				elseif args[1] == "--same-dir" then o = { stdout = "0" }
				else o = opts.output end
				o = o or {}
				if o.error then
					error(o.error)
				end
				return { status = { code = o.code or 0 }, stdout = o.stdout or "", stderr = o.stderr or "" }
			end
			return c
		end,
	})

	local getenv = os.getenv
	os.getenv = function(k) return env[k] end
	package.loaded["yazipane-picker"] = nil
	package.preload["yazipane-picker"] = function()
		local path = PLUGIN:gsub("yazipane%.yazi[/\\]main%.lua$", "yazipane-picker.yazi/main.lua")
		return dofile(path)
	end
	package.loaded["yazipane-pairs"] = nil
	package.preload["yazipane-pairs"] = function()
		local path = PLUGIN:gsub("yazipane%.yazi[/\\]main%.lua$", "yazipane-pairs.yazi/main.lua")
		return dofile(path)
	end
	package.loaded["yazipane-report"] = nil
	package.preload["yazipane-report"] = function()
		return { view = function(lines, options) ctx.report = lines ctx.report_options = options return opts.report_select ~= false, opts.report_group, opts.report_cursor end }
	end
	local M = dofile(PLUGIN)
	M.setup(ctx.state)
	os.getenv = getenv

	ctx.M = M
	local globals = {}
	local names = { "ya", "ps", "cx", "rt", "ui", "Status", "Modal", "fs", "Url", "Command" }
	for _, name in ipairs(names) do globals[name] = _G[name] end
	function ctx.with_context(f)
		local saved = {}
		for _, name in ipairs(names) do saved[name], _G[name] = _G[name], globals[name] end
		local ok, result = pcall(f)
		for _, name in ipairs(names) do _G[name] = saved[name] end
		if not ok then error(result) end
		return result
	end
	function ctx.run(action)
		return ctx.with_context(function() M.entry(ctx.state, { args = { action } }) end)
	end
	function ctx.emitted(name)
		local list = {}
		for _, e in ipairs(ctx.emits) do
			if e.name == name then
				list[#list + 1] = e.args
			end
		end
		return list
	end
	return ctx
end

-- yazipane から起動された状態（exe と反対ペインあり）
local function yazipane(opts)
	opts = opts or {}
	opts.env = opts.env or { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_YA = "ya.exe" }
	local ctx = load(opts)
	ctx.state.peer_cwd = opts.peer_cwd or "C:\\peer"
	return ctx
end

--- yazi の Url の偽物（tostring でパス、parent で親フォルダの Url）
local url_meta = {}
url_meta.__tostring = function(u) return u.path end
url_meta.__index = function(u, k)
	if k == "parent" then
		local parent = u.path:match("^(.*)\\[^\\]+$")
		return parent and setmetatable({ path = parent }, url_meta) or nil
	end
end
local function url(path)
	return setmetatable({ path = path }, url_meta)
end

local function file(name, mtime, is_dir)
	return { name = name, url = url("C:\\work\\" .. name), cha = { is_dir = is_dir or false, mtime = mtime } }
end

--- 選択（cx.active.selected）。パスの一覧から File の一覧を作る
local function selected(...)
	local list = {}
	for _, p in ipairs({ ... }) do
		list[#list + 1] = { url = url(p) }
	end
	return list
end

-- ---- テスト ----

test("Alt+N: 左右どちらからでも同じ順序のフォルダで新しいウィンドウを開く", function()
	local left = yazipane { cwd = "C:\\left folder", peer_cwd = "D:\\right folder" }
	left.run("new-window")
	eq(left.commands[1], "--new-window C:\\left folder D:\\right folder")
	local right = yazipane { cwd = "D:\\right folder", peer_cwd = "C:\\left folder",
		env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "right" } }
	right.run("new-window")
	eq(right.commands[1], "--new-window C:\\left folder D:\\right folder")
end)

test("Alt+N: 反対ペインの応答が無ければ起動しない", function()
	local ctx = yazipane { no_peer_response = true }
	ctx.run("new-window")
	eq(#ctx.commands, 0)
	eq(ctx.notes[1], "error:反対ペインから応答がありません。起動を待って再試行し、続く場合は yazipane を起動し直してください")
end)

test("Alt+N: 起動に失敗したら通知する", function()
	local ctx = yazipane { output = { code = 1, stderr = "起動失敗" } }
	ctx.run("new-window")
	eq(ctx.notes[1], "error:新しいウィンドウを起動できません: 起動失敗")
end)

test("Alt+R: 同じ左右のフォルダで開き直し、新しいウィンドウが出たら両方のペインを閉じる", function()
	local ctx = yazipane { cwd = "D:\\right", peer_cwd = "C:\\left",
		env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "right" } }
	ctx.run("restart")
	eq(ctx.commands[1], "--restart C:\\left D:\\right")
	eq(#ctx.emitted("quit"), 1, "こちらを閉じる")
	local quits = 0
	for _, p in ipairs(ctx.pubs) do if p.kind == "yazipane-quit" then quits = quits + 1 end end
	eq(quits, 1, "反対ペインも閉じる")
end)

test("Alt+R: 開き直せなければ閉じずに通知し、もう一度試せる", function()
	local ctx = yazipane { output = { code = 1, stderr = "開かなかった" } }
	ctx.run("restart")
	eq(#ctx.emitted("quit"), 0, "閉じない")
	eq(ctx.notes[#ctx.notes], "error:開き直せません: 開かなかった")
	ctx.run("restart")
	eq(#ctx.commands, 2, "もう一度試せる")
end)

test("Alt+R: 開き直している間にもう一度押しても 2 つ目は開かない", function()
	local ctx = yazipane()
	ctx.state.restarting = true
	ctx.run("restart")
	eq(#ctx.commands, 0)
end)

test("反対ペインが無いと連携の操作は警告だけ", function()
	local ctx = load { env = { YAZIPANE_EXE = "yazipane.exe" } }
	ctx.run("swap")
	eq(ctx.notes[1], "warn:yazipane から起動された yazi ではありません")
	eq(#ctx.commands, 0, "呼んだコマンドの数")
end)

test("不明な操作はエラーを通知する", function()
	local ctx = yazipane()
	ctx.run("nope")
	eq(ctx.notes[1], "error:不明な操作です: nope")
end)

test("YAZIPANE_EXE が無ければ exe を呼ばずに通知する", function()
	local ctx = load { env = {} }
	ctx.run("drives")
	eq(ctx.notes[1], "error:YAZIPANE_EXE が設定されていません")
	eq(#ctx.commands, 0, "呼んだコマンドの数")
end)

test("F5（確認なし）: 反対ペインへ --transfer copy し、選択を解除する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { stdout = "1 0 0" } }
	ctx.run("copy-now")
	eq(ctx.commands[1], "--same-dir C:\\peer C:\\work")
	eq(ctx.commands[2], "--transfer copy C:\\peer C:\\work\\a.txt")
	eq(#ctx.emitted("escape"), 1, "選択の解除")
	eq(ctx.notes[1], "info:1 件を反対ペインへコピーしました")
end)

test("F6: 選択があれば選択を対象にする", function()
	local ctx = yazipane { hovered = file("a.txt"), selected = selected("C:\\work\\b.txt", "C:\\work\\c.txt"),
		output = { stdout = "2 0 0" } }
	ctx.run("move-now")
	eq(ctx.commands[1], "--same-dir C:\\peer C:\\work")
	eq(ctx.commands[2], "--transfer move C:\\peer C:\\work\\b.txt C:\\work\\c.txt")
	eq(ctx.notes[1], "info:2 件を反対ペインへ移動しました")
end)

--- 引数に収まらない数の選択
local function many_paths()
	local paths = {}
	for i = 1, 400 do paths[i] = string.format("C:\\work\\%03d-%s.txt", i, ("x"):rep(60)) end
	return paths
end

test("F5: 選択が多くて引数に収まらなければ標準入力で渡す", function()
	local paths = many_paths()
	local ctx = yazipane { hovered = file("a.txt"), selected = selected(table.unpack(paths)), output = { stdout = "400 0 0" } }
	ctx.run("copy-now")
	eq(ctx.commands[2], "--transfer copy C:\\peer --paths-from-stdin")
	eq(ctx.stdin, table.concat(paths, "\n") .. "\n\n")
	eq(ctx.notes[1], "info:400 件を反対ペインへコピーしました")
end)

test("F5: 標準入力で渡せなければ止めて通知し、選択を残す", function()
	local ctx = yazipane { hovered = file("a.txt"), selected = selected(table.unpack(many_paths())), write_error = "書けない" }
	ctx.run("copy-now")
	eq(#ctx.commands, 1, "同一フォルダの確認だけ")
	eq(ctx.killed, true)
	eq(ctx.notes[1], "error:反対ペインへコピーできません: 書けない")
	eq(#ctx.emitted("escape"), 0, "選択の解除")
end)

test("F5: 確認で取り消したら何もしない", function()
	local ctx = yazipane { hovered = file("a.txt"), confirm = false }
	ctx.run("copy")
	eq(#ctx.commands, 1, "同一フォルダの確認だけ行う")
end)

test("F5: 確認画面に対象の例と送り先を表示する", function()
	local ctx = yazipane { files = { file("a.txt", 1) }, hovered = file("a.txt"),
		selected = selected("C:\\work\\a.txt", "C:\\other\\b.txt"), confirm = false }
	ctx.run("copy")
	local body = ctx.last_confirm.body.value
	assert(body:find("対象: 2 件（一覧に表示中 1 件、その他 1 件）", 1, true))
	assert(body:find("C:\\work\\a.txt", 1, true))
	assert(body:find("C:\\other\\b.txt", 1, true))
	assert(body:find("送り先:\nC:\\peer", 1, true))
end)

test("F5: 両方のペインが同じフォルダなら警告だけ", function()
	local ctx = yazipane { hovered = file("a.txt"), peer_cwd = "C:\\work" }
	ctx.run("copy-now")
	eq(ctx.notes[1], "warn:両方のペインが同じディレクトリです")
	eq(#ctx.commands, 0, "呼んだコマンドの数")
end)

test("F5: 大文字小文字が違う同じフォルダも止める", function()
	local ctx = yazipane { hovered = file("a.txt"), peer_cwd = "c:\\WORK\\",
		output = function(args) return args[1] == "--same-dir" and { stdout = "1" } or {} end }
	ctx.run("copy-now")
	eq(ctx.notes[1], "warn:両方のペインが同じディレクトリです")
	eq(#ctx.commands, 1, "ファイル操作は呼ばない")
end)

test("F5: 途中で取り消されたら（終了コード 4）中止を通知する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { code = 4, stdout = "0 0 0" } }
	ctx.run("copy-now")
	eq(ctx.notes[1], "warn:反対ペインへコピーを中止しました（0 件は完了）")
	eq(#ctx.emitted("escape"), 0, "選択の解除")
end)

test("F5: 途中で失敗したら件数を通知し選択を残す", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { code = 6, stdout = "1 0 2" } }
	ctx.run("copy-now")
	eq(ctx.notes[1], "error:反対ペインへコピーは途中で失敗しました（1 件は完了）（2 件は失敗）")
	eq(#ctx.emitted("escape"), 0)
end)

test("F5: 失敗した表示中の項目だけを再選択する", function()
	local ctx = yazipane { files = { file("a.txt", 1) }, hovered = file("a.txt"),
		output = { code = 6, stdout = "1 0 2\nerror 433a5c776f726b5c612e747874\npending 433a5c6f746865725c622e747874" } }
	ctx.run("copy-now")
	assert(table.concat(ctx.report, "\n"):find("失敗  C:\\work\\a.txt", 1, true))
	eq(#ctx.emitted("toggle"), 1)
	eq(ctx.emitted("reveal")[1][1], "C:\\work\\a.txt")
end)

test("Ctrl+V: 失敗項目を表示するが選択しない", function()
	local ctx = yazipane { output = { code = 6, stdout = "move 1 0 1\nerror 433a5c6f746865725c612e747874" } }
	ctx.run("paste")
	assert(table.concat(ctx.report, "\n"):find("失敗  C:\\other\\a.txt", 1, true))
	eq(#ctx.emitted("toggle"), 0)
end)

test("F5: スキップ・失敗した件数も通知する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { stdout = "2 1 0" } }
	ctx.run("copy-now")
	eq(ctx.notes[1], "info:2 件を反対ペインへコピーしました（1 件はスキップ）")

	ctx = yazipane { hovered = file("a.txt"), output = { stdout = "1 0 1" } }
	ctx.run("copy-now")
	eq(ctx.notes[1], "warn:1 件を反対ペインへコピーしました（1 件は失敗）")

	ctx = yazipane { hovered = file("a.txt"), output = { stdout = "0 2 0" } }
	ctx.run("copy-now")
	eq(ctx.notes[1], "warn:反対ペインへコピーしたものはありません（2 件はスキップ）")
end)

test("Ctrl+V: 切り取ったものを貼り付けたら移動として通知する", function()
	local ctx = yazipane { output = { stdout = "move 2 0 0" } }
	ctx.run("paste")
	eq(ctx.commands[1], "--paste C:\\work")
	eq(ctx.notes[1], "info:2 件を移動しました")
end)

test("Ctrl+V: クリップボードにファイルが無ければ（終了コード 5）警告する", function()
	local ctx = yazipane { output = { code = 5, stderr = "クリップボードにファイルがありません" } }
	ctx.run("paste")
	eq(ctx.notes[1], "warn:クリップボードにファイルがありません")
end)

test("Alt+D: 選んだドライブへ cd する", function()
	local ctx = yazipane { which = 2, output = { stdout = "C:\\\tシステム\nD:\\\tデータ" } }
	ctx.run("drives")
	eq(ctx.commands[1], "--drives")
	eq(ctx.emitted("cd")[1][1], "D:\\", "移動先")
end)

test("Alt+D: 独自の一覧を使い、選択後に片付ける", function()
	local ctx = yazipane { modal = true, which = 1, output = { stdout = "C:\\\t空き 10 GB" } }
	ctx.run("drives")
	eq(ctx.which.silent, true, "既定の一覧は表示しない")
	eq(ctx.which.cands[1].on, "c", "選択キー")
	eq(ctx.modal.title, "ドライブ", "見出し")
	eq(ctx.removed_modal, 1, "一覧を削除")
	eq(ctx.emitted("cd")[1][1], "C:\\", "移動先")
end)

test("Alt+D: キャンセルしたら一覧を片付け、移動しない", function()
	local ctx = yazipane { modal = true, output = { stdout = "C:\\\t空き 10 GB" } }
	ctx.run("drives")
	eq(ctx.removed_modal, 1, "一覧を削除")
	eq(#ctx.emitted("cd"), 0, "移動しない")
end)

-- 候補は C:、D:、「サーバーを指定…」の 3 つ。その後ろの 4 = 上、5 = 下、6 = Enter
test("Alt+D: 下矢印と Enter で次のドライブを選ぶ", function()
	local ctx = yazipane { modal = true, which = { 5, 6 }, output = { stdout = "C:\\\tシステム\nD:\\\tデータ" } }
	ctx.run("drives")
	eq(ctx.emitted("cd")[1][1], "D:\\", "移動先")
	eq(ctx.removed_modal, 1, "一覧を削除")
end)

test("Alt+D: 上下の端で選択は範囲外へ移動しない", function()
	local top = yazipane { modal = true, which = { 4, 6 }, output = { stdout = "C:\\\tシステム\nD:\\\tデータ" } }
	top.run("drives")
	eq(top.emitted("cd")[1][1], "C:\\", "上の端")
	-- 下の端は「サーバーを指定…」。続くサーバーの一覧（探す… / 名前を入力…）で 2 = 名前を入力
	local bottom = yazipane { modal = true, which = { 5, 5, 5, 5, 6, 2 }, input = "\\\\nas\\photo",
		output = { stdout = "C:\\\tシステム\nD:\\\tデータ" } }
	bottom.run("drives")
	eq(bottom.emitted("cd")[1][1], "\\\\nas\\photo", "下の端（サーバーを指定…）")
end)

test("Alt+D: 共有フォルダの行は数字キーで選び、最後にサーバーの指定を置く", function()
	local ctx = yazipane { which = 2, output = { stdout = "C:\\\tシステム\nZ:\\\tネットワーク  \\\\nas\\z\n\\\\nas\\photo\t接続中" } }
	ctx.run("drives")
	eq(ctx.which.cands[1].on, "c", "ドライブのキー")
	eq(ctx.which.cands[2].on, "z", "ドライブは出力の順")
	eq(ctx.which.cands[3].on, "1", "共有のキー")
	eq(ctx.which.cands[3].desc, "\\\\nas\\photo  接続中", "共有の説明")
	eq(ctx.which.cands[4].on, "\\", "サーバーの指定のキー")
	eq(ctx.which.cands[4].desc, "サーバーを指定…")
	eq(ctx.emitted("cd")[1][1], "Z:\\", "移動先")
	ctx = yazipane { which = 2, output = { stdout = "C:\\\tシステム\n\\\\nas\\photo\t接続中" } }
	ctx.run("drives")
	eq(ctx.emitted("cd")[1][1], "\\\\nas\\photo", "共有へ移動")
	ctx = yazipane { which = 1, output = { stdout = "\\\\" .. string.rep("s\\x\t\n\\\\", 11) .. "s\\x" } }
	ctx.run("drives")
	eq(#ctx.which.cands, 11, "共有は 10 件まで（＋サーバーの指定）")
	eq(ctx.which.cands[11].desc, "サーバーを指定…（ほか 2 件の共有はここから）", "出しきれない件数")
	eq(#ctx.notes, 0, "開くたびに通知しない")
end)

-- 以下、ドライブが C: だけのとき、Alt+D の 2 番目が「サーバーを指定…」。
-- 知っているサーバーが無ければ、サーバーの一覧は 1 =「探す…」、2 =「名前を入力…」
test("Alt+D: サーバー名を入力して、その共有を選んで移動する", function()
	local ctx = yazipane { which = { 2, 2, 2 }, input = " \\\\nas ", output = function(args)
		if args[1] == "--shares" then return { stdout = "\\\\nas\\photo\t写真\n\\\\nas\\work\t" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.commands[2], "--shares \\\\nas", "前後の空白を除いて問い合わせる")
	eq(ctx.which.cands[1].desc, "photo  写真", "共有の名前と説明")
	eq(ctx.which.cands[2].desc, "work", "説明の無い共有")
	eq(ctx.emitted("cd")[1][1], "\\\\nas\\work", "移動先")
end)

test("Alt+D: 知っているサーバーを一覧から選び、探す・入力の項目を最後に置く", function()
	-- Alt+D: C:、Z:、共有 3 つ、6 =「サーバーを指定…」。サーバーの一覧: a = \\FS、b = \\nas
	local ctx = yazipane { which = { 6, 2, 1 }, output = function(args)
		if args[1] == "--shares" then return { stdout = "\\\\nas\\photo\t" } end
		return { stdout = "C:\\\tシステム\nZ:\\\tネットワーク  \\\\FS\\z\n\\\\nas\\photo\t接続中\n\\\\NAS\\work\t最近開いた\n\\\\FS\\b\t最近開いた" }
	end }
	ctx.run("drives")
	eq(ctx.commands[2], "--shares \\\\nas", "選んだサーバーに問い合わせる")
	eq(ctx.emitted("cd")[1][1], "\\\\nas\\photo", "移動先")
	local servers = yazipane { which = { 5 }, output = { stdout = "C:\\\tシステム\nZ:\\\tネットワーク  \\\\FS\\z\n\\\\nas\\photo\t接続中\n\\\\NAS\\work\t最近開いた" } }
	servers.run("drives")
	local descs = {}
	for i, c in ipairs(servers.which.cands) do descs[i] = c.on .. " " .. c.desc end
	eq(table.concat(descs, " | "), "a \\\\FS | b \\\\nas | / ネットワーク上のコンピューターを探す… | \\ 名前を入力…", "サーバーの一覧")
	eq(#servers.emitted("cd"), 0, "やめたら移動しない")
end)

test("Alt+D: ネットワーク上のコンピューターを探して選ぶ", function()
	local ctx = yazipane { which = { 2, 1, 2, 1 }, output = function(args)
		if args[1] == "--network" then return { stdout = "\\\\NAS\tナス\n\\\\PC\t" } end
		if args[1] == "--shares" then return { stdout = "\\\\PC\\share\t" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.commands[2], "--network")
	eq(ctx.commands[3], "--shares \\\\PC", "選んだコンピューターに問い合わせる")
	eq(ctx.emitted("cd")[1][1], "\\\\PC\\share", "移動先")
	eq(ctx.notes[1], "info:ネットワーク上のコンピューターを探しています…")
end)

test("Alt+D: ネットワーク上のコンピューターの表示名と、見つからないときの警告", function()
	local ctx = yazipane { which = { 2, 1 }, output = function(args)
		if args[1] == "--network" then return { stdout = "\\\\NAS\tナス\n\\\\PC" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.which.cands[1].desc, "\\\\NAS  ナス", "表示名")
	eq(ctx.which.cands[2].desc, "\\\\PC", "表示名が無いとき")
	eq(#ctx.emitted("cd"), 0, "やめたら移動しない")
	ctx = yazipane { which = { 2, 1 }, output = function(args)
		if args[1] == "--network" then return { stdout = "" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.notes[2], "warn:ネットワーク上のコンピューターが見つかりません（エクスプローラーの「ネットワーク」に何も出ない環境では探せません）")
	ctx = yazipane { which = { 2, 1 }, output = function(args)
		if args[1] == "--network" then return { code = 1, stderr = "ネットワークの一覧を取得できません" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.notes[2], "error:ネットワークの一覧を取得できません")
end)

test("Alt+D: 一覧に出しきれない共有があれば知らせる", function()
	local lines = {}
	for i = 1, 40 do lines[i] = string.format("\\\\nas\\share%02d\t", i) end
	local ctx = yazipane { which = { 2, 2 }, input = "nas", output = function(args)
		if args[1] == "--shares" then return { stdout = table.concat(lines, "\n") } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(#ctx.which.cands, 36, "キーのある分だけ")
	eq(ctx.notes[2], "warn:共有フォルダ 40 件のうち 36 件だけを表示しています。ほかは「サーバーを指定…」→「名前を入力…」で \\\\server\\share まで入力してください")
end)

test("Alt+D: 共有まで入力したら問い合わせずに移動する", function()
	local ctx = yazipane { which = { 2, 2 }, input = "\\\\nas\\photo\\2024", output = { stdout = "C:\\\tシステム" } }
	ctx.run("drives")
	eq(#ctx.commands, 1, "--shares は呼ばない")
	eq(ctx.emitted("cd")[1][1], "\\\\nas\\photo\\2024", "移動先")
end)

test("Alt+D: サーバーの指定をやめたら移動しない", function()
	local ctx = yazipane { which = { 2 }, output = { stdout = "C:\\\tシステム" } }
	ctx.run("drives")
	eq(#ctx.commands, 1, "一覧でやめたら問い合わせない")
	eq(#ctx.emitted("cd"), 0, "移動しない")
	ctx = yazipane { which = { 2, 2 }, output = { stdout = "C:\\\tシステム" } }
	ctx.run("drives")
	eq(#ctx.commands, 1, "入力をやめたら問い合わせない")
	eq(#ctx.emitted("cd"), 0, "移動しない")
end)

test("Alt+D: 共有の一覧を取れなければ通知し、無ければ警告する", function()
	local ctx = yazipane { which = { 2, 2 }, input = "nas", output = function(args)
		if args[1] == "--shares" then return { code = 1, stderr = "サーバーが見つかりません: nas" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.notes[2], "error:サーバーが見つかりません: nas")
	eq(#ctx.emitted("cd"), 0, "移動しない")
	ctx = yazipane { which = { 2, 2 }, input = "nas", output = function(args)
		if args[1] == "--shares" then return { stdout = "" } end
		return { stdout = "C:\\\tシステム" }
	end }
	ctx.run("drives")
	eq(ctx.notes[2], "warn:共有フォルダが見つかりません: nas")
end)

test("Alt+B: 左右の順序で名前付きの組を保存する", function()
	local ctx = yazipane { modal = true, which = { 1 }, input = "仕事", cwd = "C:\\left", peer_cwd = "D:\\right" }
	ctx.run("folder-pairs")
	eq(ctx.modal.title, "フォルダの組", "操作の一覧の見出し")
	eq(ctx.commands[1], "--pairs list")
	eq(ctx.commands[2], "--pairs exists 仕事")
	eq(ctx.commands[3], "--pairs save 仕事 C:\\left D:\\right")
	eq(ctx.notes[1], "info:フォルダの組を保存しました: 仕事")
end)

test("Alt+B: 同じ名前かどうかは yazipane.exe に判定させ、同じなら上書きを確認する", function()
	local function output(args)
		if args[2] == "exists" then return { stdout = "yes" } end
		return { stdout = "Ｗｏｒｋ\tC:\\a\tD:\\b" }
	end
	local ctx = yazipane { modal = true, which = { 1 }, input = "ｗｏｒｋ", confirm = false,
		cwd = "C:\\left", peer_cwd = "D:\\right", output = output }
	ctx.run("folder-pairs")
	eq(ctx.commands[2], "--pairs exists ｗｏｒｋ")
	eq(#ctx.commands, 2, "上書きしないなら保存しない")
	ctx = yazipane { modal = true, which = { 1 }, input = "ｗｏｒｋ",
		cwd = "C:\\left", peer_cwd = "D:\\right", output = output }
	ctx.run("folder-pairs")
	eq(ctx.commands[3], "--pairs save ｗｏｒｋ C:\\left D:\\right", "上書きを確認したら保存する")
end)

test("Alt+B: 同じ名前かどうか確かめられなければ保存しない", function()
	local ctx = yazipane { modal = true, which = { 1 }, input = "仕事", cwd = "C:\\left", peer_cwd = "D:\\right",
		output = function(args)
			if args[2] == "exists" then return { code = 1, stderr = "保存先が指定されていません" } end
			return { stdout = "" }
		end }
	ctx.run("folder-pairs")
	eq(#ctx.commands, 2)
	eq(ctx.notes[1], "error:保存できません: 保存先が指定されていません")
end)

test("Alt+B: 読めずに除いた組があれば一覧を出しつつ警告する", function()
	local ctx = yazipane { modal = true, which = { 2, 1 },
		output = { stdout = "仕事\tC:\\left\tD:\\right", stderr = "読めない組のファイルが 1 件あるため、一覧から除きました: X:\\pairs" } }
	ctx.run("folder-pairs")
	eq(ctx.notes[1], "warn:読めない組のファイルが 1 件あるため、一覧から除きました: X:\\pairs")
	eq(ctx.emitted("cd")[1][1], "C:\\left", "一覧から開ける")
end)

test("Alt+B: 保存した組を両ペインに復元する", function()
	local ctx = yazipane { modal = true, which = { 2, 1 }, output = { stdout = "仕事\tC:\\left\tD:\\right" } }
	ctx.run("folder-pairs")
	eq(ctx.modal.title, "開く組", "組の一覧の見出し")
	eq(ctx.emitted("cd")[1][1], "C:\\left", "こちら")
	local found
	for _, p in ipairs(ctx.pubs) do if p.kind == "yazipane-cd" then found = p.value end end
	eq(found, "D:\\right", "反対側")
	eq(ctx.commands[2], "--pairs used 仕事")
end)

test("Alt+B: 最近使った順の一覧を取得して復元する", function()
	local ctx = yazipane { modal = true, which = { 5, 1 }, output = { stdout = "仕事\tC:\\left\tD:\\right" } }
	ctx.run("folder-pairs")
	eq(ctx.commands[1], "--pairs list-recent")
	eq(ctx.commands[2], "--pairs used 仕事")
end)

test("Alt+B: 名前で絞り込んだ組を復元する", function()
	local ctx = yazipane { modal = true, which = { 4, 1 }, input = "WORK",
		output = function(args)
			local work = "work\tC:\\work\tD:\\work"
			if args[1] == "--pairs" and args[3] then return { stdout = work } end
			return { stdout = args[1] == "--pairs" and "home\tC:\\home\tD:\\home\n" .. work or "0" }
		end }
	ctx.run("folder-pairs")
	eq(ctx.commands[2], "--pairs list WORK", "絞り込みは yazipane.exe に任せる")
	eq(ctx.emitted("cd")[1][1], "C:\\work")
	local found
	for _, p in ipairs(ctx.pubs) do if p.kind == "yazipane-cd" then found = p.value end end
	eq(found, "D:\\work")
end)

test("Alt+B: 絞り込みに一致しなければ移動しない", function()
	local ctx = yazipane { modal = true, which = { 4 }, input = "missing",
		output = function(args) return { stdout = args[3] and "" or "home\tC:\\home\tD:\\home" } end }
	ctx.run("folder-pairs")
	eq(#ctx.emitted("cd"), 0)
	eq(ctx.notes[1], "warn:該当するフォルダの組はありません")
end)

test("Alt+B: 37 件目の組をページ切り替えで復元する", function()
	local lines = {}
	for i = 1, 37 do lines[i] = string.format("組%02d\tC:\\left%02d\tD:\\right%02d", i, i, i) end
	local ctx = yazipane { modal = true, which = { 2, 37, 1 }, output = { stdout = table.concat(lines, "\n") } }
	ctx.run("folder-pairs")
	eq(ctx.emitted("cd")[1][1], "C:\\left37")
	local found
	for _, p in ipairs(ctx.pubs) do if p.kind == "yazipane-cd" then found = p.value end end
	eq(found, "D:\\right37")
end)

test("Alt+B: ページを戻って組を削除する", function()
	local lines = {}
	for i = 1, 37 do lines[i] = string.format("組%02d\tC:\\left%02d\tD:\\right%02d", i, i, i) end
	local ctx = yazipane { modal = true, which = { 3, 37, 2, 1 }, output = { stdout = table.concat(lines, "\n") } }
	ctx.run("folder-pairs")
	eq(ctx.commands[2], "--pairs delete 組01")
end)

test("Alt+B: 右ペインからでも左右の順序を保つ", function()
	local ctx = yazipane { modal = true, which = { 1 }, input = "仕事", cwd = "D:\\right", peer_cwd = "C:\\left",
		env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "right" } }
	ctx.run("folder-pairs")
	eq(ctx.commands[3], "--pairs save 仕事 C:\\left D:\\right")
end)

test("Alt+B: 保存されたフォルダが無ければどちらも移動しない", function()
	local ctx = yazipane { modal = true, which = { 2, 1 }, missing_folder = true,
		output = { stdout = "仕事\tC:\\left\tD:\\right" } }
	ctx.run("folder-pairs")
	eq(#ctx.emitted("cd"), 0)
	for _, p in ipairs(ctx.pubs) do if p.kind == "yazipane-cd" then error("反対ペインを移動しない") end end
	eq(ctx.notes[1], "error:保存されたフォルダを開けません: 左: C:\\left / 右: D:\\right")
end)

test("Alt+B: 片側が無いときは開けない側とパスを知らせる", function()
	local ctx = yazipane { modal = true, which = { 2, 1 },
		output = { stdout = "仕事\tC:\\left\tD:\\right" },
		cha = function(path) if path == "C:\\peer" or path == "D:\\right" then return { is_dir = true } end end }
	ctx.run("folder-pairs")
	eq(#ctx.emitted("cd"), 0)
	eq(ctx.notes[1], "error:保存されたフォルダを開けません: 左: C:\\left")
end)

test("Alt+B: 削除を確認したときだけ保存した組を消す", function()
	local ctx = yazipane { modal = true, which = { 3, 1 }, output = { stdout = "仕事\tC:\\left\tD:\\right" } }
	ctx.run("folder-pairs")
	eq(ctx.modal.title, "削除する組", "組の一覧の見出し")
	eq(ctx.commands[2], "--pairs delete 仕事")
	local cancelled = yazipane { modal = true, which = { 3, 1 }, confirm = false, output = { stdout = "仕事\tC:\\left\tD:\\right" } }
	cancelled.run("folder-pairs")
	eq(#cancelled.commands, 1)
end)

test("Alt+E: yazi の shell で、カーソル位置があれば選択した状態で、無ければフォルダを開く", function()
	local ctx = yazipane { hovered = file("a.txt") }
	ctx.run("explorer")
	local shell = ctx.emitted("shell")[1]
	eq(shell[1], "explorer /select,%h", "コマンド")
	eq(shell.orphan, true, "orphan")
	eq(#ctx.commands, 0, "yazipane.exe は呼ばない")
	ctx = yazipane()
	ctx.run("explorer")
	eq(ctx.emitted("shell")[1][1], "explorer .", "コマンド")
end)

test("空き容量: ドライブごとに覚えてステータスバーに使う", function()
	local ctx = yazipane { cwd = "D:\\data", output = { stdout = "空き 1 GB / 2 GB" } }
	ctx.run("free")
	eq(ctx.commands[1], "--free D:\\")
	eq(ctx.state.free["D:\\"].text, "空き 1 GB / 2 GB")
end)

test("空き容量: 取り直しの途中で cd が続いても、依頼は 1 回だけ", function()
	-- setup のときに 1 回依頼し、その返事（set_free）が来る前に cd が 2 回続く
	local ctx = yazipane()
	ctx.subs.cd()
	ctx.subs.cd()
	local plugins = ctx.emitted("plugin")
	eq(#plugins, 1, "依頼の数")
	eq(plugins[1][2], "free", "依頼した操作")
end)

test("空き容量: ネットワークパスでは取らない", function()
	local ctx = yazipane { cwd = "\\\\server\\share" }
	ctx.run("free")
	eq(#ctx.commands, 0, "呼んだコマンドの数")
end)

test("Alt+C: こちらにしか無いもの・こちらの方が新しいファイルを選択する", function()
	local ctx = yazipane {
		files = { file("only.txt", 10), file("newer.txt", 20), file("same.txt", 5), file("Older.TXT", 1), file("dir", 99, true) },
		peer_files = {
			{ name = "newer.txt", cha = { is_dir = false, mtime = 10 } },
			{ name = "same.txt", cha = { is_dir = false, mtime = 5 } },
			{ name = "older.txt", cha = { is_dir = false, mtime = 9 } }, -- 大文字と小文字は区別しない
			{ name = "dir", cha = { is_dir = true, mtime = 1 } },        -- フォルダは有無だけを比べる
		},
	}
	ctx.run("compare")
	local revealed = {}
	for _, a in ipairs(ctx.emitted("reveal")) do
		revealed[#revealed + 1] = a[1]
	end
	eq(table.concat(revealed, ","), "C:\\work\\only.txt,C:\\work\\newer.txt", "選択したファイル")
	eq(#ctx.emitted("toggle"), 2, "選択した数")
	eq(ctx.notes[1], "info:こちらにしか無い / 新しい 2 件を選択しました（F5 で反対ペインへコピー）")
end)

test("Alt+C: FAT32 の 2 秒単位の日時の差は同じとみなす", function()
	local ctx = yazipane { report_select = false, files = { file("copied.txt", 100.4), file("edited.txt", 103) },
		peer_files = {
			{ name = "copied.txt", cha = { is_dir = false, mtime = 102 } },
			{ name = "edited.txt", cha = { is_dir = false, mtime = 100 } },
		} }
	ctx.run("compare")
	local report = table.concat(ctx.report, "\n")
	assert(not report:find("copied.txt", 1, true), report)
	assert(report:find("左が新しい  edited.txt", 1, true), report)
end)

test("Alt+C: 左右それぞれの差とサイズ差を一覧にし、閉じても選択を変えない", function()
	local size = file("size.txt", 10)
	size.cha.len = 20
	local ctx = yazipane { report_select = false, files = { file("left.txt", 1), size }, peer_files = {
		{ name = "right.txt", cha = { is_dir = false, mtime = 1, len = 1 } },
		{ name = "size.txt", cha = { is_dir = false, mtime = 10, len = 30 } },
	} }
	ctx.run("compare")
	local report = table.concat(ctx.report, "\n")
	assert(report:find("左のみ  left.txt", 1, true))
	assert(report:find("右のみ  right.txt", 1, true))
	assert(report:find("サイズが違う  size.txt", 1, true))
	eq(#ctx.emitted("toggle"), 0)
	eq(#ctx.emitted("escape"), 0)
end)

test("Alt+C: 絞り込んだ分類の項目だけを選択する", function()
	local ctx = yazipane { files = { file("only.txt", 10), file("newer.txt", 20) },
		peer_files = { { name = "newer.txt", cha = { is_dir = false, mtime = 10 } } }, report_group = 2 }
	ctx.run("compare")
	eq(ctx.report_options.groups[2].name, "左のみ")
	eq(#ctx.emitted("toggle"), 1)
	eq(ctx.emitted("reveal")[1][1], "C:\\work\\only.txt")
end)

test("Alt+C: 一覧の項目をこちらのペインに表示する", function()
	local ctx = yazipane { files = { file("only.txt", 10) }, report_select = false, report_cursor = 1 }
	ctx.run("compare")
	eq(ctx.emitted("reveal")[1][1], "C:\\work\\only.txt")
	eq(#ctx.emitted("toggle"), 0)
end)

test("Alt+C: 反対側の項目を表示する要求を送る", function()
	local ctx = yazipane { files = {}, peer_files = { { name = "peer.txt", cha = { is_dir = false } } },
		report_select = false, report_cursor = 1,
		send = function(c, _, kind, value)
			if kind == "yazipane-reveal" then c.remote["yazipane-reveal-response"]({ id = value.id, ok = true }) end
		end }
	ctx.run("compare")
	local request
	for _, p in ipairs(ctx.pubs) do if p.kind == "yazipane-reveal" then request = p.value end end
	eq(request.cwd, "C:\\peer")
	eq(request.path, "C:\\peer\\peer.txt")
	eq(ctx.notes[#ctx.notes], "info:反対ペインに項目を表示しました")
end)

test("Alt+C: 反対ペインのフォルダが変わった要求は移動しない", function()
	local ctx = yazipane { files = { file("a.txt", 1) } }
	ctx.with_context(function() ctx.remote["yazipane-reveal"]({ id = 1, cwd = "C:\\old", path = "C:\\work\\a.txt" }) end)
	eq(#ctx.emitted("reveal"), 0)
	eq(ctx.pubs[#ctx.pubs].value.ok, false)
end)

test("Alt+C: 新旧とサイズの両方が違う項目は両方に載せる", function()
	local newer = file("newer.txt", 20)
	newer.cha.len = 20
	local ctx = yazipane { report_select = false, files = { newer },
		peer_files = { { name = "newer.txt", cha = { is_dir = false, mtime = 10, len = 10 } } } }
	ctx.run("compare")
	eq(#ctx.report_options.groups[4].lines, 1)
	eq(#ctx.report_options.groups[5].lines, 1)
end)

test("Alt+C: 右ペインから見ても左右を正しく表示する", function()
	local ctx = yazipane { report_select = false, files = { file("only-right.txt", 1) },
		peer_files = { { name = "only-left.txt", cha = { is_dir = false, mtime = 1 } } },
		env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "right" } }
	ctx.run("compare")
	local report = table.concat(ctx.report, "\n")
	assert(report:find("右のみ  only-right.txt", 1, true))
	assert(report:find("左のみ  only-left.txt", 1, true))
end)

test("Alt+C: 情報を取得できない項目を同じと判断しない", function()
	local unavailable = file("unknown.txt", nil)
	unavailable.cha.is_dummy = true
	local ctx = yazipane { report_select = false, files = { unavailable }, peer_files = {
		{ name = "unknown.txt", cha = { is_dir = false, mtime = 1, len = 1 } },
	} }
	ctx.run("compare")
	assert(table.concat(ctx.report, "\n"):find("情報を取得できない  unknown.txt", 1, true))
end)

test("Alt+C: 情報取得エラーを存在しない項目として選択しない", function()
	local ctx = yazipane { files = { file("blocked.txt", 10) }, peer_files = {},
		cha = function(path)
			if path == "C:\\work" or path == "C:\\peer" then return { is_dir = true } end
			return nil, { kind = "PermissionDenied" }
		end }
	ctx.run("compare")
	assert(table.concat(ctx.report, "\n"):find("情報を取得できない  blocked.txt", 1, true))
	eq(#ctx.emitted("toggle"), 0)
end)

test("Alt+C: リンク先が無い項目を存在しないものとして選択しない", function()
	local ctx = yazipane { files = { file("broken.txt", 10) }, peer_files = {},
		cha = function(path, follow)
			if path == "C:\\work" or path == "C:\\peer" then return { is_dir = true } end
			if path == "C:\\peer\\broken.txt" and not follow then return { is_symlink = true } end
			return nil, { kind = "NotFound" }
		end }
	ctx.run("compare")
	assert(table.concat(ctx.report, "\n"):find("情報を取得できない  broken.txt", 1, true))
	eq(#ctx.emitted("toggle"), 0)
end)

test("Alt+C: Unicode の大文字小文字違いを同じ名前として照合する", function()
	local ours = file("ä.TXT", 10)
	local peer = { name = "Ä.txt", cha = { is_dir = false, mtime = 10, len = 10 } }
	local ctx = yazipane { report_select = false, files = { ours }, peer_files = { peer },
		cha = function(path)
			if path == "C:\\work" or path == "C:\\peer" then return { is_dir = true } end
			if path == "C:\\work\\ä.TXT" or path == "C:\\work\\Ä.txt" or path == "C:\\peer\\ä.TXT" or path == "C:\\peer\\Ä.txt" then
				return { is_dir = false, mtime = 10, len = 10 }
			end
		end }
	ctx.run("compare")
	eq(#ctx.emitted("toggle"), 0)
	assert(table.concat(ctx.report, "\\n"):find("差はありません", 1, true), table.concat(ctx.report, "\\n"))
end)

--- f の間に標準出力へ書かれたもの（WezTerm への知らせ）の一覧を返す
local function captured(f)
	local written, stdout = {}, io.stdout
	io.stdout = { write = function(_, s) written[#written + 1] = s end, flush = function() end }
	local ok, err = pcall(f)
	io.stdout = stdout
	assert(ok, err)
	return written
end

--- F3 を押す。WezTerm への知らせを返す
local function toggle_max_preview(ctx)
	return table.concat(captured(function() ctx.run("preview-max") end))
end

test("F3: 切り替えるたびに WezTerm に知らせ、途中で 2 画面に戻しても変化として届く値にする", function()
	local ctx = yazipane()
	local prefix = "\27]1337;SetUserVar=yazipane_preview="
	eq(toggle_max_preview(ctx), prefix .. "b24x\7", "on1")
	eq(toggle_max_preview(ctx), prefix .. "b2Zm\7", "off")
	eq(toggle_max_preview(ctx), prefix .. "b24w\7", "on0")
	ctx.run("layout-dual")
	eq(toggle_max_preview(ctx), prefix .. "b24x\7", "on1")
end)

test("入れ子の yazi: ペインの中で起動された yazi は反対ペインと連携しない", function()
	-- 環境変数を引き継ぐので、見分けないと q で反対ペインを終了させ、返事を待つ間は固まって見える
	local env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_PANE_ID = "1",
		YAZIPANE_STATE_DIR = "C:\\state", YAZI_ID = "1" }
	local sleeps = 0
	local ctx = load { env = env, on_sleep = function() sleeps = sleeps + 1 end }
	eq(ctx.M.nested, true)
	ctx.run("quit")
	eq(#ctx.emitted("quit"), 1, "自分だけ終了する")
	eq(#ctx.pubs, 0, "反対ペインには何も送らない")
	eq(sleeps, 0, "返事を待たない")
	eq(next(ctx.remote), nil, "反対ペインからも受け取らない")
	eq(toggle_max_preview(ctx), "", "F3 でペインを最大化しない")
	ctx.run("terminal")
	eq(ctx.notes[#ctx.notes], "warn:yazipane から起動された yazi ではありません", "ペインの Alt+T が使うファイルに触れない")
	env.YAZI_ID = ""
	eq(load { env = env }.M.nested, false, "ペインの yazi（wezterm.lua が YAZI_ID を空で渡す）")
end)

test("F3: プレビューを最大化し、隠れていた状態も含めて元の比率に戻す", function()
	local ctx = load()
	rt.mgr.ratio = { 0, 3, 0 }
	toggle_max_preview(ctx)
	eq(table.concat(rt.mgr.ratio, ","), "0,3,9999")
	toggle_max_preview(ctx)
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0")
end)

test("F3: 表示中のレイアウト変更後も最大化し、終了時に変更後の比率に戻す", function()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4" } }
	toggle_max_preview(ctx)
	ctx.run("layout-toggle")
	eq(table.concat(rt.mgr.ratio, ","), "1,3,9999")
	toggle_max_preview(ctx)
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4")
end)

test("F3: 手動で 2 画面に戻したときに最大化を解除する", function()
	local ctx = load()
	toggle_max_preview(ctx)
	ctx.run("layout-dual")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2")
	eq(ctx.state.full_preview, false)
end)

test("F3: 最大化中のプレビュー表示切り替えは解除後に反映する", function()
	local ctx = yazipane()
	toggle_max_preview(ctx)
	ctx.run("preview")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,9999")
	toggle_max_preview(ctx)
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0")
end)

test("F3: 反対ペインの表示切り替えは最大化解除後に反映する", function()
	local ctx = yazipane()
	toggle_max_preview(ctx)
	ctx.remote["yazipane-preview"](true)
	eq(table.concat(rt.mgr.ratio, ","), "0,3,9999")
	toggle_max_preview(ctx)
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0")
end)

test("1 画面: 普段の列の比率にし、2 画面に戻すと元の比率に戻す", function()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2" } }
	ctx.run("layout-single")
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4", "1 画面の比率")
	ctx.run("layout-dual")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "2 画面の比率")
end)

test("起動時: 復元する 1 画面は通常の列比率で表示し、2 画面に戻せる", function()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_START_ZOOMED = "1" } }
	eq(ctx.state.zoomed, true)
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4")
	ctx.run("layout-dual")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2")
end)

test("q: 自分も終了する", function()
	local ctx = yazipane()
	ctx.run("quit")
	eq(#ctx.emitted("quit"), 1, "quit")
end)

test("フォーカス: WezTerm からの通知に合わせる", function()
	local ctx = yazipane()
	eq(ctx.state.focused, true)
	ctx.run("focus-off")
	eq(ctx.state.focused, false)
	ctx.run("focus-on")
	eq(ctx.state.focused, true)
end)

test("フォーカス: ya が無ければ不正確な目印は出さない", function()
	local ctx = yazipane { env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left" } }
	eq(ctx.state.focused, false)
end)

test("Alt+H: キー一覧に keymap.toml の yazipane のキーがすべて載っている", function()
	-- main.lua の HELP と keymap.toml がずれないようにする（キーを足したら両方を更新する）
	local dir = PLUGIN:match("^(.*)[/\\]plugins[/\\]")
	local f = assert(io.open(dir .. "/keymap.toml", "r"))
	local keymap = f:read("a")
	f:close()
	local src = assert(io.open(PLUGIN, "r"))
	local help = src:read("a"):match("local HELP = (%b{})")
	src:close()
	local names = {
		["<Tab>"] = "Tab", ["i"] = "i", ["<Enter>"] = "Enter", ["<F3>"] = "F3", ["<F5>"] = "F5", ["<F6>"] = "F6", ["<F7>"] = "F7", ["<F8>"] = "F8", ["<A-o>"] = "Alt+O", ["<A-s>"] = "Alt+S", ["<A-i>"] = "Alt+I", ["<A-x>"] = "Alt+X", ["<A-n>"] = "Alt+N",
		["<A-r>"] = "Alt+R", ["<A-b>"] = "Alt+B", ["<A-d>"] = "Alt+D", ["<A-e>"] = "Alt+E", ["<S-F10>"] = "Shift+F10", ["<C-c>"] = "Ctrl+C", ["<C-v>"] = "Ctrl+V",
		["<A-p>"] = "Alt+P", ["<A-l>"] = "Alt+L", ["<A-c>"] = "Alt+C", ["<A-h>"] = "Alt+H", ["<A-t>"] = "Alt+T", ["q"] = "q", ["="] = "=", ["!"] = "!",
	}
	for on in keymap:gmatch('on%s*=%s*"([^"]+)"') do
		local name = names[on]
		if not name then
			error("テストの names に " .. on .. " の表記を足してください")
		end
		-- キー名の一部だけに一致しないよう、直後に英数字が続かないものだけを数える
		local found, from = false, 1
		while true do
			local s, e = help:find(name, from, true)
			if not s then
				break
			end
			if not help:sub(e + 1, e + 1):match("%w") then
				found = true
				break
			end
			from = e + 1
		end
		if not found then
			error("HELP に " .. name .. " がありません")
		end
	end
end)

-- ---- ターミナルへの切り替え ----

--- Alt+T を実行する。last はシェルが最後に書き出したフォルダ（nil なら書き出さない）。実行したコマンド行も返す
local function open_terminal(shell, last, opts)
	-- 一時フォルダを作らずに済むよう、STATE_DIR には既存のフォルダ、ペインの識別子には一意な名前を使う
	local state_dir, id = os.getenv("TEMP"), "test-" .. os.tmpname():gsub("[^%w]", "") .. "-" .. os.time()
	local base = state_dir .. "\\terminal-" .. id
	local function write(path, text)
		local f = assert(io.open(path, "w"))
		f:write(text)
		f:close()
	end
	opts = opts or {}
	opts.env = { YAZIPANE_STATE_DIR = state_dir, YAZIPANE_PANE_ID = id, YAZIPANE_SHELL = shell, YAZIPANE_USER_CONFIG_HOME = opts.user_config }
	local sleeps = 0
	opts.on_sleep = function()
		sleeps = sleeps + 1
		if sleeps == 2 then
			if last then write(base .. ".txt", last) end
			write(base .. "-done.txt", "")
		end
	end
	local ctx = load(opts)
	ctx.run("terminal")
	eq(sleeps, 2, "シェルが終わるまで待つ")
	for _, suffix in ipairs({ ".txt", "-done.txt" }) do
		local f = io.open(base .. suffix, "r")
		if f then f:close() end
		eq(f, nil, "一時ファイルを残さない: " .. suffix)
	end
	local args = ctx.emitted("shell")[1]
	eq(args.block, true, "画面を譲る")
	return ctx, args[1]
end

test("Alt+T: シェルの中で移動していれば、一覧も最後にいたフォルダへ移す", function()
	local ctx, cmd = open_terminal("nu", "C:\\work\\sub", { cha = function() return { is_dir = true } end })
	eq(cmd:find('& nu -e "', 1, true) ~= nil, true, "nu に書き出しの設定を渡す: " .. cmd)
	eq(cmd:find("%", 1, true), nil, "% は yazi が置き換えるので使わない")
	eq(ctx.emitted("cd")[1][1], "C:\\work\\sub")
end)

test("Alt+T: 移動していない・書き出しが無い・フォルダが消えたときは一覧を動かさない", function()
	for _, last in ipairs({ "C:\\work", "", "C:\\gone" }) do
		local ctx = open_terminal("nu", last, { cha = function() return nil end })
		eq(#ctx.emitted("cd"), 0, last)
		eq(#ctx.notes, 0, "通知なし")
	end
	eq(#open_terminal("cmd.exe", nil).emitted("cd"), 0, "書き出しなし")
end)

test("Alt+T: シェルの中の yazi は普段の設定で動くよう、設定の場所を戻す", function()
	local _, cmd = open_terminal("nu", nil, { user_config = "C:\\Users\\me\\.config\\yazi" })
	eq(cmd:find('& set "YAZI_CONFIG_HOME=C:\\Users\\me\\.config\\yazi"& nu ', 1, true) ~= nil, true, cmd)
	_, cmd = open_terminal("nu", nil)
	eq(cmd:find("YAZI_CONFIG_HOME", 1, true), nil, "分からなければ触れない")
end)

test("Alt+T: シェルごとのコマンド行", function()
	local function has(shell, text)
		local _, cmd = open_terminal(shell)
		eq(cmd:find(text, 1, true) ~= nil, true, text .. " を含む: " .. cmd)
	end
	has("pwsh\t-NoLogo", '& pwsh -NoLogo -NoExit -Command "')
	has("C:\\Program Files\\PowerShell\\7\\pwsh.exe", '& "C:\\Program Files\\PowerShell\\7\\pwsh.exe" -NoExit -Command "')
	has("pwsh\t-NoExit\t-File\tC:\\init.ps1", "& pwsh -NoExit -File C:\\init.ps1& ")
	has("bash.exe\t-l", "& bash.exe -l& ")
	has("", "& cmd.exe& ")
end)

test("Alt+T: シェルが見つからなければ知らせる", function()
	local ctx = open_terminal("nosuch\t-l", "?notfound \r\n")
	eq(ctx.notes[1], "error:シェルを起動できません: nosuch -l")
	eq(#ctx.emitted("cd"), 0)
end)

-- ---- 右クリックメニュー ----

--- 右クリックメニュー（--context-menu）の結果と、続けて呼ぶサブコマンドの結果
local function menu_returns(action, rest)
	return function(args)
		if args[1] == "--context-menu" then
			return { stdout = action }
		end
		return rest or { stdout = "1 0 0" }
	end
end

test("右クリック: カーソル位置が選択に含まれなければ、選択を解除してカーソル位置だけ", function()
	local ctx = yazipane { hovered = file("a.txt"), selected = selected("C:\\work\\b.txt"), output = menu_returns("") }
	ctx.run("menu")
	eq(ctx.commands[1], "--context-menu C:\\work\\a.txt")
	eq(#ctx.emitted("escape"), 1, "選択の解除")
end)

test("右クリック: カーソル位置が選択に含まれれば選択全体。別のフォルダのものは外して件数を通知する", function()
	local ctx = yazipane {
		hovered = file("a.txt"),
		selected = selected("C:\\work\\a.txt", "C:\\work\\b.txt", "C:\\other\\c.txt"),
		output = menu_returns(""),
	}
	ctx.run("menu")
	eq(ctx.commands[1], "--context-menu C:\\work\\a.txt C:\\work\\b.txt")
	eq(ctx.notes[1], "warn:別のフォルダにある 1 件は右クリックメニューの対象外です")
	eq(#ctx.emitted("escape"), 0, "選択は残す")
end)

test("右クリック: カーソル位置が無ければ選択を対象にする（空のフォルダで選択だけ残っているとき）", function()
	local ctx = yazipane { selected = selected("C:\\work\\a.txt"), output = menu_returns("") }
	ctx.run("menu")
	eq(ctx.commands[1], "--context-menu C:\\work\\a.txt")
end)

test("右クリック: 対象が無ければメニューを出さない", function()
	local ctx = yazipane()
	ctx.run("menu")
	eq(#ctx.commands, 0, "呼んだコマンドの数")
end)

test("右クリック: 「反対ペインへコピー」は確認を出さず、メニューの対象をそのまま渡す", function()
	-- confirm = false なので、確認を出していたら何もしないはず
	local ctx = yazipane { hovered = file("a.txt"), confirm = false, output = menu_returns("copy") }
	ctx.run("menu")
	eq(ctx.commands[3], "--transfer copy C:\\peer C:\\work\\a.txt")
	eq(ctx.notes[1], "info:1 件を反対ペインへコピーしました")
end)

test("右クリック: 「名前の変更」は yazi の名前変更、「パスをコピー」は yazi の copy path", function()
	local ctx = yazipane { hovered = file("a.txt"), output = menu_returns("rename") }
	ctx.run("menu")
	eq(ctx.emitted("rename")[1].cursor, "before_ext", "rename")
	ctx = yazipane { hovered = file("a.txt"), output = menu_returns("copypath") }
	ctx.run("menu")
	eq(ctx.emitted("copy")[1][1], "path", "copy")
end)

test("右クリック: メニューを出せなければエラーを通知する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { code = 1, stderr = "boom" } }
	ctx.run("menu")
	eq(ctx.notes[1], "error:メニューの表示に失敗しました: boom")
end)

test("Shift+F10: クリックで覚えた位置とカーソルの行から --at を付ける", function()
	local ctx = yazipane { hovered = file("a.txt"), cursor = 5, offset = 3, output = menu_returns("") }
	ctx.M.cache_file_area(2, 1)
	ctx.run("menu-at-cursor")
	eq(ctx.commands[1], "--context-menu --at 4 3 C:\\work\\a.txt")
end)

test("Shift+F10: クリックで一度も位置を覚えていなければ --at を付けない（マウス位置のまま）", function()
	local ctx = yazipane { hovered = file("a.txt"), cursor = 5, offset = 3, output = menu_returns("") }
	ctx.run("menu-at-cursor")
	eq(ctx.commands[1], "--context-menu C:\\work\\a.txt")
end)

test("右クリック（マウス）: 位置を覚えていても --at は付けない", function()
	local ctx = yazipane { hovered = file("a.txt"), cursor = 5, offset = 3, output = menu_returns("") }
	ctx.M.cache_file_area(2, 1)
	ctx.run("menu")
	eq(ctx.commands[1], "--context-menu C:\\work\\a.txt")
end)

-- ---- クリップボード / ドラッグ ----

test("Ctrl+C: 選択（無ければカーソル位置）をクリップボードにコピーし、件数を通知する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { stdout = "1" } }
	ctx.run("clipboard")
	eq(ctx.commands[1], "--clipboard C:\\work\\a.txt")
	eq(ctx.notes[1], "info:1 件をクリップボードにコピーしました（ほかのアプリで Ctrl+V）")
end)

test("Ctrl+C: コピーできなければエラーを通知する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { code = 1, stderr = "使用中です" } }
	ctx.run("clipboard")
	eq(ctx.notes[1], "error:クリップボードにコピーできません: 使用中です")
end)

test("Alt+X: ファイルを切り取りとしてクリップボードに登録する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { stdout = "1" } }
	ctx.run("clipboard-cut")
	eq(ctx.commands[1], "--clipboard-cut C:\\work\\a.txt")
	eq(ctx.notes[1], "info:1 件をクリップボードに切り取りしました（ほかのアプリで Ctrl+V）")
end)

test("ドラッグ: 1 回だけ開始し、終わったらまたドラッグできる", function()
	local ctx = yazipane { hovered = file("a.txt") }
	ctx.state.dragging = true
	ctx.run("drag")
	eq(#ctx.commands, 0, "ドラッグ中は始めない")
	ctx.state.dragging = false
	ctx.run("drag")
	eq(ctx.commands[1], "--drag C:\\work\\a.txt")
	eq(ctx.state.dragging, false, "終わったらドラッグ中ではない")
end)

test("ドラッグ: 途中でエラーになってもドラッグ中のまま残らない", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { error = "起動できない" } }
	ctx.run("drag")
	eq(ctx.state.dragging, false, "ドラッグ中ではない")
	assert(ctx.notes[1]:find("起動できない", 1, true))
end)

test("ドラッグ: 同じフォルダの選択を渡し、別フォルダの件数を通知する", function()
	local ctx = yazipane { hovered = file("a.txt"),
		selected = selected("C:\\work\\a.txt", "C:\\work\\b.txt", "C:\\other\\c.txt") }
	ctx.run("drag")
	eq(ctx.commands[1], "--drag C:\\work\\a.txt C:\\work\\b.txt")
	eq(ctx.notes[1], "warn:別のフォルダにある 1 件はドラッグの対象外です")
end)

test("ドラッグ: ボタンを離した場合とキャンセルはエラーにしない", function()
	for _, code in ipairs({ 3, 4 }) do
		local ctx = yazipane { hovered = file("a.txt"), output = { code = code } }
		ctx.run("drag")
		eq(#ctx.notes, 0)
		eq(ctx.state.dragging, false)
	end
end)

test("ドラッグ: ドラッグできなければ（終了コード 1）エラーを通知する", function()
	local ctx = yazipane { hovered = file("a.txt"), output = { code = 1, stderr = "boom" } }
	ctx.run("drag")
	eq(ctx.notes[1], "error:ドラッグできません: boom")
end)

-- ---- 反対ペインとの連携 ----

--- 送ったもの（ps.pub_to）のうち kind のもの
local function pubs(ctx, kind)
	local list = {}
	for _, p in ipairs(ctx.pubs) do
		if p.kind == kind then
			list[#list + 1] = p
		end
	end
	return list
end

test("=: 反対ペインに今のフォルダへ cd してもらう", function()
	local ctx = yazipane()
	ctx.run("push")
	local p = pubs(ctx, "yazipane-cd")[1]
	eq(p.peer, 2, "相手")
	eq(p.value, "C:\\work", "移動先")
end)

test("Alt+O: 反対ペインのフォルダへ cd する", function()
	local ctx = yazipane()
	ctx.run("pull")
	eq(ctx.emitted("cd")[1][1], "C:\\peer", "移動先")
end)

test("Alt+S: 左右のフォルダを入れ替える。同じフォルダなら何もしない", function()
	local ctx = yazipane()
	ctx.run("swap")
	eq(pubs(ctx, "yazipane-cd")[1].value, "C:\\work", "反対ペインの移動先")
	eq(ctx.emitted("cd")[1][1], "C:\\peer", "こちらの移動先")
	ctx = yazipane { peer_cwd = "C:\\work" }
	ctx.run("swap")
	eq(#pubs(ctx, "yazipane-cd") + #ctx.emitted("cd"), 0, "何もしない")
end)

test("Tab: 押すたびに違う値で WezTerm に知らせる", function()
	local ctx = yazipane {}
	local written = {}
	local stdout = io.stdout
	io.stdout = { write = function(_, s) written[#written + 1] = s end, flush = function() end }
	local ok, err = pcall(function() ctx.run("switch-pane") ctx.run("switch-pane") end)
	io.stdout = stdout
	assert(ok, err)
	eq(#written, 2, "知らせた回数")
	eq(written[1], "\27]1337;SetUserVar=yazipane_switch=MQ==\7", "1 回目")
	eq(written[2], "\27]1337;SetUserVar=yazipane_switch=MA==\7", "2 回目")
end)

test("Enter: フォルダなら入り、ファイルなら開く", function()
	local ctx = yazipane { hovered = file("sub", nil, true) }
	ctx.run("enter")
	eq(#ctx.emitted("enter"), 1, "フォルダに入る")
	eq(#ctx.emitted("open"), 0, "フォルダは開かない")
	ctx = yazipane { hovered = file("a.txt") }
	ctx.run("enter")
	eq(#ctx.emitted("open"), 1, "ファイルを開く")
	eq(#ctx.emitted("enter"), 0, "ファイルには入らない")
end)

test("Enter: 選択中・範囲選択中は、フォルダの上でも選択した項目を開く", function()
	for _, opts in ipairs {
		{ hovered = file("sub", nil, true), selected = selected("C:\\work\\a.txt") },
		{ hovered = file("sub", nil, true), visual = true },
	} do
		local ctx = yazipane(opts)
		ctx.run("enter")
		eq(#ctx.emitted("open"), 1, "選択した項目を開く")
		eq(#ctx.emitted("enter"), 0, "フォルダには入らない")
	end
end)

test("Alt+I: カーソル位置のフォルダを反対ペインで開く。フォルダでなければ警告", function()
	local ctx = yazipane { hovered = file("sub", nil, true) }
	ctx.run("open-peer")
	eq(pubs(ctx, "yazipane-cd")[1].value, "C:\\work\\sub", "移動先")
	ctx = yazipane { hovered = file("a.txt") }
	ctx.run("open-peer")
	eq(ctx.notes[1], "warn:ディレクトリにカーソルを合わせてください")
end)

test("反対ペインの場所が分からなければエラーを通知する", function()
	local ctx = yazipane { hovered = file("a.txt") }
	ctx.state.peer_cwd = nil
	ctx.run("copy-now")
	eq(ctx.notes[1], "error:反対ペインから応答がありません。起動を待って再試行し、続く場合は yazipane を起動し直してください")
end)

test("反対ペインの応答がなければ古い場所へ移動しない", function()
	local ctx = yazipane { hovered = file("a.txt"), no_peer_response = true }
	ctx.run("move-now")
	eq(#ctx.commands, 0)
	eq(ctx.notes[1], "error:反対ペインから応答がありません。起動を待って再試行し、続く場合は yazipane を起動し直してください")
end)

test("反対ペインから届いた cd / 終了に従う", function()
	local ctx = yazipane()
	ctx.remote["yazipane-cd"]("C:\\there")
	ctx.remote["yazipane-quit"]()
	ctx.remote["yazipane-quit"]()
	eq(ctx.emitted("cd")[1][1], "C:\\there", "移動先")
	eq(#pubs(ctx, "yazipane-quit-accepted"), 2, "送り直しにも返事をする")
	local function requested()
		local n = 0
		for _, args in ipairs(ctx.emitted("plugin")) do if args[2] == "quit-by-peer" then n = n + 1 end end
		return n
	end
	eq(requested(), 1, "終了は 1 回だけ")
	ctx.run("quit-by-peer")
	eq(#ctx.emitted("quit"), 1, "quit")
	ctx.remote["yazipane-quit"]()
	eq(requested(), 2, "終了の確認を取り消した後でも、もう一度終了できる")
end)

test("q: 反対ペインにも終了を伝える", function()
	local ctx = yazipane()
	ctx.run("quit")
	eq(#pubs(ctx, "yazipane-quit"), 1, "終了の通知")
end)

test("q: 反対ペインに届くまで送り直してから終了する", function()
	local ctx
	ctx = yazipane { no_peer_response = true, send = function(c, _, kind)
		-- 2 回目までは届かない（yazi 同士の通信をつなぎ直している間）
		if kind == "yazipane-quit" and #pubs(c, kind) == 3 then c.remote["yazipane-quit-accepted"](true) end
	end }
	ctx.run("quit")
	eq(#pubs(ctx, "yazipane-quit"), 3, "送った回数")
	eq(#ctx.emitted("quit"), 1, "quit")
end)

test("q: 反対ペインの返事が無くても終了する", function()
	local ctx = yazipane { no_peer_response = true }
	ctx.run("quit")
	eq(#ctx.emitted("quit"), 1, "quit")
end)

test("q: 反対ペインの無い yazi は待たずに終了する", function()
	local slept = 0
	local ctx = load { env = {}, on_sleep = function() slept = slept + 1 end }
	ctx.run("quit")
	eq(#ctx.emitted("quit"), 1, "quit")
	eq(slept, 0)
end)

-- ---- 列の表示 ----

test("Alt+P: プレビュー列を隠して反対ペインにも伝え、もう一度で元の幅に戻す", function()
	local ctx = yazipane()
	ctx.run("preview")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0", "隠した比率")
	eq(pubs(ctx, "yazipane-preview")[1].value, true, "反対ペインへの通知")
	ctx.run("preview")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "戻した比率")
	eq(pubs(ctx, "yazipane-preview")[2].value, false, "反対ペインへの通知")
end)

test("Alt+P: 反対ペインから届いた切り替えは、1 画面のときは 2 画面に戻ったときの比率にだけ反映する", function()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2" } }
	ctx.run("layout-single")
	ctx.remote["yazipane-preview"](true)
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4", "1 画面の表示は変えない")
	ctx.run("layout-dual")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0", "2 画面に戻ったらプレビュー列は隠れている")
end)

--- プレビュー列の状態を保存するための一時フォルダを作る
local function temp_state_dir()
	local dir = os.tmpname()
	os.remove(dir)
	assert(os.execute('mkdir "' .. dir .. '"'), "一時フォルダを作れない: " .. dir)
	return dir
end

local function read_file(path)
	local f = io.open(path, "r")
	if not f then return nil end
	local s = f:read("a")
	f:close()
	return s
end

local function remove_state_dir(dir)
	for _, name in ipairs { "preview.txt", "layout-left.txt", "layout-right.txt", "yazi-version.txt" } do
		os.remove(dir .. "\\" .. name)
	end
	os.remove(dir)
end

-- 動作を確認した yazi の版（main.lua の TESTED_YAZI）
local TESTED_YAZI = assert(read_file(PLUGIN):match('TESTED_YAZI = "([%d.]+)"'))

test("yazi の版: 確認済みの版は README と同じ", function()
	local readme = assert(read_file((PLUGIN:gsub("assets[/\\]yazi[/\\]plugins[/\\].*$", "README.md"))))
	assert(readme:find("yazi `" .. TESTED_YAZI .. "`", 1, true), "README に " .. TESTED_YAZI .. " が無い")
end)

test("yazi の版: 確認していない版なら 1 回だけ知らせる", function()
	local dir = temp_state_dir()
	local env = { YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_STATE_DIR = dir }
	local function notes(stdout, code)
		local ctx = load { env = env, output = { stdout = stdout, code = code } }
		ctx.run("check-version")
		eq(ctx.commands[1], "--version")
		return ctx.notes
	end
	eq(#notes("Yazi\n    Version: " .. TESTED_YAZI .. " (8dd895c 2026-09-01)\n"), 0, "確認済みの版")
	eq(#notes("読めない出力"), 0, "版が分からない")
	local first = notes("Yazi\n    Version: 99.1.2 (abc 2099-01-01)\n")
	eq(#first, 1, "確認していない版")
	assert(first[1]:find("^warn:yazi 99%.1%.2 は"), first[1])
	eq(#notes("Yazi\n    Version: 99.1.2 (abc 2099-01-01)\n"), 0, "同じ版では繰り返さない")
	eq(#notes("Yazi\n    Version: 99.2.0 (abc 2099-02-01)\n"), 1, "次の版ではもう一度知らせる")
	remove_state_dir(dir)
end)

test("yazi の版: 左ペインの起動時だけ確かめる", function()
	for side, want in pairs { left = 1, right = 0 } do
		local dir = temp_state_dir()
		local ctx = load { env = { YAZIPANE_PEER = "2", YAZIPANE_SIDE = side, YAZIPANE_STATE_DIR = dir } }
		local count = 0
		for _, args in ipairs(ctx.emitted("plugin")) do
			if args[2] == "check-version" then count = count + 1 end
		end
		eq(count, want, side)
		remove_state_dir(dir)
	end
end)

test("Alt+P: 2 画面での切り替えを保存し、次回起動時に隠した状態を復元する", function()
	local dir = temp_state_dir()
	local env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_STATE_DIR = dir }
	local ctx = load { env = env }
	ctx.run("preview")
	eq(read_file(dir .. "\\preview.txt"), "hidden", "隠したことを保存")

	ctx = load { env = env }
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0", "起動時に隠れている")
	ctx.run("preview")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "表示すると元の幅に戻る")
	eq(read_file(dir .. "\\preview.txt"), "shown", "表示したことを保存")

	load { env = env }
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "表示した状態で起動する")
	remove_state_dir(dir)
end)

test("Alt+P: 1 画面での切り替えは保存しない", function()
	local dir = temp_state_dir()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2", YAZIPANE_STATE_DIR = dir } }
	ctx.run("layout-single")
	ctx.run("preview")
	eq(read_file(dir .. "\\preview.txt"), nil, "保存しない")
	remove_state_dir(dir)
end)

test("Alt+P: 保存が無ければプレビュー列を表示して起動する", function()
	local dir = temp_state_dir()
	load { env = { YAZIPANE_PEER = "2", YAZIPANE_STATE_DIR = dir } }
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2")
	remove_state_dir(dir)
end)

test("Alt+L: 切り替えをペインごとに保存し、次回起動時に復元する", function()
	local dir = temp_state_dir()
	local env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_STATE_DIR = dir }
	local ctx = load { env = env }
	ctx.run("layout-toggle")
	eq(read_file(dir .. "\\layout-left.txt"), "single", "3 列表示を保存")
	eq(read_file(dir .. "\\layout-right.txt"), nil, "反対ペインの分には書かない")

	ctx = load { env = env }
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4", "3 列表示で起動する")
	ctx.run("layout-toggle")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "2 画面用の表示に戻せる")
	eq(read_file(dir .. "\\layout-left.txt"), "dual", "2 画面用を保存")

	load { env = env }
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "2 画面用の表示で起動する")
	remove_state_dir(dir)
end)

test("Alt+L: プレビュー列を隠して 3 列表示で終了したら、両方を復元する", function()
	local dir = temp_state_dir()
	local env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_STATE_DIR = dir }
	local ctx = load { env = env }
	ctx.run("preview")
	ctx.run("layout-toggle")

	ctx = load { env = env }
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4", "3 列表示で起動する")
	ctx.run("layout-toggle")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,0", "2 画面用に戻すとプレビュー列は隠れている")
	remove_state_dir(dir)
end)

test("Alt+L: WezTerm のズームによる切り替えと、ズーム中の Alt+L は保存しない", function()
	local dir = temp_state_dir()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_STATE_DIR = dir } }
	ctx.run("layout-single")
	eq(read_file(dir .. "\\layout-left.txt"), nil, "ズームでは保存しない")
	ctx.run("layout-toggle")
	ctx.run("layout-toggle")
	eq(read_file(dir .. "\\layout-left.txt"), nil, "ズーム中の Alt+L も保存しない")
	ctx.run("layout-dual")
	eq(read_file(dir .. "\\layout-left.txt"), "dual", "ズームを戻すと 2 画面用を保存")
	remove_state_dir(dir)
end)

test("Alt+L: 1 画面用 / 2 画面用の列を切り替える", function()
	local ctx = load { env = { YAZIPANE_NATIVE_RATIO = "1,3,4", YAZIPANE_PEER = "2" } }
	ctx.run("layout-toggle")
	eq(table.concat(rt.mgr.ratio, ","), "1,3,4", "1 画面用")
	ctx.run("layout-toggle")
	eq(table.concat(rt.mgr.ratio, ","), "0,3,2", "2 画面用")
end)

-- ---- 起動時 ----

test("起動時: yazipane.exe からの警告を左ペインでだけ通知する", function()
	local env = { YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left", YAZIPANE_WARNINGS = "yazi.toml を読めません" }
	local ctx = load { env = env }
	eq(ctx.notes[1], "warn:yazi.toml を読めません")
	env.YAZIPANE_SIDE = "right"
	ctx = load { env = env }
	eq(#ctx.notes, 0, "右ペインでは通知しない")
end)

test("起動時: 反対ペインに今のフォルダを知らせ、問い合わせる", function()
	local ctx = yazipane()
	eq(pubs(ctx, "yazipane-cwd")[1].value, "C:\\work", "今のフォルダ")
	eq(#pubs(ctx, "yazipane-hello"), 1, "問い合わせ")
end)

test("古い通知と別の問い合わせへの応答は転送先に使わない", function()
	local ctx = yazipane { no_peer_response = true, hovered = file("a.txt"), on_sleep = function(c)
		c.remote["yazipane-cwd"]("C:\\old")
		c.remote["yazipane-response"]({ id = c.state.peer_request - 1, cwd = "C:\\old" })
	end }
	ctx.run("copy-now")
	eq(#ctx.commands, 0, "古いパスで実行しない")
	eq(ctx.notes[#ctx.notes], "error:反対ペインから応答がありません。起動を待って再試行し、続く場合は yazipane を起動し直してください")
end)

test("反対ペインの返事が 0.5 秒より遅れても待って使う", function()
	local sleeps = 0
	local ctx = yazipane { no_peer_response = true, hovered = file("a.txt"), on_sleep = function(c)
		sleeps = sleeps + 1
		-- 1 回 0.025 秒なので、30 回目は約 0.75 秒後（以前の上限 0.5 秒を超える）
		if sleeps == 30 then c.remote["yazipane-response"]({ id = c.state.peer_request, cwd = "D:\\slow" }) end
	end }
	ctx.run("copy-now")
	eq(ctx.commands[2], "--transfer copy D:\\slow C:\\work\\a.txt")
end)

test("2 ペイン: 古い応答の後に今回の応答を配送する", function()
	local queue, panes = {}, {}
	local function send(sender, peer, kind, value)
		queue[#queue + 1] = { peer = peer, kind = kind, value = value }
	end
	local function deliver(message)
		local pane = panes[message.peer]
		local callback = pane and pane.remote[message.kind]
		if callback then pane.with_context(function() callback(message.value) end) end
	end
	local function sleep(c)
		if not c.injected then
			c.injected = true
			deliver({ peer = 1, kind = "yazipane-response", value = { id = c.state.peer_request - 1, cwd = "C:\\old" } })
		end
		while #queue > 0 do deliver(table.remove(queue, 1)) end
	end
	panes[1] = load { cwd = "C:\\work", hovered = file("a.txt"), no_peer_response = true, send = send, on_sleep = sleep,
		env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "2", YAZIPANE_SIDE = "left" } }
	panes[2] = load { cwd = "D:\\new", no_peer_response = true, send = send,
		env = { YAZIPANE_EXE = "yazipane.exe", YAZIPANE_PEER = "1", YAZIPANE_SIDE = "right" } }
	queue = {}
	panes[1].run("copy-now")
	eq(panes[1].commands[2], "--transfer copy D:\\new C:\\work\\a.txt", "今回の応答を使う")
end)

-- ---- Alt+C の一覧（yazipane-report） ----

--- 描画の部品の偽物。種類・中身・スタイル・範囲を記録するだけ。
local function ui_node(kind, value)
	local n = { kind = kind, value = value }
	function n:style(s) self.st = s return self end
	function n:area(r) self.rect = r return self end
	function n:type(t) self.border_type = t return self end
	function n:align(a) self.aligned = a return self end
	return n
end

--- yazipane-report を読み込む。keys は ya.which が順に返す番号（nil でキャンセル）。
--- 描画の中で require されたら失敗させる（本物の yazi では一覧を出せず、確認の画面になってしまったため）。
local function report(opts)
	opts = opts or {}
	local ctx = { state = {}, keys = opts.keys or {} }
	ya = {
		sync = function(f) return function(...) return f(ctx.state, ...) end end,
		which = function(args) ctx.which = args return table.remove(ctx.keys, 1) end,
		confirm = function(args) ctx.confirm = args return true end,
	}
	ui = {
		render = function() end,
		Style = function() return {} end,
		Rect = function(r) return r end,
		Edge = { ALL = 15 },
		Align = { LEFT = "left" },
		Border = setmetatable({ ROUNDED = 3 }, { __call = function(_, e) return ui_node("border", e) end }),
		Clear = function(r) return ui_node("clear", r) end,
		Line = function(s) return ui_node("line", s) end,
		Text = function(s) return ui_node("text", s) end,
	}
	th = nil
	Modal = nil
	if not opts.no_modal then
		Modal = {
			children_add = function(_, component) ctx.modal = component return 1 end,
			children_remove = function(_, id) ctx.removed = id end,
		}
	end
	package.loaded["yazipane-picker"] = nil
	package.preload["yazipane-picker"] = function() error("描画の中で別のプラグインを require しない") end
	local R = dofile((PLUGIN:gsub("yazipane%.yazi[/\\]main%.lua$", "yazipane-report.yazi/main.lua")))
	ctx.view = function(lines, options) return R.view(lines, options) end
	--- 今の状態を area に描いたときの、本文の行（文字列）と見出し
	ctx.draw = function(area)
		local drawn = ctx.modal:new(area):redraw()
		local text, title
		for _, e in ipairs(drawn) do
			if e.kind == "text" and type(e.value) == "table" then text = e.value end
			if e.kind == "text" and type(e.value) == "string" then title = e.value end
		end
		local rows = {}
		for i, l in ipairs(text or {}) do rows[i] = l.value end
		return rows, title
	end
	return ctx
end

local function lines_of(n)
	local list = {}
	for i = 1, n do list[i] = "行" .. i end
	return list
end

test("Alt+C の一覧: S で選択し、Esc / Enter では選択しない。どちらでも一覧を片付ける", function()
	local ctx = report { keys = { 5 } }
	eq(ctx.view(lines_of(3)), true, "S")
	eq(ctx.removed, 1, "一覧を削除")
	ctx = report { keys = { 6 } }
	eq(ctx.view(lines_of(3)), false, "Enter")
	ctx = report { keys = {} }
	eq(ctx.view(lines_of(3)), false, "Esc")
	eq(ctx.removed, 1, "キャンセルでも一覧を削除")
end)

test("Alt+C の一覧: 見出しと操作の説明を出し、収まらない分は ↓ / PageDown で送る", function()
	-- 高さ 6 の場所 = 枠 2 行 + 説明 1 行 + 本文 3 行
	local area = { x = 0, y = 0, w = 40, h = 6 }
	local ctx = report { keys = { 2, 2 } }
	local shown
	ui.render = function() if ctx.modal then shown = { ctx.draw(area) } end end
	ctx.view(lines_of(10))
	local rows, title = table.unpack(shown)
	eq(title, " 左右の違い ", "見出し")
	eq(rows[1]:match("^↑↓") ~= nil, true, "1 行目は操作の説明")
	eq(table.concat(rows, ",", 2), "行3,行4,行5", "↓ 2 回で 2 行送る")

	ctx = report { keys = { 4, 4 } }
	ui.render = function() if ctx.modal then shown = { ctx.draw(area) } end end
	ctx.view(lines_of(10))
	eq(table.concat(shown[1], ",", 2), "行8,行9,行10", "PageDown は最後の行が見える所で止まる")
end)

test("Alt+C の一覧: ↑ は先頭より前へ戻らない", function()
	local area = { x = 0, y = 0, w = 40, h = 6 }
	local ctx = report { keys = { 1, 2, 1, 1 } }
	local rows
	ui.render = function() if ctx.modal then rows = ctx.draw(area) end end
	ctx.view(lines_of(10))
	eq(table.concat(rows, ",", 2), "行1,行2,行3", "先頭")
end)

test("Alt+C の一覧: Tab で分類を切り替えて選択する", function()
	local ctx = report { keys = { 7, 5 } }
	local shown
	ui.render = function() if ctx.modal then shown = { ctx.draw({ x = 0, y = 0, w = 60, h = 6 }) } end end
	local selected, group = ctx.view({ "全件" }, { groups = {
		{ name = "すべて", lines = { "全件" } }, { name = "左のみ", lines = { "左のみの項目" } },
	} })
	eq(selected, true)
	eq(group, 2)
	eq(shown[1][2], "左のみの項目")
	assert(shown[1][1]:find("左のみ", 1, true))
end)

test("Alt+C の一覧: 現在行を Enter で返す", function()
	local ctx = report { keys = { 2, 6 } }
	local selected, group, cursor = ctx.view(lines_of(3), { navigation = true })
	eq(selected, false)
	eq(group, 1)
	eq(cursor, 2)
end)

test("Alt+C の一覧: 独自の一覧を出せないときは確認の画面で全部を見せる", function()
	local ctx = report { no_modal = true }
	ctx.view({ "a", "b" })
	eq(ctx.confirm.title, "左右の違い", "題名")
	eq(ctx.confirm.body.aligned, "left", "行頭をそろえるため左寄せ")
end)

test("Alt+C の一覧: 確認の画面ではなく独自の一覧を出す", function()
	local ctx = report { keys = {} }
	ctx.view({ "a" })
	eq(ctx.confirm, nil, "確認の画面は出さない")
	eq(ctx.removed, 1, "独自の一覧を出して片付けた")
end)

T.finish()
