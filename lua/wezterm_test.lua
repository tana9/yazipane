-- assets/wezterm.lua（yazipane 用の WezTerm 設定）のテスト。
-- WezTerm の API（wezterm / mux / ペイン / タブ / ウィンドウ）を偽物に差し替えて読み込み、
-- イベント（gui-startup / update-status / format-window-title）やキーの処理を呼んで、何をするかを確かめる。
-- WezTerm 本体での動作の確認ではない（そちらは task smoke と手作業）。
--
--   lua Yazipane.Tests/lua/wezterm_test.lua <wezterm.lua のパス>
--   （task test から tools/test.ps1 経由で実行される）

local CONFIG = assert(arg[1], "wezterm.lua のパスを指定してください")
local real_getenv = os.getenv
local HERE = arg[0]:match("^(.*)[/\\]") or "."
local T = dofile(HERE .. "/testing.lua")("Lua（WezTerm）")
local test, eq = T.test, T.eq

-- ---- 偽の WezTerm ----

--- ペインの偽物。fg は前面のプロセスの名前（nil なら無し）
local function new_pane(id, opts)
	opts = opts or {}
	local p = {
		id = id, fg = opts.fg or "yazi.exe", pid = opts.pid or (1000 + id),
		left = opts.left or 0, top = opts.top or 0, width = opts.width or 40, height = opts.height or 30,
		pixel_width = opts.pixel_width or ((opts.width or 40) * 10), pixel_height = opts.pixel_height or ((opts.height or 30) * 20),
	}
	function p:pane_id() return self.id end
	function p:get_user_vars() return { yazipane_layer = self.layer or "mgr" } end
	function p:get_foreground_process_info()
		if not self.fg then
			return nil
		end
		return { executable = "C:\\bin\\" .. self.fg, pid = self.pid, argv = { self.fg, "--client-id", tostring(11 + self.id) } }
	end
	function p:is_alt_screen_active() return not self.yielded end
	function p:activate() self.tab_.active = self end
	function p:tab() return self.tab_ end
	return p
end

--- タブの偽物（ペインは左から順に並べる）。set_zoomed は WezTerm と同じく、今のペインを最大化する
local function new_tab(panes)
	local t = { panes = panes, active = panes[1], zoomed = nil }
	for _, p in ipairs(panes) do
		p.tab_ = t
	end
	function t:tab_id() return 7 end
	function t:panes_with_info()
		local list = {}
		for i, p in ipairs(self.panes) do
			list[i] = {
				pane = p, is_active = self.active == p, is_zoomed = self.zoomed == p,
				left = p.left, top = p.top, width = p.width, height = p.height,
				pixel_width = p.pixel_width, pixel_height = p.pixel_height, title = p.title,
			}
		end
		return list
	end
	function t:set_zoomed(on) self.zoomed = on and self.active or nil end
	return t
end

