--- yazipane: 左右 2 つの yazi を DDS で連携させるプラグイン
---
--- 各 yazi は環境変数 YAZIPANE_PEER に相手のクライアント ID を受け取り、
--- 自分のカレントディレクトリを相手に通知し続ける。
--- Windows との連携（右クリックメニュー、クリップボード、コピー / 移動、ドライブ、エクスプローラー）は
--- yazipane.exe のサブコマンドに任せ、結果を標準出力と終了コードで受け取る。
---
--- 節の並び:
---   1. 環境と共通の関数
---   2. yazi の状態の読み書き（sync context）
---   3. cd のたびの処理（反対ペインへの通知、前回のフォルダの記録、空き容量）
---   4. 列の表示（1 画面 / 2 画面、プレビュー列）
---   5. 反対ペインとの連携
---   6. Windows との連携
---   7. キーの一覧
---   8. setup / entry

-- ==== 1. 環境と共通の関数 ====

-- yazi に渡すプラグイン本体（setup / entry は節 8。init.lua が cache_file_area を呼ぶため先に用意する）
local M = {}

local PEER = tonumber(os.getenv("YAZIPANE_PEER") or "")
local EXE = os.getenv("YAZIPANE_EXE")
local HAS_EXE = EXE ~= nil and EXE ~= ""
local SIDE = os.getenv("YAZIPANE_SIDE")
local STATE_DIR = os.getenv("YAZIPANE_STATE_DIR")
local PANE_ID = os.getenv("YAZIPANE_PANE_ID")
local SHELL = os.getenv("YAZIPANE_SHELL")
local USER_CONFIG = os.getenv("YAZIPANE_USER_CONFIG_HOME") or ""

-- このペインのエディタやシェルの中から起動された yazi か。環境変数を引き継ぐので、そのままだとペインの yazi に
-- 成り代わり、q で反対ペインを終了させるなどしてしまう。連携せず、ただの yazi として動かす。
-- YAZI_ID は yazi が子プロセスに渡すもの。ペインの yazi には wezterm.lua が空で渡す
-- （yazi が自分に設定した値は、起動時の環境を読む os.getenv からは見えない）。
local NESTED = PANE_ID ~= nil and (os.getenv("YAZI_ID") or "") ~= ""
M.nested = NESTED
if NESTED then
	PEER, SIDE, STATE_DIR, PANE_ID = nil, nil, nil, nil
end

-- セッションとペインごとに別ファイルへ書き、他のプロセスとの競合を避ける。
local DEBUG = os.getenv("YAZIPANE_DEBUG") == "1"
local LOG_DIR = os.getenv("YAZIPANE_LOG_DIR")
local function dbg(msg)
	if not (DEBUG and LOG_DIR and SIDE) then
		return
	end
	local f = io.open(LOG_DIR .. "\\plugin-" .. SIDE .. ".log", "a")
	if f then
		f:write(tostring(os.date("%H:%M:%S ")), tostring(SIDE), " ", msg, "\n")
		f:close()
	end
end

local function notify(msg, level, timeout)
	ya.notify { title = "yazipane", content = msg, timeout = timeout or 3, level = level or "info" }
end

--- yazipane.exe が使えるか。使えなければ通知して false。
local function require_exe()
	if not HAS_EXE then
		notify("YAZIPANE_EXE が設定されていません", "error")
	end
	return HAS_EXE
end

--- yazipane.exe を呼び、終了コード・標準出力（末尾の空白を除く）・標準エラー出力を返す。
--- 起動できなければ nil とエラーの説明を返す。
local function run_exe(args)
	local out, err = Command(EXE):arg(args):stdout(Command.PIPED):stderr(Command.PIPED):output()
	if not out then
		return nil, tostring(err)
	end
	return out.status.code, out.stdout:gsub("%s+$", ""), out.stderr
end

--- run_exe が失敗したときの理由（起動できなかった説明か、標準エラー出力）
local function failure(code, out, err)
	return tostring(code and err or out)
end

-- 引数で渡すパスの合計の上限（バイト）。Windows のコマンドラインは約 32,000 文字までなので、余裕を見て半分にする
local MAX_PATH_ARGS = 16 * 1024