--- wezterm.lua を新しく読み込む。opts.env: 環境変数 / opts.alive: 生きている PID → true（既定はすべて生きている）
--- / opts.children: PID → 子プロセスの名前の一覧
local function load(opts)
	opts = opts or {}
	local env = opts.env or { YAZIPANE_YA = "ya.exe", YAZIPANE_LEFT_ID = "11", YAZIPANE_RIGHT_ID = "12" }
	local ctx = { handlers = {}, background = {}, focus_background = {}, timers = {}, toasts = {}, errors = {}, actions = {}, spawned = {}, commands = {} }
	local wezterm = {
		GLOBAL = {},
		home_dir = "C:\\home",
		config_builder = function() return {} end,
		on = function(name, f) ctx.handlers[name] = f end,
		action_callback = function(f) return { callback = f } end,
		background_child_process = function(args)
			local target = args[6] and args[6]:match("^focus%-") and ctx.focus_background or ctx.background
			target[#target + 1] = table.concat(args, " ")
		end,
		run_child_process = function(args)
			ctx.commands[#ctx.commands + 1] = table.concat(args, " ")
			local err = args[1] == "zenhan.exe" and opts.zenhan_error or opts.command_error
			return not err, "", err or ""
		end,
		log_error = function(msg) ctx.errors[#ctx.errors + 1] = msg end,
		procinfo = {
			get_info_for_pid = function(pid)
				if opts.alive and not opts.alive[pid] then
					return nil
				end
				local children = {}
				for i, name in ipairs(opts.children and opts.children[pid] or {}) do children[90000 + i] = { name = name } end
				return { pid = pid, children = children }
			end,
		},
		time = { call_after = function(_, f) ctx.timers[#ctx.timers + 1] = f end },
		-- act.X { ... } → { action = "X", arg = { ... } }
		action = setmetatable({}, { __index = function(_, name) return function(arg) return { action = name, arg = arg } end end }),
		mux = {
			spawn_window = function(args)
				local left = new_pane(0)
				ctx.spawned.left = args
				function left:split(a)
					ctx.spawned.right = a
					local right = new_pane(1)
					ctx.tab = new_tab({ left, right })
					return right
				end
				local window = { gui_window = function() return {
					maximize = function() ctx.maximized = true end,
					toast_notification = function(_, _, msg) ctx.toasts[#ctx.toasts + 1] = msg end,
				} end }
				return nil, left, window
			end,
		},
	}
	ctx.wezterm = wezterm
	package.loaded["wezterm"] = wezterm
	-- 環境変数はイベントの処理（gui-startup など）でも読むので、次に load するまで偽物のままにする
	os.getenv = function(k) return env[k] end
	local ok, result = pcall(dofile, CONFIG)
	assert(ok, result)
	ctx.config = result

	--- 左右のペインを用意する（gui-startup と同じく、ペイン ID → yazi のクライアント ID を GLOBAL に置く）
	function ctx.panes(left_opts, right_opts)
		local l, r = new_pane(0, left_opts), new_pane(1, right_opts or { left = 41 })
		ctx.tab = new_tab({ l, r })
		wezterm.GLOBAL.yazipane_ids = { ["0"] = "11", ["1"] = "12" }
		wezterm.GLOBAL.yazipane_sides = { ["0"] = "left", ["1"] = "right" }
		return l, r
	end
	ctx.window = {
		active_tab = function() return ctx.tab end,
		toast_notification = function(_, _, msg) ctx.toasts[#ctx.toasts + 1] = msg end,
		perform_action = function(_, action, pane) ctx.actions[#ctx.actions + 1] = { action = action, pane = pane } end,
		get_dimensions = function() return opts.dimensions or { pixel_width = 1000, pixel_height = 700 } end,
		effective_config = function() return opts.effective_config or {} end,
		is_focused = function() return ctx.window_focused ~= false end,
	}
	--- update-status（定期的な確認の 1 回分）
	function ctx.update()
		ctx.handlers["update-status"](ctx.window, nil)
	end
	--- F3 が押されて yazi がプレビューの最大化を切り替えた知らせ
	function ctx.preview(pane, value)
		ctx.handlers["user-var-changed"](ctx.window, pane, "yazipane_preview", value)
	end
	--- 自分のキー割り当て（key / mods）の処理
	function ctx.key(key, mods)
		for _, k in ipairs(ctx.config.keys) do
			if k.key == key and k.mods == mods then
				return k.action
			end
		end
	end
	return ctx
end

test("IME: アクティブな一覧に戻ったときだけ zenhan でオフにする", function()
	local ctx = load()
	local l, r = ctx.panes()
	local changed = ctx.handlers["user-var-changed"]
	changed(ctx.window, l, "yazipane_layer", "other")
	changed(ctx.window, r, "yazipane_layer", "mgr")
	ctx.window_focused = false
	changed(ctx.window, l, "yazipane_layer", "mgr")
	ctx.window_focused = true
	l.fg = "nvim.exe"
	changed(ctx.window, l, "yazipane_layer", "mgr")
	eq(#ctx.commands, 0)
	l.fg = "yazi.exe"
	changed(ctx.window, l, "unrelated", "mgr")
	l.layer = "other"
	changed(ctx.window, l, "yazipane_layer", "mgr")
	l.layer = "mgr"
	changed(ctx.window, l, "yazipane_layer", "mgr")
	eq(table.concat(ctx.commands, ";"), "zenhan.exe 0")
end)

test("IME: エディタから一覧に戻ったときだけ zenhan でオフにする", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "nvim.exe"
	ctx.update()
	l.fg = "file.exe"
	ctx.update()
	eq(#ctx.commands, 0)
	l.fg = "yazi.exe"
	ctx.update()
	ctx.update()
	eq(table.concat(ctx.commands, ";"), "zenhan.exe 0")
end)

test("IME: 前面プロセスの確認中に別アプリへ移動したら切り替えない", function()
	local ctx = load()
	local l = ctx.panes()
	local get_info = l.get_foreground_process_info
	function l:get_foreground_process_info()
		ctx.window_focused = false
		return get_info(self)
	end
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_layer", "mgr")
	eq(#ctx.commands, 0)
end)

test("IME: 前面プロセスの確認中にペインを移動したら切り替えない", function()
	local ctx = load()
	local l, r = ctx.panes()
	local get_info = l.get_foreground_process_info
	function l:get_foreground_process_info()
		r:activate()
		return get_info(self)
	end
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_layer", "mgr")
	eq(#ctx.commands, 0)
end)

test("IME: 自動 1 画面が無効でもエディタからの復帰を検知する", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.wezterm.GLOBAL.yazipane_auto_zoom = false
	l.fg = "nvim.exe"
	ctx.update()
	l.fg = "yazi.exe"
	ctx.update()
	eq(table.concat(ctx.commands, ";"), "zenhan.exe 0")
	eq(ctx.tab.zoomed, nil)
end)

test("IME: zenhan が実行できない場合は一度だけ通知する", function()
	local ctx = load { zenhan_error = "not found" }
	local l = ctx.panes()
	local changed = ctx.handlers["user-var-changed"]
	changed(ctx.window, l, "yazipane_layer", "mgr")
	changed(ctx.window, l, "yazipane_layer", "mgr")
	eq(#ctx.toasts, 1)
end)

test("IME: プレビューの終了を待ち、一覧でなくなったら切り替えない", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "file.exe"
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_layer", "mgr")
	eq(#ctx.commands, 0)
	l.layer = "other"
	l.fg = "yazi.exe"
	ctx.timers[1]()
	eq(#ctx.commands, 0)
	l.layer = "mgr"
	l.fg = "file.exe"
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_layer", "mgr")
	l.fg = "yazi.exe"
	ctx.timers[2]()
	eq(table.concat(ctx.commands, ";"), "zenhan.exe 0")
end)

-- ---- 起動時 ----

test("起動時: 左右の yazi に互いのクライアント ID と設定の場所を渡す", function()
	local ctx = load { env = {
		YAZIPANE_YAZI = "yazi.exe", YAZIPANE_LEFT_DIR = "C:\\L", YAZIPANE_RIGHT_DIR = "C:\\R",
		YAZIPANE_LEFT_ID = "11", YAZIPANE_RIGHT_ID = "12", YAZIPANE_CONFIG_HOME = "C:\\gen", YAZIPANE_YA = "ya.exe",
	} }
	ctx.handlers["gui-startup"]()
	local l, r = ctx.spawned.left, ctx.spawned.right
	eq(table.concat(l.args, " "), "yazi.exe --client-id 11 C:\\L", "左の yazi")
	eq(table.concat(r.args, " "), "yazi.exe --client-id 12 C:\\R", "右の yazi")
	eq(l.set_environment_variables.YAZIPANE_PEER, "12", "左の相手")
	eq(r.set_environment_variables.YAZIPANE_PEER, "11", "右の相手")
	eq(l.set_environment_variables.YAZIPANE_PANE_ID, "11", "左の識別子")
	eq(l.set_environment_variables.YAZI_ID, "", "yazi の中から起動しても、入れ子の yazi とみなさない")
	eq(r.set_environment_variables.YAZIPANE_PANE_ID, "12", "右の識別子")
	eq(l.set_environment_variables.YAZIPANE_SIDE, "left", "左")
	eq(l.set_environment_variables.YAZIPANE_YA, "ya.exe", "フォーカス通知の可否")
	eq(l.set_environment_variables.YAZIPANE_YAZI, "yazi.exe", "版を確かめる yazi")
	-- WezTerm がレジストリの値で上書きするので、別名で受け取って詰め替える
	eq(l.set_environment_variables.YAZI_CONFIG_HOME, "C:\\gen", "yazi の設定の場所")
	eq(ctx.wezterm.GLOBAL.yazipane_ids["1"], "12", "ペイン ID → クライアント ID")
	eq(ctx.wezterm.GLOBAL.yazipane_sides["0"], "left", "ペイン ID → left/right（左）")
	eq(ctx.wezterm.GLOBAL.yazipane_sides["1"], "right", "ペイン ID → left/right（右）")
	eq(ctx.maximized, true, "最大化する")
end)

test("起動時: ターミナルへの切り替えで使うシェルとして、普段の default_prog を渡す", function()
	local ctx = load()
	ctx.config.default_prog = { "pwsh", "-NoLogo" }
	ctx.handlers["gui-startup"]()
	eq(ctx.spawned.left.set_environment_variables.YAZIPANE_SHELL, "pwsh\t-NoLogo")
	ctx = load()
	ctx.handlers["gui-startup"]()
	eq(ctx.spawned.right.set_environment_variables.YAZIPANE_SHELL, "", "指定なし")
end)

test("起動時: 前回のウィンドウの位置を復元するときは最大化しない", function()
	local ctx = load { env = { YAZIPANE_RESTORE_WINDOW = "1" } }
	ctx.handlers["gui-startup"]()
	eq(ctx.maximized, nil, "最大化しない")
end)

test("画面数: 起動時に左右の 1 画面を復元し、両ペインへ状態を渡す", function()
	for _, side in ipairs({ "left", "right" }) do
		local ctx = load { env = { YAZIPANE_STATE_DIR = "C:\\state" } }
		local open = io.open
		io.open = function(path, mode)
			if path == "C:\\state\\pane-mode.txt" and mode == "r" then
				return { read = function() return side end, close = function() return true end }
			end
			return open(path, mode)
		end
		local ok, err = pcall(ctx.handlers["gui-startup"])
		io.open = open
		assert(ok, err)
		eq(ctx.tab.zoomed, ctx.tab.panes[side == "left" and 1 or 2])
		eq(ctx.spawned.left.set_environment_variables.YAZIPANE_START_ZOOMED, side == "left" and "1" or "")
		eq(ctx.spawned.right.set_environment_variables.YAZIPANE_START_ZOOMED, side == "right" and "1" or "")
	end
end)

test("画面数: 手動変更だけを保存し、一時的なプレビューとエディタでは変更しない", function()
	local ctx = load { env = { YAZIPANE_STATE_DIR = "C:\\state", YAZIPANE_YA = "ya.exe" } }
	local l, r = ctx.panes()
	local writes, open = {}, io.open
	io.open = function(path, mode)
		if path == "C:\\state\\pane-mode.txt" and mode == "w" then
			return { write = function(_, value) writes[#writes + 1] = value return true end, close = function() return true end }
		end
		return open(path, mode)
	end
	local ok, err = pcall(function()
		ctx.update()
		ctx.preview(l, "on1")
		ctx.update()
		ctx.preview(l, "off")
		ctx.update()
		l.fg = "nvim.exe"
		ctx.update()
		ctx.update()
		l.fg = "yazi.exe"
		ctx.update()
		eq(#writes, 0)
		r:activate()
		ctx.tab:set_zoomed(true)
		ctx.update()
		ctx.tab:set_zoomed(false)
		ctx.update()
	end)
	io.open = open
	assert(ok, err)
	eq(table.concat(writes, ","), "right,dual")
end)

test("画面数: ペイン終了に伴うズーム解除では記録を上書きしない", function()
	local ctx = load { env = { YAZIPANE_STATE_DIR = "C:\\state" } }
	ctx.panes()
	local writes, open = {}, io.open
	io.open = function(path, mode)
		if path == "C:\\state\\pane-mode.txt" and mode == "w" then
			return { write = function(_, value) writes[#writes + 1] = value return true end, close = function() return true end }
		end
		return open(path, mode)
	end
	local ok, err = pcall(function()
		ctx.update()
		ctx.tab:set_zoomed(true)
		ctx.update()
		table.remove(ctx.tab.panes, 2)
		ctx.tab:set_zoomed(false)
		ctx.update()
	end)
	io.open = open
	assert(ok, err)
	eq(table.concat(writes, ","), "left")
end)

test("画面数: 壊れた記録は通知して 2 画面で起動する", function()
	local ctx = load { env = { YAZIPANE_STATE_DIR = "C:\\state" } }
	local open = io.open
	io.open = function(path, mode)
		if path == "C:\\state\\pane-mode.txt" and mode == "r" then
			return { read = function() return "invalid" end, close = function() return true end }
		end
		return open(path, mode)
	end
	local ok, err = pcall(ctx.handlers["gui-startup"])
	io.open = open
	assert(ok, err)
	eq(ctx.tab.zoomed, nil)
	eq(#ctx.toasts, 1)
end)

-- ---- エディタなどを開いている間だけ 1 画面にする ----

test("自動 1 画面: yazi 以外が続いたら 1 画面にし、yazi に戻ったら 2 画面に戻す", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "nvim.exe"
	ctx.update()
	eq(ctx.tab.zoomed, nil, "1 回目ではまだ切り替えない")
	ctx.update()
	eq(ctx.tab.zoomed, l, "2 回続いたら、そのペインを 1 画面にする")
	l.fg = "yazi.exe"
	ctx.update()
	eq(ctx.tab.zoomed, nil, "yazi に戻ったら 2 画面に戻す")
end)

test("自動 1 画面: 右のペインで開いたら右のペインを 1 画面にする", function()
	local ctx = load()
	local _, r = ctx.panes()
	r.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	eq(ctx.tab.zoomed, r, "右のペイン")
end)

test("自動 1 画面: 無効にしても手動の切り替えは yazi に伝わる", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.wezterm.GLOBAL.yazipane_auto_zoom = false
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	eq(ctx.tab.zoomed, nil)
	ctx.tab:set_zoomed(true)
	ctx.update()
	eq(table.concat(ctx.background, ";"), "ya.exe emit-to 11 plugin yazipane layout-single")
end)

test("自動 1 画面: 一瞬だけのもの・yazi が裏で起動するものでは切り替えない", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "pandoc.exe"
	ctx.update()
	l.fg = "yazi.exe"
	ctx.update()
	for _, name in ipairs({ "git.exe", "file.exe", "yazipane.exe", "ya.exe", "fd.exe", "rg.exe", "7z.exe", "ffmpeg.exe", "bat.exe" }) do
		l.fg = name
		ctx.update()
		ctx.update()
	end
	eq(ctx.tab.zoomed, nil, "切り替えない")
end)

test("自動 1 画面: 終了したプロセスが前面として残っていても数えない", function()
	local ctx = load { alive = {} }
	local l = ctx.panes()
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	eq(ctx.tab.zoomed, nil, "切り替えない")
end)

test("自動 1 画面: 開く前から自分で 1 画面にしていたら、閉じても 1 画面のまま", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.tab:set_zoomed(true)
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	l.fg = "yazi.exe"
	ctx.update()
	eq(ctx.tab.zoomed, l, "1 画面のまま")
end)

test("自動 1 画面: 開いている途中で自分で 2 画面に戻したら、閉じるまでそのまま", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	ctx.tab:set_zoomed(false)
	ctx.update()
	ctx.update()
	eq(ctx.tab.zoomed, nil, "もう一度 1 画面にはしない")
	l.fg = "yazi.exe"
	ctx.update()
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	eq(ctx.tab.zoomed, l, "閉じてからもう一度開いたら、また 1 画面にする")
end)

test("自動 1 画面: yazi が画面を譲ったら、前面のプロセスを待たずに 1 画面にし、戻った知らせですぐ 2 画面に戻す", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.update()
	l.yielded = true
	ctx.update()
	eq(ctx.tab.zoomed, nil, "終了かもしれないので、確かめ直すまで待つ")
	ctx.timers[#ctx.timers]()
	eq(ctx.tab.zoomed, l, "1 画面にする")
	ctx.update()
	l.yielded = false
	ctx.update()
	eq(ctx.tab.zoomed, l, "前面のプロセスが古くて yazi のままでも、すぐには戻さない")
	l.fg = "nvim.exe"
	ctx.update()
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_width", "80")
	eq(ctx.tab.zoomed, nil, "前面のプロセスが古くて nvim のままでも、戻った知らせで 2 画面に戻す")
	eq(#ctx.background, 0, "yazi の列は変えない")
end)

test("自動 1 画面: yazi が終了して代替画面を抜けたときは 1 画面にしない", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.update()
	l.yielded = true
	ctx.update()
	table.remove(ctx.tab.panes, 1)
	ctx.tab.active = ctx.tab.panes[1]
	ctx.timers[#ctx.timers]()
	eq(ctx.tab.zoomed, nil)
end)

test("自動 1 画面: すぐ終わって戻った知らせも無ければ、yazi が続いたところで 2 画面に戻す", function()
	local ctx = load()
	local l = ctx.panes()
	l.yielded = true
	ctx.update()
	ctx.timers[#ctx.timers]()
	l.yielded = false
	ctx.update()
	ctx.update()
	eq(ctx.tab.zoomed, l)
	ctx.update()
	eq(ctx.tab.zoomed, nil)
end)

test("自動 1 画面: ターミナルの中で nvim や yazi を開いても、シェルが動いている間は 2 画面に戻さない", function()
	-- シェルを開いている間も、前面のプロセスは yazi のまま報告されることがある（実機で確認）
	local children = { [1000] = { "file.exe" } }
	local ctx = load { children = children }
	local l = ctx.panes()
	ctx.update()
	l.yielded = true
	ctx.update()
	ctx.timers[#ctx.timers]()
	eq(ctx.tab.zoomed, l)
	children[1000] = { "cmd.exe" }
	l.yielded = false
	for _ = 1, 10 do ctx.update() end
	eq(ctx.tab.zoomed, l, "前面が yazi でも戻さない")
	l.fg = "yazi.exe"
	l.pid = 5555
	l.get_foreground_process_info = function() return { executable = "C:\\bin\\yazi.exe", pid = 5555, argv = { "yazi" } } end
	for _ = 1, 10 do ctx.update() end
	eq(ctx.tab.zoomed, l, "中で開いた別の yazi が前面でも戻さない")
	l.get_foreground_process_info = function() return nil end
	for _ = 1, 10 do ctx.update() end
	eq(ctx.tab.zoomed, l, "前面が分からなくても戻さない")
	children[1000] = { "file.exe" }
	for _ = 1, 4 do ctx.update() end
	eq(ctx.tab.zoomed, nil, "シェルが終わったら戻す")
end)

test("自動 1 画面: エディタが裏で git などを起動しても 2 画面に戻さない", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	l.fg = "git.exe"
	for _ = 1, 5 do ctx.update() end
	eq(ctx.tab.zoomed, l)
end)

test("自動 1 画面: 自分で 1 画面にしたときの幅の変化では 2 画面に戻さない", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.update()
	ctx.tab:set_zoomed(true)
	ctx.update()
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_width", "80")
	eq(ctx.tab.zoomed, l)
end)

test("自動 1 画面: 途中で自分で 2 画面 → 1 画面にしたら、列の切り替えを yazi に伝える", function()
	local ctx = load()
	local l = ctx.panes()
	l.fg = "nvim.exe"
	ctx.update()
	ctx.update()
	ctx.tab:set_zoomed(false)
	ctx.update()
	eq(#ctx.background, 0, "伝えていない 1 画面から戻しただけなら伝えない")
	ctx.tab:set_zoomed(true)
	ctx.update()
	eq(table.concat(ctx.background, ";"), "ya.exe emit-to 11 plugin yazipane layout-single")
	l.fg = "yazi.exe"
	ctx.update()
	eq(#ctx.background, 3, "伝えた 1 画面から戻ったら、両方を 2 画面用にする")
end)

-- ---- yazi への列の切り替えの通知 ----

test("フォーカス: 変化したときだけ両ペインに通知する", function()
	local ctx = load()
	local _, right = ctx.panes()
	ctx.update()
	eq(table.concat(ctx.focus_background, ";"), "ya.exe emit-to 11 plugin yazipane focus-on;ya.exe emit-to 12 plugin yazipane focus-off")
	ctx.focus_background = {}
	ctx.update()
	eq(#ctx.focus_background, 0, "変化しなければ再送しない")
	right:activate()
	ctx.update()
	eq(table.concat(ctx.focus_background, ";"), "ya.exe emit-to 11 plugin yazipane focus-off;ya.exe emit-to 12 plugin yazipane focus-on")
end)

test("1 画面にしたら、最大化したペインの yazi を本来の 3 列にし、2 画面に戻したら両方を 2 画面用にする", function()
	local ctx = load()
	ctx.panes()
	ctx.update()
	eq(#ctx.background, 0, "起動直後（2 画面）は伝えない")
	ctx.tab:set_zoomed(true)
	ctx.update()
	eq(table.concat(ctx.background, ";"), "ya.exe emit-to 11 plugin yazipane layout-single", "1 画面")
	ctx.background = {}
	ctx.tab:set_zoomed(false)
	ctx.update()
	eq(table.concat(ctx.background, ";"),
		"ya.exe emit-to 11 plugin yazipane layout-dual;ya.exe emit-to 12 plugin yazipane layout-dual", "2 画面")
	ctx.background = {}
	ctx.update()
	eq(#ctx.background, 0, "変わらなければ伝えない")
end)

test("ya.exe が無ければ、列を切り替えられないことを知らせる", function()
	local ctx = load { env = {} }
	ctx.panes()
	ctx.update()
	eq(#ctx.toasts, 0, "起動直後は知らせない")
	ctx.tab:set_zoomed(true)
	ctx.update()
	ctx.tab:set_zoomed(false)
	ctx.update()
	eq(#ctx.background, 0, "ya は呼ばない")
	eq(#ctx.toasts, 1, "1 回だけ知らせる")
end)

-- ---- Shift+F10 のメニュー位置（ペインの画面上の位置を書き出す） ----

test("定期的な確認: ペインの画面上の位置をファイルに書き、変わらなければ書き直さない", function()
	local ctx = load { env = { YAZIPANE_STATE_DIR = "C:\\state" } }
	ctx.panes(
		{ left = 0, top = 0, width = 40, height = 30, pixel_width = 400, pixel_height = 600 },
		{ left = 41, top = 0, width = 40, height = 30, pixel_width = 400, pixel_height = 600 }
	)
	local writes = {}
	local real_open = io.open
	io.open = function(path, mode)
		if path:match("\\pane%-%d+%.txt$") then
			return {
				write = function(_, ...) writes[#writes + 1] = { path = path, content = table.concat({ ... }) } end,
				close = function() end,
			}
		end
		return real_open(path, mode)
	end
	local ok1 = pcall(ctx.update)
	local first_count = #writes
	local ok2, err2 = pcall(ctx.update)
	io.open = real_open
	assert(ok1 and ok2, tostring(err2))
	eq(first_count, 2, "左右それぞれ 1 回ずつ書く")
	eq(#writes, 2, "変わっていなければ 2 回目は書き直さない")
	eq(writes[1].path, "C:\\state\\pane-11.txt", "左のファイル名")
	eq(writes[2].path, "C:\\state\\pane-12.txt", "右のファイル名")
	eq(writes[1].content, "0 0 40 30 400 600 10 10\n", "セル幅 10px・高さ 20px と、既定の余白（左右 1 セル・上下 0.5 セル）")
end)

test("定期的な確認: STATE_DIR が無ければ書かない", function()
	local ctx = load { env = {} }
	ctx.panes()
	local wrote = false
	local real_open = io.open
	io.open = function(path, mode)
		if path:match("\\pane%-%d+%.txt$") then
			wrote = true
		end
		return real_open(path, mode)
	end
	local ok = pcall(ctx.update)
	io.open = real_open
	assert(ok)
	eq(wrote, false, "書かない")
end)

test("ペイン位置: 書き込みに失敗したら次の確認で再試行する", function()
	local ctx = load { env = { YAZIPANE_STATE_DIR = "C:\\state" } }
	ctx.panes()
	local real_open, attempts = io.open, 0
	io.open = function(path, mode)
		if path:match("\\pane%-%d+%.txt$") then
			attempts = attempts + 1
			if attempts <= 2 then return nil end
			return { write = function() end, close = function() end }
		end
		return real_open(path, mode)
	end
	local ok, err = pcall(function() ctx.update() ctx.update() end)
	io.open = real_open
	assert(ok, tostring(err))
	eq(attempts, 4, "左右の書き込みを再試行")
end)

-- ---- 定期的な確認のタイマー ----

test("最初の update-status でタイマーを始め、動いている間は始め直さない", function()
	local ctx = load()
	ctx.panes()
	ctx.update()
	eq(#ctx.timers, 1, "タイマーを始める")
	ctx.timers[1]()
	eq(#ctx.timers, 2, "動くたびに次を予約する")
	ctx.update()
	eq(#ctx.timers, 2, "動いている間は始め直さない")
end)

test("タイマーが止まっていたら（最後に動いてから 2 秒より前）始め直し、古いタイマーは止まる", function()
	local ctx = load()
	ctx.panes()
	ctx.update()
	local old = ctx.timers[1]
	ctx.wezterm.GLOBAL.yazipane_timer_beat = os.time() - 10
	ctx.update()
	eq(#ctx.timers, 2, "始め直す")
	old()
	eq(#ctx.timers, 2, "古いタイマーは次を予約しない")
end)

test("Tab: yazi からの知らせで Ctrl+Tab と同じようにペインを移動し、Tab 自体は奪わない", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.handlers["user-var-changed"](ctx.window, l, "yazipane_switch", "1")
	eq(#ctx.actions, 1, "1 回だけ移動する")
	local a, ctrl_tab = ctx.actions[1].action, ctx.key("Tab", "CTRL")
	eq(a.action .. " " .. a.arg, ctrl_tab.action .. " " .. ctrl_tab.arg, "Ctrl+Tab と同じ動作")
	eq(ctx.key("Tab", nil), nil, "修飾なしの Tab は割り当てない")
end)

-- ---- 左右を同じ幅に戻す（Ctrl+Shift+E） ----

test("Ctrl+Shift+E: 左のペインの右端を動かして同じ幅にする", function()
	local ctx = load()
	local l = ctx.panes({ width = 30 }, { left = 31, width = 50 })
	ctx.key("e", "CTRL|SHIFT").callback(ctx.window, l)
	local a = ctx.actions[1]
	eq(a.action.action, "AdjustPaneSize", "動作")
	eq(a.action.arg[1] .. " " .. a.action.arg[2], "Right 10", "向きと量")
	eq(a.pane, l, "左のペイン")
end)

test("Ctrl+Shift+E: 1 画面のとき・同じ幅のときは何もしない", function()
	local ctx = load()
	local l = ctx.panes({ width = 40 }, { left = 41, width = 40 })
	ctx.key("e", "CTRL|SHIFT").callback(ctx.window, l)
	ctx.tab:set_zoomed(true)
	ctx.key("e", "CTRL|SHIFT").callback(ctx.window, l)
	eq(#ctx.actions, 0, "何もしない")
end)

test("F3: yazi からの知らせでペインを最大化し、解除したら元の 2 画面に戻す", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.update()
	ctx.preview(l, "on1")
	eq(ctx.tab.zoomed, l)
	ctx.update()
	ctx.preview(l, "off")
	eq(ctx.tab.zoomed, nil)
	ctx.update()
	eq(#ctx.background, 0, "列は yazi が自分で切り替えているので伝えない")
end)

test("F3: 既に 1 画面なら終了後も 1 画面のまま", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.tab:set_zoomed(true)
	ctx.update()
	ctx.preview(l, "on1")
	ctx.preview(l, "off")
	eq(ctx.tab.zoomed, l)
end)

test("F3: 途中で自分で 2 画面に戻してから、もう一度最大化して解除しても 2 画面に戻る", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.update()
	ctx.preview(l, "on1")
	ctx.tab:set_zoomed(false)
	ctx.update()
	ctx.preview(l, "on0")
	eq(ctx.tab.zoomed, l)
	ctx.preview(l, "off")
	eq(ctx.tab.zoomed, nil)
end)

test("F3: 終了したエディタが前面として残っていても、最大化と解除がペインにも伝わる", function()
	-- 前面のプロセスで yazi かを見分けていたときは、F3 が yazi だけに届いて 1 画面のまま残ることがあった
	local ctx = load { alive = { [1001] = true } }
	local l = ctx.panes()
	ctx.update()
	l.fg = "cmd.exe"
	eq(ctx.key("F3", nil), nil, "WezTerm のキーにはしない（エディタやシェルの F3 も奪わない）")
	ctx.preview(l, "on1")
	eq(ctx.tab.zoomed, l)
	ctx.update()
	ctx.preview(l, "off")
	eq(ctx.tab.zoomed, nil)
end)

test("F3: エディタから戻った直後で自動の 1 画面が残っていても、解除したら 2 画面に戻す", function()
	local ctx = load()
	local l = ctx.panes()
	ctx.update()
	l.yielded = true
	ctx.update()
	ctx.timers[#ctx.timers]()
	eq(ctx.tab.zoomed, l, "自動の 1 画面")
	l.yielded = false
	ctx.preview(l, "on1")
	eq(ctx.tab.zoomed, l)
	for _ = 1, 5 do ctx.update() end
	eq(ctx.tab.zoomed, l, "最大化している間は戻さない")
	ctx.preview(l, "off")
	eq(ctx.tab.zoomed, nil)
end)
-- ---- ウィンドウタイトル ----

test("ウィンドウタイトル: アクティブなペインのファイル名", function()
	local ctx = load()
	local title = ctx.handlers["format-window-title"]
	eq(title({ active_pane = { user_vars = { yazipane_filename = "日本語.txt" } } }), "日本語.txt — yazipane")
	eq(title({ active_pane = { user_vars = { yazipane_filename = "folder" }, is_zoomed = true } }), "folder — yazipane")
	eq(title({ active_pane = { user_vars = { yazipane_filename = "" } } }), "yazipane")
	eq(title({ active_pane = {} }), "yazipane")
end)

-- ---- 普段の設定との合成 ----

--- 普段の WezTerm 設定を一時ファイルに書いて、その設定で読み込む
local function load_with_user(source)
	local path = (real_getenv("TEMP") or ".") .. "\\yazipane-wezterm-test-" .. tostring(os.time()) .. "-" .. tostring(math.random(1e9)) .. ".lua"
	local f = assert(io.open(path, "w"))
	f:write(source)
	f:close()
	local ctx = load { env = { YAZIPANE_USER_WEZTERM = path } }
	os.remove(path)
	return ctx
end

test("普段の設定: フォントなどは普段のものを使い、yazipane に必要なものだけ上書きする", function()
	local ctx = load_with_user([[return { font_size = 12, enable_scroll_bar = true, enable_kitty_keyboard = true, inactive_pane_hsb = { brightness = 0.9 } }]])
	eq(ctx.config.font_size, 12, "普段の設定")
	eq(ctx.config.enable_scroll_bar, false, "yazipane が上書きする")
	eq(ctx.config.enable_kitty_keyboard, false, "拡張キー入力を無効にする")
	eq(ctx.config.automatically_reload_config, false, "自動では読み直さない")
	eq(ctx.config.inactive_pane_hsb.brightness, 0.9, "普段の設定にあればそちら")
end)

test("普段のキー割り当て: 残すが、yazipane のキーと重なるもの（mods の書き順が違っても）は yazipane を優先する", function()
	local ctx = load_with_user([[return { keys = {
		{ key = "a", mods = "CTRL", action = "user-a" },
		{ key = "Tab", mods = "CTRL", action = "user-tab" },
		{ key = "e", mods = "SHIFT|CTRL", action = "user-e" },
	} }]])
	local actions = {}
	for _, k in ipairs(ctx.config.keys) do
		actions[#actions + 1] = type(k.action) == "string" and k.action or (k.action.action or "callback")
	end
	eq(table.concat(actions, ","), "user-a,ActivatePaneDirection,ActivatePaneDirection,callback", "キー割り当て")
end)

test("普段の設定: 読めなければ記録して、yazipane の設定だけで動く", function()
	local ctx = load_with_user([[error("壊れている")]])
	eq(#ctx.errors, 1, "記録する")
	eq(ctx.config.enable_scroll_bar, false, "yazipane の設定")
end)

test("普段の設定が無くても、yazipane のキーだけで動く", function()
	local ctx = load()
	eq(#ctx.config.keys, 3, "Ctrl+Tab / Ctrl+Shift+Tab / Ctrl+Shift+E")
	eq(ctx.config.inactive_pane_hsb.brightness, 0.5, "非アクティブなペインを暗くする")
end)

T.finish()