--- args の後ろに paths を足して yazipane.exe を呼ぶ。戻り値は run_exe と同じ。
--- 多くて引数に収まらないときは標準入力で渡す（1 行に 1 つ、最後は空行。internal/commands/stdinpaths.go）。
local function run_exe_with_paths(args, paths)
	local list, size = { table.unpack(args) }, 0
	for _, p in ipairs(paths) do
		list[#list + 1] = p
		size = size + #p + 3 -- 区切りの空白と引用符
	end
	if size <= MAX_PATH_ARGS then
		return run_exe(list)
	end

	list = { table.unpack(args) }
	list[#list + 1] = "--paths-from-stdin"
	local child, err = Command(EXE):arg(list):stdin(Command.PIPED):stdout(Command.PIPED):stderr(Command.PIPED):spawn()
	if not child then
		return nil, tostring(err)
	end
	local ok, write_err = child:write_all(table.concat(paths, "\n") .. "\n\n")
	if not ok then
		child:start_kill()
		return nil, tostring(write_err)
	end
	local out, wait_err = child:wait_with_output()
	if not out then
		return nil, tostring(wait_err)
	end
	return out.status.code, out.stdout:gsub("%s+$", ""), out.stderr
end

--- yazipane.exe --transfer / --paste が返す件数（"できた件数 スキップした件数 失敗した件数"）を読む
local function parse_counts(s)
	local done, skipped, errors = (s or ""):match("(%d+) (%d+) (%d+)")
	return tonumber(done) or 0, tonumber(skipped) or 0, tonumber(errors) or 0
end

--- コピー / 移動 / 貼り付けの結果を通知する。
--- 終了コード 0 = 完了 / 4 = 途中で中止 / 5 = 対象が無い / 6 = 途中で失敗 / それ以外 = 失敗。what は「反対ペインへコピー」など。
--- 実行できたら true。
local function notify_result(what, code, out, err)
	if code == 0 or code == 4 or code == 6 then
		local done, skipped, errors = parse_counts(out)
		local notes = {}
		if skipped > 0 then
			notes[#notes + 1] = string.format("%d 件はスキップ", skipped)
		end
		if errors > 0 then
			notes[#notes + 1] = string.format("%d 件は失敗", errors)
		end
		local note = #notes > 0 and ("（" .. table.concat(notes, "、") .. "）") or ""
		if code == 6 then
			notify(string.format("%sは途中で失敗しました（%d 件は完了）%s", what, done, note), "error")
		elseif code == 4 then
			notify(string.format("%sを中止しました（%d 件は完了）%s", what, done, note), "warn")
		elseif done == 0 then
			notify(string.format("%sしたものはありません%s", what, note), errors > 0 and "error" or "warn")
		else
			notify(string.format("%d 件を%sしました%s", done, what, note), errors > 0 and "warn" or "info")
		end
		return code == 0
	elseif code == 5 then
		notify(err, "warn")
	else
		notify(what .. "できません: " .. failure(code, out, err), "error")
	end
	return false
end

local function drive_root(path)
	return path:match("^(%a:\\)")
end

-- 反対ペインへ送る（sync context 用）。
-- 相手がまだ接続していない / 既に終了していることがあるので、送れなくてもエラーにしない。
local function pub(kind, value)
	if PEER then
		pcall(ps.pub_to, PEER, kind, value)
	end
end

-- ==== 2. yazi の状態の読み書き（sync context） ====

local get_cwd = ya.sync(function() return tostring(cx.active.current.cwd) end)

-- カーソル位置の項目のパス（無ければ nil）
local get_hovered = ya.sync(function()
	local h = cx.active.current.hovered
	return h and tostring(h.url) or nil
end)

-- カーソル位置がディレクトリならそのパスを返す
local get_hovered_dir = ya.sync(function()
	local h = cx.active.current.hovered
	if h and h.cha.is_dir then
		return tostring(h.url)
	end
end)

-- yazi と同じ考え方の対象（選択があれば選択、無ければカーソル位置）
local get_targets = ya.sync(function()
	local tab = cx.active
	local paths = {}
	for _, file in pairs(tab.selected) do
		paths[#paths + 1] = tostring(file.url)
	end
	if #paths == 0 and tab.current.hovered then
		paths[1] = tostring(tab.current.hovered.url)
	end
	return paths
end)

-- ファイル一覧の列の左上のセル位置（init.lua のマウス処理が、クリックのたびに覚え直す）。
-- Shift+F10 のときはマウスを動かさないため、カーソル位置のファイルの上にメニューを出すのに使う。
local last_file_area

--- init.lua から呼ばれる（sync context の外）。セルの座標だけなので直接代入してよい。
function M.cache_file_area(x, y)
	last_file_area = { x = x, y = y }
end

--- カーソル位置のファイルの、ペイン内でのセル位置（列, 行）。
--- クリックを一度もしていない・内部フィールドが読めない版では nil。
local get_hover_cell = ya.sync(function()
	if not last_file_area then
		return nil
	end
	local cur = cx.active.current
	local offset, cursor = cur.offset, cur.cursor
	if not (offset and cursor) then
		return nil
	end
	return { col = last_file_area.x + 2, row = last_file_area.y + (cursor - offset) }
end)

--- 右クリックメニューの対象を決める（エクスプローラーと同じ考え方）。
--- カーソル位置が選択に含まれていれば選択全体、含まれていなければ選択を解除してカーソル位置だけ。
--- Windows のメニューは 1 つのフォルダの中身にしか出せないので、カーソル位置と同じフォルダのものだけに絞る。
--- 戻り値: { paths = 対象のパス一覧, skipped = 別のフォルダにあるため外した件数 }
local get_menu_targets = ya.sync(function()
	local tab = cx.active
	local hovered = tab.current.hovered
	local selected = {}
	for _, file in pairs(tab.selected) do
		selected[#selected + 1] = file.url
	end
	if not hovered then
		local paths = {}
		for _, u in ipairs(selected) do
			paths[#paths + 1] = tostring(u)
		end
		return { paths = paths, skipped = 0 }
	end

	local h = tostring(hovered.url)
	local in_selection = false
	for _, u in ipairs(selected) do
		if tostring(u) == h then
			in_selection = true
			break
		end
	end
	if not in_selection then
		if #selected > 0 then
			ya.emit("escape", { select = true })
		end
		return { paths = { h }, skipped = 0 }
	end

	local parent = tostring(hovered.url.parent)
	local paths, skipped = {}, 0
	for _, u in ipairs(selected) do
		if tostring(u.parent) == parent then
			paths[#paths + 1] = tostring(u)
		else
			skipped = skipped + 1
		end
	end
	return { paths = paths, skipped = skipped }
end)

-- 今のフォルダの項目（表示中のもの）の名前・URL・ディレクトリか・更新日時
local get_current_files = ya.sync(function()
	local list = {}
	for _, f in ipairs(cx.active.current.files) do
		list[#list + 1] = { name = f.name, url = tostring(f.url), is_dir = f.cha.is_dir, mtime = f.cha.mtime }
	end
	return list
end)

local clear_selection = ya.sync(function() ya.emit("escape", { select = true }) end)

-- urls だけを選択した状態にする（toggle は URL を取らないので、カーソルを移しながら選択し、最後にカーソルを戻す）
local select_only = ya.sync(function(_, urls)
	local h = cx.active.current.hovered
	local back = h and tostring(h.url)
	ya.emit("escape", { select = true })
	for _, u in ipairs(urls) do
		ya.emit("reveal", { u })
		ya.emit("toggle", { state = "on" })
	end
	if back then
		ya.emit("reveal", { back })
	end
end)

local function show_operation_details(out, can_select)
	local lines, paths, visible = {}, {}, {}
	if can_select then
		for _, f in ipairs(get_current_files()) do visible[f.url] = true end
	end
	for state, encoded in (out or ""):gmatch("\n(%a+) ([%da-f]+)") do
		local path = encoded:gsub("(%x%x)", function(pair) return string.char(tonumber(pair, 16)) end)
		local label = ({ skipped = "スキップ", error = "失敗", pending = "未処理" })[state]
		if label then
			lines[#lines + 1] = label .. "  " .. path
			if can_select and state ~= "skipped" and visible[path] then paths[#paths + 1] = path end
		end
	end
	if #lines == 0 then return false end
	local hint = can_select and "↑↓: 移動  S: 失敗・未処理を選択  Esc: 閉じる" or "↑↓: 移動  Enter / Esc: 閉じる"
	if require("yazipane-report").view(lines, { title = "コピー・移動の結果", hint = hint }) and #paths > 0 then
		select_only(paths)
		return true
	end
	return false
end

-- ドラッグ中は yazi から drag イベントが続けて届くので、1 回だけ開始する
local begin_drag = ya.sync(function(state)
	if state.dragging then
		return false
	end
	state.dragging = true
	return true
end)
local end_drag = ya.sync(function(state) state.dragging = false end)

-- 反対ペインのカレントディレクトリ（最後に通知されたもの / 問い合わせへの返事）
local get_fresh_peer_cwd = ya.sync(function(state) return state.peer_cwd_fresh end)

-- 反対ペインに今のディレクトリを問い合わせる（識別子付きの返事を待つ）
local request_peer_cwd = ya.sync(function(state)
	state.peer_cwd_fresh = nil
	state.peer_request = (state.peer_request or 0) + 1
	pub("yazipane-request", state.peer_request)
end)

local send_push = ya.sync(function() pub("yazipane-cd", tostring(cx.active.current.cwd)) end)
local send_cd = ya.sync(function(_, url) pub("yazipane-cd", url) end)

-- 表示中の項目だけに移動する。隠し項目や削除された項目で別フォルダへ移らない。
local function reveal_visible_now(cwd, path)
	if tostring(cx.active.current.cwd) ~= cwd then return false end
	for _, f in ipairs(cx.active.current.files) do
		if tostring(f.url) == path then
			ya.emit("reveal", { path })
			return true
		end
	end
	return false
end
local reveal_visible = ya.sync(function(_, cwd, path) return reveal_visible_now(cwd, path) end)

local request_peer_reveal = ya.sync(function(state, cwd, path)
	state.reveal_request = (state.reveal_request or 0) + 1
	state.reveal_response = nil
	pub("yazipane-reveal", { id = state.reveal_request, cwd = cwd, path = path })
end)
local get_reveal_response = ya.sync(function(state) return state.reveal_response end)

-- ==== 3. cd のたびの処理 ====

local plugin_state -- setup で受け取るプラグインの状態（sync context から使う）

-- sync context 用
local function publish_cwd()
	if cx and cx.active then
		pub("yazipane-cwd", tostring(cx.active.current.cwd))
	end
end

-- 次回起動時に同じフォルダを開けるよう、今のフォルダを記録する（ウィンドウを閉じて終了しても残るよう、移動のたびに書く）
local function save_cwd()
	if not (STATE_DIR and SIDE and cx and cx.active) then
		return
	end
	local f = io.open(STATE_DIR .. "\\last-" .. SIDE .. ".txt", "w")
	if f then
		f:write(tostring(cx.active.current.cwd))
		f:close()
	end
end

-- ステータスバーのドライブの空き容量は yazipane.exe --free で取る。
-- cd のたびに起動しないよう、ドライブごとに FREE_TTL 秒だけ覚えておく。
local FREE_TTL = 10

-- sync context 用: 今のドライブの空き容量が古ければ、取り直しを依頼する（plugin yazipane free）。
-- 取り直しが終わるまでの間に cd が続いても何度も依頼しないよう、依頼した時刻も覚えておく。
local function request_free()
	if not (plugin_state and HAS_EXE and cx and cx.active) then
		return
	end
	local root = drive_root(tostring(cx.active.current.cwd))
	if not root then
		return
	end
	local now = os.time()
	local cached = plugin_state.free[root]
	local requested = plugin_state.free_requested[root]
	if (cached and now - cached.time < FREE_TTL) or (requested and now - requested < FREE_TTL) then
		return
	end
	plugin_state.free_requested[root] = now
	ya.emit("plugin", { "yazipane", "free" })
end

local set_free = ya.sync(function(state, root, text)
	state.free[root] = { text = text, time = os.time() }
	ui.render()
end)

local function on_cd()
	publish_cwd()
	pcall(save_cwd)
	pcall(request_free)
end

-- ==== 4. 列の表示 ====

-- 1 画面のときに使う、普段の yazi の列の比率（yazipane.exe が普段の yazi.toml から読み取って渡す）
local NATIVE = {}
for n in (os.getenv("YAZIPANE_NATIVE_RATIO") or "1,4,3"):gmatch("%d+") do
	NATIVE[#NATIVE + 1] = tonumber(n)
end
if #NATIVE ~= 3 then
	NATIVE = { 1, 4, 3 }
end

local function suspend_max_preview(state)
	if not state.full_preview then return end
	rt.mgr.ratio = state.full_preview_ratio
	ya.emit("app:resize", {})
end

local function resume_max_preview(state)
	if not state.full_preview then return end
	local r = rt.mgr.ratio
	state.full_preview_ratio = { r[1], r[2], r[3] }
	rt.mgr.ratio = { r[1], r[2], 9999 }
	ya.emit("app:resize", {})
end

local function end_max_preview(state)
	if not state.full_preview then return end
	suspend_max_preview(state)
	state.full_preview = false
	state.full_preview_ratio = nil
	state.zoomed = state.preview_was_zoomed
	state.preview_was_zoomed = nil
end

--- プレビューの最大化を切り替え、ペインも最大化する / 戻すよう WezTerm に知らせる（F3）。
--- WezTerm のキーにすると、yazi が前面かを前面のプロセスで見分けることになるが、その情報は古いことがあり、
--- yazi だけが切り替わって 1 画面のまま残る。Tab と同じく yazi のキーで受ければ、状態を持つのは yazi だけで済む。
local toggle_max_preview = ya.sync(function(state)
	local value
	if state.full_preview then
		end_max_preview(state)
		value = "b2Zm" -- off
	else
		state.preview_was_zoomed = state.zoomed
		state.zoomed = true
		state.full_preview = true
		resume_max_preview(state)
		-- 途中で 2 画面に戻すと on が続くので、変化として届くよう値を毎回変える（on0 / on1）
		state.preview_flag = not state.preview_flag
		value = state.preview_flag and "b24x" or "b24w"
	end
	local r = rt.mgr.ratio
	dbg(string.format("preview-max %s -> ratio %s,%s,%s", state.full_preview and "on" or "off", r[1], r[2], r[3]))
	if not NESTED then
		io.stdout:write("\27]1337;SetUserVar=yazipane_preview=" .. value .. "\7")
		io.stdout:flush()
	end
end)

--- 今の表示のプレビュー列（右の列）を表示/非表示にする（sync context）。hide が nil なら反転する。
local function apply_preview(state, hide)
	local r = rt.mgr.ratio
	local single = state.layout == "single"
	if hide == nil then
		hide = r[3] ~= 0
	end
	if hide then
		if r[3] ~= 0 and not single then
			state.preview_ratio = r[3]
		end
		rt.mgr.ratio = { r[1], r[2], 0 }
	else
		-- 1 画面のときは普段の比率、2 画面のときは隠す前の比率に戻す
		rt.mgr.ratio = { r[1], r[2], single and NATIVE[3] or (state.preview_ratio or 2) }
	end
	ya.emit("app:resize", {})
	return hide
end

--- 反対ペインから届いた切り替え。
--- 1 画面のときは今の表示を変えず、2 画面に戻ったときの比率だけを合わせる。
local function apply_remote_preview(state, hide)
	suspend_max_preview(state)
	if state.layout ~= "single" then
		apply_preview(state, hide)
	else
		local d = state.dual_ratio
		if d then
			if hide then
				if d[3] ~= 0 then state.preview_ratio = d[3] end
				d[3] = 0
			else
				d[3] = state.preview_ratio or 2
			end
		end
	end
	resume_max_preview(state)
end

--- 普段の 3 列表示（"single"）か 2 画面用の表示（"dual"）にする（sync context）。
--- mode が "toggle" なら反転する。切り替えた後の表示を返し、mode が不正なら nil。
local function apply_layout(state, mode)
	local r = rt.mgr.ratio
	if mode == "toggle" then
		mode = state.layout == "single" and "dual" or "single"
	end
	if mode == "single" then
		if state.layout ~= "single" then
			state.dual_ratio = { r[1], r[2], r[3] }
		end
		state.layout = "single"
		rt.mgr.ratio = { NATIVE[1], NATIVE[2], NATIVE[3] }
	elseif mode == "dual" then
		if state.layout == "single" and state.dual_ratio then
			rt.mgr.ratio = state.dual_ratio
		end
		state.layout = "dual"
	else
		return nil
	end
	return mode
end

-- Alt+L で選んだ列の表示を次回起動時に復元するためのファイル（Alt+L はペインごとなので左右で別）
local function layout_file()
	return STATE_DIR and SIDE and (STATE_DIR .. "\\layout-" .. SIDE .. ".txt")
end

local function save_layout(mode)
	local path = layout_file()
	local f = path and io.open(path, "w")
	if f then
		f:write(mode)
		f:close()
	end
end

--- 前回 Alt+L で 3 列表示にして終了していれば、3 列表示で起動する（setup から restore_preview の後に呼ぶ）
local function restore_layout(state)
	local path = layout_file()
	local f = path and io.open(path, "r")
	if not f then
		return
	end
	local saved = f:read("l")
	f:close()
	if saved == "single" then
		apply_layout(state, "single")
	end
end

--- layout-single / layout-dual: WezTerm でペインをズームした / 戻したときの通知
--- layout-toggle: Alt+L
--- ズーム中の列の切り替えは 2 画面用の設定に保存しない。
local set_layout = ya.sync(function(state, action)
	if action == "single" or action == "dual" then
		end_max_preview(state)
	else
		suspend_max_preview(state)
	end
	if action == "single" then
		state.zoomed = true
	elseif action == "dual" then
		state.zoomed = false
	end
	local mode = apply_layout(state, action)
	if not mode then
		resume_max_preview(state)
		return
	end
	if not state.zoomed then
		pcall(save_layout, mode)
	end
	local a = rt.mgr.ratio
	dbg(string.format("layout %s -> ratio %s,%s,%s", mode, a[1], a[2], a[3]))
	resume_max_preview(state)
	ya.emit("app:resize", {})
end)

-- 2 画面のときのプレビュー列の表示 / 非表示を次回起動時に復元するためのファイル（左右で共通）。
-- ウィンドウを閉じて終了しても残るよう、終了時ではなく切り替えのたびに書く。
local function preview_file()
	return STATE_DIR and (STATE_DIR .. "\\preview.txt")
end

local function save_preview(hide)
	local path = preview_file()
	local f = path and io.open(path, "w")
	if f then
		f:write(hide and "hidden" or "shown")
		f:close()
	end
end

--- 前回プレビュー列を隠して終了していれば、起動時の比率で隠す（setup から呼ぶ。2 画面の表示で起動する前提）
local function restore_preview(state)
	local path = preview_file()
	local f = path and io.open(path, "r")
	if not f then
		return
	end
	local saved = f:read("l")
	f:close()
	if saved ~= "hidden" then
		return
	end
	local r = rt.mgr.ratio
	if r[3] ~= 0 then
		state.preview_ratio = r[3]
	end
	rt.mgr.ratio = { r[1], r[2], 0 }
end

-- 自分のペインを切り替え、2 画面のときは反対ペインも同じ状態にそろえる
-- （1 画面のときは見えているペインだけの話なので、反対ペインには伝えず、保存もしない）
local toggle_preview = ya.sync(function(state)
	suspend_max_preview(state)
	local hide = apply_preview(state, nil)
	if state.layout ~= "single" and not state.zoomed then
		pub("yazipane-preview", hide)
		pcall(save_preview, hide)
	end
	resume_max_preview(state)
end)

-- ==== 5. 反対ペインとの連携 ====

-- 反対ペインの返事を待つ上限（秒）と確かめる間隔。普段は数十ミリ秒で返るが、マシンが重いと
-- 0.5 秒では足りず、応答なしとして F5 / F6 などを中止していた。返事が来ればすぐ戻るので、長くしても普段は遅くならない。
local PEER_WAIT, PEER_POLL = 2, 0.025

--- 反対ペインの返事を待つ。get が nil 以外を返したらその値、上限までに来なければ nil。
local function wait_peer(get)
	for _ = 1, math.ceil(PEER_WAIT / PEER_POLL) do
		ya.sleep(PEER_POLL)
		local value = get()
		if value ~= nil then
			return value
		end
	end
	return nil
end

local send_quit = ya.sync(function() pub("yazipane-quit", true) end)
local is_quit_accepted = ya.sync(function(state) return state.quit_accepted end)
-- 実行中のタスクがあると yazi が終了を確認し、取り消せる。もう一度終了できるよう、覚えたことを消す
local reset_quit = ya.sync(function(state) state.quit_accepted, state.quitting = nil, nil end)

--- 片方だけ終了すると半分の画面が残るので、反対ペインにも終了を伝えてから自分も終了する（q / Alt+R）。
--- yazi 同士の通信は 1 つの yazi が中継していて、それが終了すると（Alt+R の直後など）、残りがつなぎ直すまでの
--- 1 秒前後は送ったものが黙って捨てられる。返事が来るまで送り直し、来なければ相手はいないとみなす。
local QUIT_WAIT, QUIT_RESEND = 3, 0.25
local function quit_both()
	if PEER then
		reset_quit()
		local resend = math.ceil(QUIT_RESEND / PEER_POLL)
		for i = 0, math.ceil(QUIT_WAIT / PEER_POLL) - 1 do
			if i % resend == 0 then
				send_quit()
			end
			ya.sleep(PEER_POLL)
			if is_quit_accepted() then
				break
			end
		end
	end
	ya.emit("quit", {})
end

--- 反対ペインから終了を伝えられたとき。このペインが中継役だと、すぐ終了すると返事が届かないので少し待つ。
local function quit_by_peer()
	ya.sleep(0.1)
	reset_quit()
	ya.emit("quit", {})
end

-- 相手のカレントディレクトリを取得する。
-- yazi のタブ切り替えなどで通知が漏れても正しい場所を使えるよう、毎回問い合わせて返事を待つ。
-- 返事が来なければ操作を中止する（最後の通知は古い可能性がある）。
local function peer_cwd()
	request_peer_cwd()
	return wait_peer(function() return get_fresh_peer_cwd() or nil end)
end

--- 反対ペインの場所。分からなければ通知して nil。
--- allow_same でなければ、こちらと同じ場所のときも通知して nil。
local function peer_dest(allow_same)
	local dest = peer_cwd()
	if not dest then
		notify("反対ペインから応答がありません。起動を待って再試行し、続く場合は yazipane を起動し直してください", "error", 8)
		return nil
	end
	if not allow_same then
		if dest == get_cwd() then
			notify("両方のペインが同じディレクトリです", "warn")
			return nil
		end
		local code, out, err = run_exe({ "--same-dir", dest, get_cwd() })
		if code ~= 0 then
			notify("フォルダを比較できません: " .. failure(code, out, err), "error")
			return nil
		end
		if out == "1" then
			notify("両方のペインが同じディレクトリです", "warn")
			return nil
		end
	end
	return dest
end

-- こちらを反対ペインと同じフォルダにする（Alt+O）
local function pull()
	local dest = peer_dest(true)
	if dest then
		ya.emit("cd", { dest, raw = true })
	end
end

-- 左右のディレクトリを入れ替える（Alt+S）
local function swap()
	local dest = peer_dest(true)
	if not dest or dest == get_cwd() then
		return
	end
	send_push()
	ya.emit("cd", { dest, raw = true })
end

-- WezTerm に、反対のペインへ移るよう知らせる（Tab）。移動は wezterm.lua の user-var-changed が行う。
-- WezTerm のキーにすると、エディタや入力欄の Tab まで奪ってしまうため、一覧のキーとして受け取って知らせる。
-- 同じ値を続けて送っても変化として届くよう、値（base64 の "0" / "1"）を毎回変える。
local switch_pane = ya.sync(function(state)
	state.switch_flag = not state.switch_flag
	io.stdout:write("\27]1337;SetUserVar=yazipane_switch=" .. (state.switch_flag and "MQ==" or "MA==") .. "\7")
	io.stdout:flush()
end)

-- カーソル位置がフォルダなら入り、それ以外は yazi の open に任せる（Enter）。
-- 選択中・範囲選択中は、選択した項目を開く yazi の動作を変えない。
local enter_or_open = ya.sync(function()
	local tab = cx.active
	local h = tab.current.hovered
	if h and h.cha.is_dir and #tab.selected == 0 and tab.mode.is_normal then
		ya.emit("enter", {})
	else
		ya.emit("open", {})
	end
end)

-- カーソル位置のディレクトリを反対ペインで開く（Alt+I）
local function open_in_peer()
	local dir = get_hovered_dir()
	if not dir then
		return notify("ディレクトリにカーソルを合わせてください", "warn")
	end
	send_cd(dir)
end

--- 今の左右のフォルダ。分からなければ通知して nil。
local function side_dirs()
	if not require_exe() then
		return
	end
	local peer = peer_dest(true)
	if not peer then
		return
	end
	if SIDE ~= "left" and SIDE ~= "right" then
		return notify("ペインの位置が分かりません", "error")
	end
	local current = get_cwd()
	local left, right = current, peer
	if SIDE == "right" then
		left, right = peer, current
	end
	return left, right
end

-- 左右の順序を保ち、同じフォルダで別のウィンドウを開く。
local function new_window()
	local left, right = side_dirs()
	if not left then
		return
	end
	local code, out, err = run_exe({ "--new-window", left, right })
	if code ~= 0 then
		notify("新しいウィンドウを起動できません: " .. failure(code, out, err), "error")
	end
end

-- 設定の変更を反映する（Alt+R）。yazi は設定を読み直せないので、同じフォルダで開き直す（起動時に設定を組み立て直す）。
-- 新しいウィンドウが出たことを確かめてから古いほうを閉じる。待っている間にもう一度押されても、2 つ目は開かない。
local is_restarting = ya.sync(function(state) return state.restarting end)
local set_restarting = ya.sync(function(state, value) state.restarting = value end)
local function restart()
	if is_restarting() then
		return
	end
	local left, right = side_dirs()
	if not left then
		return
	end
	set_restarting(true)	notify("設定を読み直すため、開き直しています…")
	local code, out, err = run_exe({ "--restart", left, right })
	set_restarting(false)
	if code ~= 0 then
		return notify("開き直せません: " .. failure(code, out, err), "error")
	end
	quit_both()
end

--- 反対ペインへコピー / 移動する（F5 / F6）。
--- エクスプローラーと同じファイル操作（yazipane.exe --transfer）で行うので、同名のファイルがあれば
--- 置き換え / スキップを選ぶダイアログが出る。y でヤンクした内容には触れない。
--- confirm が true なら、実行前に件数とコピー先を確認する。targets を省略すると選択（無ければカーソル位置）。
local function transfer(action, confirm, targets)
	if not require_exe() then
		return
	end
	local dest = peer_dest(false)
	if not dest then
		return
	end
	targets = targets or get_targets()
	if #targets == 0 then
		return
	end

	local verb = action == "move" and "移動" or "コピー"
	if confirm then
		local visible, count = {}, 0
		for _, f in ipairs(get_current_files()) do visible[f.url] = true end
		for _, path in ipairs(targets) do if visible[path] then count = count + 1 end end
		local lines = { string.format("対象: %d 件（一覧に表示中 %d 件、その他 %d 件）", #targets, count, #targets - count),
			"送り先:", dest, "", "対象の例:" }
		for i = 1, math.min(#targets, 3) do lines[#lines + 1] = targets[i] end
		if #targets > 3 then lines[#lines + 1] = string.format("ほか %d 件", #targets - 3) end
		local yes = ya.confirm {
			pos = { "center", w = 72, h = 14 },
			title = "反対ペインへ" .. verb,
			body = ui.Text(table.concat(lines, "\n")):wrap(ui.Wrap.YES),
		}
		if not yes then
			return
		end
	end

	local code, out, err = run_exe_with_paths({ "--transfer", action, dest }, targets)
	local done = notify_result("反対ペインへ" .. verb, code, out, err)
	local selected = code ~= nil and show_operation_details(out, true)
	if done and not selected and not (out or ""):find("\n", 1, true) then
		clear_selection()
	end
	if code == 0 or code == 4 or code == 6 then
		ya.emit("plugin", { "yazipane", "free" })
	end
end

-- 更新日時をこの秒数までの差なら同じとみなす。FAT32 は 2 秒単位、exFAT は 10 ミリ秒単位でしか日時を持たないので、
-- NTFS からコピーしたファイルでも完全には一致しない（robocopy の /FFT と同じ考え方）。
local MTIME_TOLERANCE = 2

local function collect_comparison(cwd, dest, ours, theirs, visible, current_label, peer_label)
	-- Windows 側のファイルシステムに名前解決させ、大文字小文字や Unicode の違いを正しく扱う。
	local function child_cha(dir, name)
		local child = Url(dir):join(name)
		local cha, err = fs.cha(child, true)
		---@cast err any
		if not cha and err and err.kind == "NotFound" then
			-- リンク先だけが無い場合は、項目そのものが無いとは扱わない。
			local link, link_err = fs.cha(child, false)
			if link then return nil, nil end
			return nil, link_err
		end
		return cha, err
	end
	local lines, picks, pick_lines, destinations = {}, {}, {}, {}
	for _, f in ipairs(ours) do
		local previous = #lines
		local p, cha_err = child_cha(dest, f.name)
		---@cast cha_err any
		if f.cha.is_dummy then
			lines[#lines + 1] = "情報を取得できない  " .. f.name
		elseif not p then
			if cha_err and cha_err.kind == "NotFound" then
				lines[#lines + 1] = current_label .. "のみ  " .. f.name
				if visible[tostring(f.url)] then
					picks[#picks + 1] = tostring(f.url)
					pick_lines[lines[#lines]] = tostring(f.url)
				end
			else
				lines[#lines + 1] = "情報を取得できない  " .. f.name
			end
		elseif f.cha.is_dummy or p.is_dummy then
			lines[#lines + 1] = "情報を取得できない  " .. f.name
		elseif f.cha.is_dir ~= p.is_dir then
			lines[#lines + 1] = "種類が違う  " .. f.name
		elseif not f.cha.is_dir then
			local a, b = f.cha.mtime, p.mtime
			local size_diff = f.cha.len ~= nil and p.len ~= nil and f.cha.len ~= p.len
			if not a or not b then
				lines[#lines + 1] = "日時を取得できない  " .. f.name .. (size_diff and "（サイズも異なる）" or "")
			elseif math.abs(a - b) > MTIME_TOLERANCE then
				local newer = a > b
				lines[#lines + 1] = (newer and current_label or peer_label) .. "が新しい  " .. f.name .. (size_diff and "（サイズも異なる）" or "")
				if newer and visible[tostring(f.url)] then
					picks[#picks + 1] = tostring(f.url)
					pick_lines[lines[#lines]] = tostring(f.url)
				end
			elseif size_diff then
				lines[#lines + 1] = "サイズが違う  " .. f.name
			end
		end
		if #lines > previous then destinations[lines[#lines]] = { cwd = cwd, path = tostring(f.url) } end
	end
	for _, f in ipairs(theirs) do
		local previous = #lines
		local p, cha_err = child_cha(cwd, f.name)
		---@cast cha_err any
		if not p then
			if cha_err and cha_err.kind == "NotFound" then
				lines[#lines + 1] = peer_label .. "のみ  " .. f.name
			else
				lines[#lines + 1] = "情報を取得できない  " .. f.name
			end
		end
		if #lines > previous and not destinations[lines[#lines]] then destinations[lines[#lines]] = { cwd = dest, path = tostring(Url(dest):join(f.name)), peer = true } end
	end
	table.sort(lines)
	if #lines == 0 then lines[1] = "直下の名前・種類・更新日時・サイズに差はありません（内容は比較しません）" end
	return lines, picks, pick_lines, destinations
end

local function comparison_groups(lines)
	local groups = {
		{ name = "すべて", lines = lines },
		{ name = "左のみ", lines = {} }, { name = "右のみ", lines = {} },
		{ name = "新旧", lines = {} }, { name = "種類・サイズ", lines = {} }, { name = "情報取得失敗", lines = {} },
	}
	for _, line in ipairs(lines) do
		local group
		if line:find("^左のみ") then group = 2
		elseif line:find("^右のみ") then group = 3
		elseif line:find("^左が新しい") or line:find("^右が新しい") then group = 4
		elseif line:find("^種類が違う") or line:find("^サイズが違う") then group = 5
		elseif line:find("^情報を取得できない") or line:find("^日時を取得できない") then group = 6 end
		if group then groups[group].lines[#groups[group].lines + 1] = line end
		if group ~= 5 and line:find("（サイズも異なる）", 1, true) then
			groups[5].lines[#groups[5].lines + 1] = line
		end
	end
	return groups
end

local function handle_comparison_result(selected, group, cursor, groups, picks, pick_lines, destinations)
	if selected then
		local selected_picks, allowed = {}, {}
		for _, line in ipairs(groups[group or 1].lines) do
			if pick_lines[line] then allowed[pick_lines[line]] = true end
		end
		for _, path in ipairs(picks) do if allowed[path] then selected_picks[#selected_picks + 1] = path end end
		if #selected_picks == 0 then return notify("こちら側で選択できる項目はありません") end
		select_only(selected_picks)
		-- 通知は数秒で消えるので、スモークテストはログでも確かめる
		dbg(string.format("compare selected %d", #selected_picks))
		notify(string.format("こちらにしか無い / 新しい %d 件を選択しました（F5 で反対ペインへコピー）", #selected_picks))
	elseif cursor then
		local target = destinations[groups[group or 1].lines[cursor]]
		if not target then return end
		if not target.peer then
			if not reveal_visible(target.cwd, target.path) then notify("項目が表示されていないか、フォルダが変わりました", "warn") end
			return
		end
		request_peer_reveal(target.cwd, target.path)
		local response = wait_peer(get_reveal_response)
		if response == nil then return notify("反対ペインから応答がありません", "warn") end
		dbg("compare peer reveal " .. tostring(response))
		notify(response and "反対ペインに項目を表示しました" or "反対ペインの項目が表示されていないか、フォルダが変わりました", response and "info" or "warn")
	end
end

--- 反対ペインと比べて、こちらにしか無いもの・こちらの方が新しいファイルを選択する（Alt+C）。
--- そのまま F5 を押せば、反対ペインに足りないものをコピーできる。サブフォルダの中までは比べない。
local function compare()
	local dest = peer_dest(false)
	if not dest then
		return
	end
	-- resolve が false の既定値では日時・サイズが入らないため、比較前に取得する。
	local cwd = get_cwd()
	local ours, our_err = fs.read_dir(Url(cwd), { resolve = true })
	if not ours then return notify("こちらのフォルダを読めません: " .. tostring(our_err), "error") end
	local theirs, err = fs.read_dir(Url(dest), { resolve = true })
	if not theirs then
		return notify("反対ペインのフォルダを読めません: " .. tostring(err), "error")
	end
	local visible = {}
	for _, f in ipairs(get_current_files()) do visible[f.url] = true end
	local current_label = SIDE == "right" and "右" or "左"
	local peer_label = SIDE == "right" and "左" or "右"
	local lines, picks, pick_lines, destinations = collect_comparison(cwd, dest, ours, theirs, visible, current_label, peer_label)
	local groups = comparison_groups(lines)
	local selected, group, cursor = require("yazipane-report").view(lines, { groups = groups, navigation = true })
	handle_comparison_result(selected, group, cursor, groups, picks, pick_lines, destinations)
end

-- ==== 6. Windows との連携 ====

-- Windows の右クリックメニュー（右クリック / Shift+F10）。yazipane 独自の項目が選ばれたら、その動作名が返る。
-- at_cursor: マウスでなくキー操作（Shift+F10）で呼ばれたか。マウス位置が分からないため、
-- カーソル位置のファイルのセル位置が分かれば、そこにメニューを出す（分からなければ今のマウス位置のまま）。
local function context_menu(at_cursor)
	if not require_exe() then
		return
	end
	local result = get_menu_targets()
	local targets, skipped = result.paths, result.skipped
	if #targets == 0 then
		return
	end
	if skipped > 0 then
		notify(string.format("別のフォルダにある %d 件は右クリックメニューの対象外です", skipped), "warn", 5)
	end

	local args = { "--context-menu" }
	if at_cursor then
		local cell = get_hover_cell()
		if cell then
			args = { "--context-menu", "--at", tostring(cell.col), tostring(cell.row) }
		end
	end
	local code, out, err = run_exe_with_paths(args, targets)
	if not code then
		return notify("メニューを表示できません: " .. out, "error")
	end
	if code ~= 0 then
		return notify("メニューの表示に失敗しました: " .. err, "error")
	end

	if out == "copy" or out == "move" then
		-- メニューで選んだ時点で意図ははっきりしているので、確認は出さない
		transfer(out, false, targets)
	elseif out == "copypath" then
		ya.emit("copy", { "path" })
	elseif out == "rename" then
		-- エクスプローラーの外では「名前の変更」が動かないので yazi の名前変更を使う（既定の r と同じ）
		ya.emit("rename", { cursor = "before_ext" })
	end
end

-- 選択（無ければカーソル位置）のファイルをクリップボードにコピーする（Ctrl+C。ほかのアプリで Ctrl+V）
local function clipboard(move)
	if not require_exe() then
		return
	end
	local targets = get_targets()
	if #targets == 0 then
		return
	end
	local code, out, err = run_exe_with_paths({ move and "--clipboard-cut" or "--clipboard" }, targets)
	if code ~= 0 then
		return notify("クリップボードに" .. (move and "切り取り" or "コピー") .. "できません: " .. failure(code, out, err), "error")
	end
	local n = tonumber(out) or #targets
	notify(string.format("%d 件をクリップボードに%sしました（ほかのアプリで Ctrl+V）", n, move and "切り取り" or "コピー"))
end

--- エクスプローラーなどでコピー / 切り取りしたファイルを、今のフォルダへ貼り付ける（Ctrl+V）
local function paste_clipboard()
	if not require_exe() then
		return
	end
	local code, out, err = run_exe({ "--paste", get_cwd() })
	-- 出力は "copy|move できた件数 スキップした件数 失敗した件数"
	local kind = (out or ""):match("^(%a+) ")
	notify_result(kind == "move" and "移動" or "貼り付け", code, out, err)
	if code ~= nil then show_operation_details(out, false) end
	if code == 0 or code == 4 or code == 6 then
		ya.emit("plugin", { "yazipane", "free" })
	end
end

-- yazi でドラッグを始めたら、Windows 標準のドラッグを開始してほかのアプリへファイルを渡す
local function drag()
	if not HAS_EXE or not begin_drag() then
		return
	end
	-- 途中でエラーになってもドラッグ中のままにならないよう、必ず end_drag する
	local ok, err = pcall(function()
		local result = get_menu_targets()
		local targets = result.paths
		if #targets == 0 then
			return
		end
		if result.skipped > 0 then
			notify(string.format("別のフォルダにある %d 件はドラッグの対象外です", result.skipped), "warn", 5)
		end
		local code, out, stderr = run_exe_with_paths({ "--drag" }, targets)
		if code ~= 0 and code ~= 3 and code ~= 4 then
			notify("ドラッグできません: " .. failure(code, out, stderr), "error")
		end
	end)
	end_drag()
	if not ok then
		dbg("drag failed: " .. tostring(err))
		notify("ドラッグできません: " .. tostring(err), "error")
	end
end

--- 候補から 1 つ選ばせ、その番号を返す（yazipane-picker。キャンセルなら nil）。title は枠の上辺に出す見出し。
local function choose_candidates(cands, title)
	return require("yazipane-picker").choose(cands, title)
end

-- 保存 / 復元の画面は独立したプラグインにまとめる。
local function folder_pairs()
	return require("yazipane-pairs").run {
		require_exe = require_exe, choose = choose_candidates, run_exe = run_exe,
		notify = notify, failure = failure, peer_dest = peer_dest,
		get_cwd = get_cwd, send_cd = send_cd, side = SIDE,
	}
end
-- 共有フォルダ（\\server\share）の行「\\server\share\t説明」を読む。
-- 最後の行の説明が空だと、run_exe が末尾の空白としてタブも削るので、タブが無くても読む。
local function parse_share(line)
	return line:match("^(\\\\[^\\\t]+\\[^\t]+)\t?(.*)$")
end

-- Alt+D の一覧で共有に使うキー（ドライブは英字を使う）
local SHARE_KEYS = "1234567890"
-- サーバー・共有の一覧で使うキー
local LIST_KEYS = "abcdefghijklmnopqrstuvwxyz0123456789"

-- 問い合わせ中の通知の表示秒数。yazipane.exe が待つ時間（--shares は 8 秒、--network は 10 秒）より長くし、
-- 待っている間に通知が消えて、失敗したと思って操作を繰り返さないようにする。
local SHARES_WAIT, NETWORK_WAIT = 9, 11

--- 一覧に出しきれなかったときに知らせる（キーが足りない分は黙って捨てない）
local function notify_truncated(what, total, shown)
	if total > shown then
		notify(string.format("%s %d 件のうち %d 件だけを表示しています。ほかは「サーバーを指定…」→「名前を入力…」で \\\\server\\share まで入力してください", what, total, shown), "warn", 8)
	end
end

--- サーバーの共有を問い合わせて 1 つ選ばせ、そのパスを返す（やめたら nil）。
local function choose_share_of(server)
	notify("共有の一覧を問い合わせています: " .. server, "info", SHARES_WAIT)
	local code, out, err = run_exe({ "--shares", server })
	if code ~= 0 then
		notify(failure(code, out, err), "error")
		return nil
	end
	local roots, cands, total = {}, {}, 0
	for line in out:gmatch("[^\r\n]+") do
		local root, desc = parse_share(line)
		if root then
			total = total + 1
		end
		if root and #cands < #LIST_KEYS then
			roots[#roots + 1] = root
			local name = root:match("([^\\]+)$")
			cands[#cands + 1] = { on = LIST_KEYS:sub(#cands + 1, #cands + 1), desc = desc ~= "" and (name .. "  " .. desc) or name }
		end
	end
	notify_truncated("共有フォルダ", total, #cands)
	if #cands == 0 then
		notify("共有フォルダが見つかりません: " .. server, "warn")
		return nil
	end
	local i = choose_candidates(cands, roots[1]:match("^(\\\\[^\\]+)") .. " の共有")
	return i and roots[i]
end

--- サーバー名を入力させる（やめたら nil）。\\server\share 以降まで入力されたら、それをそのまま返す。
local function input_server()
	local input, event = ya.input { title = "サーバー名（例: nas、\\\\nas）", pos = { "center", w = 50 } }
	if event ~= 1 or not input then
		return nil
	end
	input = input:match("^%s*(.-)%s*$")
	return input ~= "" and input or nil
end

--- エクスプローラーの「ネットワーク」に出るコンピューターから 1 つ選ばせる（やめたら nil）。
local function choose_network_computer()
	notify("ネットワーク上のコンピューターを探しています…", "info", NETWORK_WAIT)
	local code, out, err = run_exe({ "--network" })
	if code ~= 0 then
		notify(failure(code, out, err), "error")
		return nil
	end
	local paths, cands, total = {}, {}, 0
	for line in out:gmatch("[^\r\n]+") do
		local path, name = line:match("^(\\\\[^\\\t]+)\t?(.*)$")
		if path then
			total = total + 1
		end
		if path and #cands < #LIST_KEYS then
			paths[#paths + 1] = path
			cands[#cands + 1] = { on = LIST_KEYS:sub(#cands + 1, #cands + 1), desc = name ~= "" and (path .. "  " .. name) or path }
		end
	end
	notify_truncated("コンピューター", total, #cands)
	if #cands == 0 then
		notify("ネットワーク上のコンピューターが見つかりません（エクスプローラーの「ネットワーク」に何も出ない環境では探せません）", "warn", 5)
		return nil
	end
	local i = choose_candidates(cands, "ネットワーク")
	return i and paths[i]
end

--- Alt+D の「サーバーを指定…」: 知っているサーバー・ネットワークを探す・名前を入力 から選ばせ、
--- そのサーバーの共有から選んだパスを返す（やめたら nil）。servers は \\server の一覧。
local function choose_server_share(servers)
	local cands = {}
	for i = 1, math.min(#servers, #LIST_KEYS) do
		cands[i] = { on = LIST_KEYS:sub(i, i), desc = servers[i] }
	end
	notify_truncated("サーバー", #servers, #cands)
	cands[#cands + 1] = { on = "/", desc = "ネットワーク上のコンピューターを探す…" }
	cands[#cands + 1] = { on = "\\", desc = "名前を入力…" }
	local i = choose_candidates(cands, "サーバー")
	if not i then
		return nil
	end
	local server
	if i == #cands then
		server = input_server()
	elseif i == #cands - 1 then
		server = choose_network_computer()
	else
		server = servers[i]
	end
	if not server then
		return nil
	end
	if server:match("^\\\\[^\\]+\\[^\\]") then
		return server
	end
	return choose_share_of(server)
end

--- --drives の出力から、知っているサーバー（\\server）を出てきた順に重複なく集める。
--- 共有の行と、ドライブ文字を割り当てた共有の説明（「ネットワーク  \\server\share」）から拾う。
local function known_servers(out)
	local servers, seen = {}, {}
	for line in out:gmatch("[^\r\n]+") do
		local server = line:match("^(\\\\[^\\\t]+)\\") or line:match("^%a:\\\t.-(\\\\[^\\%s]+)\\")
		if server and not seen[server:lower()] then
			seen[server:lower()] = true
			servers[#servers + 1] = server
		end
	end
	return servers
end

--- ドライブ・共有フォルダの一覧から選んで移動する（Alt+D）。キーはドライブ名の英字、共有フォルダは数字。
local function drives()
	if not require_exe() then
		return
	end
	local code, out, err = run_exe({ "--drives" })
	if code ~= 0 then
		return notify("ドライブの一覧を取得できません: " .. failure(code, out, err), "error")
	end
	local roots, cands = {}, {}
	local shares, share_total = 0, 0
	for line in out:gmatch("[^\r\n]+") do
		local root, desc = line:match("^(%a:\\)\t(.*)$")
		if root then
			roots[#roots + 1] = root
			cands[#cands + 1] = { on = root:sub(1, 1):lower(), desc = root .. "  " .. desc }
		else
			root, desc = parse_share(line)
			if root then
				share_total = share_total + 1
			end
			if root and shares < #SHARE_KEYS then
				shares = shares + 1
				roots[#roots + 1] = root
				cands[#cands + 1] = { on = SHARE_KEYS:sub(shares, shares), desc = root .. "  " .. desc }
			end
		end
	end
	-- 一覧に無い共有は、サーバーを指定して選ぶ。共有の候補は件数を超えやすいので、開くたびに通知はせず、
	-- 出しきれなかった件数をこの項目に添える
	local server_desc = "サーバーを指定…"
	if share_total > shares then
		server_desc = string.format("サーバーを指定…（ほか %d 件の共有はここから）", share_total - shares)
	end
	cands[#cands + 1] = { on = "\\", desc = server_desc }
	local i = choose_candidates(cands, "ドライブ")
	if not i then
		return
	end
	local dest = roots[i]
	if i == #cands then
		dest = choose_server_share(known_servers(out))
	end
	if dest then
		ya.emit("cd", { dest, raw = true })
	end
end

--- 今のフォルダをエクスプローラーで開く（Alt+E）。カーソル位置の項目があれば選択した状態にする。
--- yazi の既定の opener の reveal（Windows では explorer /select,%s1）と同じコマンドを、yazi の shell で実行する。
local function open_explorer()
	if get_hovered() then
		ya.emit("shell", { "explorer /select,%h", orphan = true })
	else
		-- 空のフォルダなど、カーソル位置の項目が無いときはフォルダそのものを開く（shell は今のフォルダで実行される）
		ya.emit("shell", { "explorer .", orphan = true })
	end
end

-- ターミナルに切り替えている間のシェルに、プロンプトを出すたびに今のフォルダを書き出させるための引数。
-- cmd の二重引用符の中に入れるので、二重引用符と % は使わない（% は yazi の shell も置き換える）
local NU_HOOK = "$env.config.hooks.pre_prompt = ($env.config.hooks.pre_prompt | append {|| $env.PWD | save -f $env.YAZIPANE_CWD_FILE })"
-- 元のプロンプトが直前のコマンドの成否を読めるよう、書き出しは元のプロンプトの後にする
local PWSH_HOOK = "$global:YazipanePrompt = $function:prompt; function global:prompt { & $global:YazipanePrompt; "
	.. "if ($PWD.Provider.Name -eq 'FileSystem') { [IO.File]::WriteAllText($env:YAZIPANE_CWD_FILE, $PWD.ProviderPath) } }"
local SHELL_HOOKS = {
	nu = ' -e "' .. NU_HOOK .. '"',
	pwsh = ' -NoExit -Command "' .. PWSH_HOOK .. '"',
	powershell = ' -NoExit -Command "' .. PWSH_HOOK .. '"',
}

-- すでにコマンドやスクリプトを指定しているとみなす引数（このときは引数を足さない）
local RUNS_COMMAND = {}
for _, arg in ipairs({ "-c", "-e", "-f", "--commands", "--execute", "-command", "-file", "-ec", "-enc", "-encodedcommand" }) do
	RUNS_COMMAND[arg] = true
end

--- ターミナルとして開くシェルのコマンド行（普段の WezTerm の default_prog。無ければ WezTerm の既定と同じ cmd）
local function shell_command()
	local parts, name, runs_command = {}, nil, false
	for arg in (SHELL ~= nil and SHELL ~= "" and SHELL or "cmd.exe"):gmatch("[^\t]+") do
		if not name then
			name = arg:match("([^/\\]+)$"):lower():gsub("%.exe$", "")
		elseif RUNS_COMMAND[arg:lower()] then
			runs_command = true
		end
		parts[#parts + 1] = arg:find("[%s&()^;,=]") and '"' .. arg .. '"' or arg
	end
	return table.concat(parts, " ") .. (not runs_command and SHELL_HOOKS[name] or "")
end

local function read_file(path)
	local f = io.open(path, "r")
	if not f then
		return nil
	end
	local text = f:read("*a")
	f:close()
	return text
end

-- シェルが見つからなかったことを、フォルダの代わりに書いて知らせる（パスには使えない文字を含める）
local NOT_FOUND = "?notfound"

--- このペインを今のフォルダのターミナルに切り替え、シェルを終えたら一覧に戻る（Alt+T）。
--- シェルの中で移動していれば、一覧も最後にいたフォルダへ移す（nu と PowerShell のみ）。
--- Command で起動すると、シェルから開いたアプリまで終了時に閉じられる（ジョブ）ので、yazi の shell に任せる。
--- シェルの中で起動した yazi が普段の yazi になるよう、設定の場所を普段のものに戻す。
local function terminal()
	if not (STATE_DIR and PANE_ID) then
		return notify("yazipane から起動された yazi ではありません", "warn")
	end
	local start = get_cwd()
	local cwd_file = STATE_DIR .. "\\terminal-" .. PANE_ID .. ".txt"
	local done_file = STATE_DIR .. "\\terminal-" .. PANE_ID .. "-done.txt"
	os.remove(cwd_file)
	os.remove(done_file)
	ya.emit("shell", {
		'set "YAZIPANE_CWD_FILE=' .. cwd_file .. '"& '
			.. (USER_CONFIG ~= "" and 'set "YAZI_CONFIG_HOME=' .. USER_CONFIG .. '"& ' or "")
			.. shell_command()
			-- 9009 は cmd がコマンドを見つけられなかったとき。外側のかっこが無いと、後ろの type まで if の中身になる
			.. '& (if errorlevel 9009 (if not errorlevel 9010 (echo ' .. NOT_FOUND .. '> "' .. cwd_file .. '")))'
			.. '& type nul> "' .. done_file .. '"& exit /b 0',
		block = true,
	})
	-- yazi の shell は終わったことを知らせないので、最後に作られるファイルを待つ
	repeat ya.sleep(0.2) until read_file(done_file)
	local cwd = read_file(cwd_file)
	os.remove(cwd_file)
	os.remove(done_file)
	cwd = cwd and cwd:gsub("%s+$", "")
	if cwd == NOT_FOUND then
		return notify("シェルを起動できません: " .. (SHELL or "cmd.exe"):gsub("\t", " "), "error")
	end
	if not cwd or cwd == "" or cwd == start then
		return
	end
	local cha = fs.cha(Url(cwd), true)
	if cha and cha.is_dir then
		ya.emit("cd", { cwd, raw = true })
	end
end

--- 今のドライブの空き容量を取り直してステータスバーに出す（cd のときに request_free から呼ばれる）
local function refresh_free()
	local root = drive_root(get_cwd())
	if not root or not HAS_EXE then
		return
	end
	local code, out = run_exe({ "--free", root })
	if code == 0 and out ~= "" then
		set_free(root, out)
	end
end

-- 動作を確認した yazi の版。変えるときは README の「必要なもの」の版も変える。
local TESTED_YAZI = "26.9.1"

--- yazi が動作を確認していない版なら、その版について 1 回だけ知らせる（setup から左ペインだけで依頼する）。
--- yazi の内部の部品に依存しているので、更新後に表示や操作がおかしくなったとき、原因に気づけるようにするため。
local function check_version()
	if not STATE_DIR then
		return
	end
	local yazi = os.getenv("YAZIPANE_YAZI")
	local out = Command(yazi ~= nil and yazi ~= "" and yazi or "yazi"):arg({ "--version" }):stdout(Command.PIPED):stderr(Command.PIPED):output()
	local version = out and out.stdout:match("%d+%.%d+%.%d+")
	dbg("yazi version " .. tostring(version))
	if not version or version == TESTED_YAZI then
		return
	end
	local path = STATE_DIR .. "\\yazi-version.txt"
	local f = io.open(path, "r")
	local notified = f and f:read("l")
	if f then
		f:close()
	end
	if notified == version then
		return
	end
	notify(string.format("yazi %s は動作を確認していない版です（確認済み: %s）。表示や操作がおかしければ、yazipane の更新を確かめてください", version, TESTED_YAZI), "warn", 10)
	f = io.open(path, "w")
	if f then
		f:write(version)
		f:close()
	end
end

-- ==== 7. キーの一覧 ====

-- yazipane 独自のキーの一覧（yazi のヘルプ F1 には WezTerm 側のキーが出ないので、まとめて見られるようにする）
local HELP = {
	"── ペイン（WezTerm）──",
	"Tab                         反対のペインへ（yazi の一覧で）",
	"Ctrl+Tab / Ctrl+Shift+Tab   次 / 前のペインへ（エディタの中でも）",
	"Ctrl+Shift+Z                1 画面 / 2 画面の切り替え",
	"Ctrl+Shift+Alt+← / →        ペインの境目を動かす",
	"Ctrl+Shift+E                左右を同じ幅に戻す",
	"F3                          プレビューを全画面 / 元に戻す",
	"",
	"── 2 画面の連携 ──",
	"F5 / F6           反対ペインへコピー / 移動",
	"=                 反対ペインをこちらと同じフォルダに",
	"Alt+O             こちらを反対ペインと同じフォルダに",
	"Alt+S             左右のフォルダを入れ替え",
	"Alt+I             カーソル位置のフォルダを反対ペインで開く",
	"Alt+N             同じ左右のフォルダで新しいウィンドウを開く",
	"Alt+R             設定の変更を反映する（同じフォルダで開き直す）",
	"Alt+B             左右のフォルダの組を保存 / 復元 / 削除",
	"q                 両方のペインを終了",
	"",
	"── ファイルの操作（yazi）──",
	"Enter             フォルダに入る / ファイルを開く",
	"F7 / F8           作成 / ごみ箱へ移動",
	"i                 ファイルの詳細を表示",
	"r                 複数選択時はエディタで一括リネーム",
	"",
	"── Windows との連携 ──",
	"Ctrl+C / Ctrl+V   クリップボードへコピー / から貼り付け",
	"Alt+X             クリップボードへ切り取り",
	"右クリック / Shift+F10   右クリックメニュー",
	"Alt+D             ドライブ・共有フォルダを選んで移動",
	"Alt+E             エクスプローラーで開く",
	"Alt+T             ターミナルに切り替える（exit で戻る）",
	"!                 今のフォルダで Windows Terminal を開く",
	"",
	"── 表示 ──",
	"Alt+L             列の表示（2 画面用 / yazi 本来の 3 列）",
	"Alt+P             プレビュー列の表示 / 非表示",
	"Alt+C             左右の違いを一覧表示（S でこちら側を選択）",
	"Alt+H             このキー一覧",
}

local function show_help()
	ya.confirm {
		pos = { "center", w = 72, h = #HELP + 4 },
		title = "yazipane のキー（yazi のキーは F1）",
		body = ui.Text(table.concat(HELP, "\n")),
	}
end

-- ==== 8. setup / entry ====

function M:setup()
	local state = self
	plugin_state = state
	state.free = {}
	state.free_requested = {}
	local ya_path = os.getenv("YAZIPANE_YA")
	local start_zoomed = os.getenv("YAZIPANE_START_ZOOMED") == "1"
	state.focused = SIDE == "left" and ya_path ~= nil and ya_path ~= ""
	pcall(restore_preview, state)
	pcall(restore_layout, state)
	if start_zoomed then
		state.zoomed = true
		apply_layout(state, "single")
		local r = rt.mgr.ratio
		dbg(string.format("startup single -> ratio %s,%s,%s", r[1], r[2], r[3]))
	end

	-- フォーカスの目印と空き容量は、それぞれ独立して登録する
	pcall(function()
		Status:children_add(function()
			return state.focused and ui.Line(" ▶ ") or ""
		end, 50, Status.LEFT)
	end)
	pcall(function()
		Status:children_add(function()
			local root = cx.active and drive_root(tostring(cx.active.current.cwd))
			local cached = root and state.free[root]
			return cached and ui.Line(" " .. cached.text .. " ") or ""
		end, 1500, Status.RIGHT)
	end)

	if not PEER then
		return
	end

	ps.sub_remote("yazipane-cwd", function(cwd)
		state.peer_cwd = cwd
	end)
	ps.sub_remote("yazipane-hello", function() publish_cwd() end)
	ps.sub_remote("yazipane-request", function(id)
		pub("yazipane-response", { id = id, cwd = tostring(cx.active.current.cwd) })
	end)
	ps.sub_remote("yazipane-response", function(response)
		if type(response) == "table" and response.id == state.peer_request then
			state.peer_cwd_fresh = response.cwd
		end
	end)
	ps.sub_remote("yazipane-cd", function(url) ya.emit("cd", { url, raw = true }) end)
	ps.sub_remote("yazipane-reveal", function(request)
		if type(request) ~= "table" or type(request.cwd) ~= "string" or type(request.path) ~= "string" or type(request.id) ~= "number" then return end
		pub("yazipane-reveal-response", { id = request.id, ok = reveal_visible_now(request.cwd, request.path) })
	end)
	ps.sub_remote("yazipane-reveal-response", function(response)
		if type(response) == "table" and response.id == state.reveal_request and type(response.ok) == "boolean" then state.reveal_response = response.ok end
	end)
	ps.sub_remote("yazipane-preview", function(hide) apply_remote_preview(state, hide) end)
	ps.sub_remote("yazipane-quit", function()
		pub("yazipane-quit-accepted", true)
		-- 送り直しが届いても、終了は 1 回だけ
		if state.quitting then return end
		state.quitting = true
		ya.emit("plugin", { "yazipane", "quit-by-peer" })
	end)
	ps.sub_remote("yazipane-quit-accepted", function() state.quit_accepted = true end)

	ps.sub("cd", on_cd)
	pcall(ps.sub, "tab", on_cd)
	pcall(request_free)

	-- 起動直後は相手がまだ接続していないことがある（pub がエラーを無視する）
	pcall(publish_cwd)
	pub("yazipane-hello", true)

	-- yazipane.exe からの警告（普段の yazi.toml が読めない等）を左ペインで 1 回だけ表示する
	local warnings = os.getenv("YAZIPANE_WARNINGS")
	if warnings and warnings ~= "" and SIDE == "left" then
		pcall(notify, warnings, "warn", 10)
	end

	-- 起動を遅らせないよう、表示の後に別の処理として確かめる
	if STATE_DIR and SIDE == "left" then
		ya.emit("plugin", { "yazipane", "check-version" })
	end
end

-- keymap.toml の "plugin yazipane <操作>" の <操作> → 処理（プラグインへの引数は 1 語にする）。
-- 反対ペインが無くても使える操作
local ACTIONS = {
	enter = enter_or_open,
	menu = context_menu,
	-- Shift+F10 用。マウスを動かさないので、カーソル位置のファイルの上にメニューを出す。
	["menu-at-cursor"] = function() context_menu(true) end,
	clipboard = function() clipboard(false) end,
	["clipboard-cut"] = function() clipboard(true) end,
	paste = paste_clipboard,
	drag = drag,
	drives = drives,
	explorer = open_explorer,
	terminal = terminal,
	free = refresh_free,
	["check-version"] = check_version,
	help = show_help,
	quit = quit_both,
	["quit-by-peer"] = quit_by_peer,
	preview = toggle_preview,
	["preview-max"] = toggle_max_preview,
	["focus-on"] = ya.sync(function(state) state.focused = true ui.render() end),
	["focus-off"] = ya.sync(function(state) state.focused = false ui.render() end),
}

-- 反対ペイン（yazipane から起動された相手の yazi）が必要な操作
local PEER_ACTIONS = {
	["switch-pane"] = switch_pane,
	push = send_push,
	pull = pull,
	swap = swap,
	["open-peer"] = open_in_peer,
	["new-window"] = new_window,
	restart = restart,
	compare = compare,
	["folder-pairs"] = folder_pairs,
	copy = function() transfer("copy", true) end,
	move = function() transfer("move", true) end,
	-- 確認なし（確認が要らなければ keymap.toml でこちらに割り当てる。スモークテストでも使う）
	["copy-now"] = function() transfer("copy", false) end,
	["move-now"] = function() transfer("move", false) end,
}

function M:entry(job)
	local action = job.args[1]
	if ACTIONS[action] then
		return ACTIONS[action]()
	end
	if action and action:sub(1, 7) == "layout-" then
		-- layout-single / layout-dual / layout-toggle
		return set_layout(action:sub(8))
	end
	if not PEER then
		return notify("yazipane から起動された yazi ではありません", "warn")
	end
	if PEER_ACTIONS[action] then
		return PEER_ACTIONS[action]()
	end
	notify("不明な操作です: " .. tostring(action), "error")
end

return M
