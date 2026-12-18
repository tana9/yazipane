-- yazipane-text（UTF-8 以外のテキストのプレビュー）のテスト。yazi の API を偽物に差し替える。
local PLUGIN = assert(arg[1], "yazipane-text.yazi/main.lua のパスを指定してください")
local T = dofile((arg[0]:match("^(.*)[/\\]") or ".") .. "/testing.lua")("Lua（テキストのプレビュー）")
local test, eq = T.test, T.eq

local SJIS = "\x93\xfa\x96\x7b\n"

--- プラグインを読み込んで peek を呼ぶ。opts: data（ファイルの中身）、decoded（--decode の出力。false で失敗）、
--- bat（false で bat なし、"fail" で失敗）、skip、exe（false で未設定）
local function peek(opts)
	local ctx = { commands = {}, code = 0, emits = {} }
	local getenv = os.getenv
	os.getenv = function(name)
		if name == "YAZIPANE_EXE" then return opts.exe ~= false and "yazipane.exe" or nil end
		return getenv(name)
	end

	Url = function(path) return path end
	fs = { access = function()
		local data = opts.data
		local fd = { read = function(_, n)
			-- 1 回で全部は読めないことがある
			local chunk = data:sub(1, math.min(n, 1000))
			data = data:sub(#chunk + 1)
			return chunk
		end }
		local access = {}
		function access:read() return self end
		function access:open() return fd end
		return access
	end }

	local decoded = opts.decoded
	local function result(name)
		if name == "bat" then return { status = { success = opts.bat ~= "fail" }, stdout = "色:" .. (decoded or "") } end
		return { status = { success = decoded ~= false }, stdout = decoded or "" }
	end
	Command = setmetatable({ PIPED = 1, NULL = 2 }, { __call = function(_, name)
		local c = { args = {} }
		function c:arg(a) for _, v in ipairs(a) do self.args[#self.args + 1] = v end return self end
		function c:stdin() return self end
		function c:stdout() return self end
		function c:stderr() return self end
		local function record() ctx.commands[#ctx.commands + 1] = name .. " " .. table.concat(c.args, " ") end
		function c:output() record() return result(name) end
		function c:spawn()
			if name == "bat" and opts.bat == false then return nil, "見つからない" end
			record()
			return {
				take_stdout = function() return {} end,
				start_kill = function() ctx.killed = true end,
				wait = function() return result(name).status end,
				wait_with_output = function() return result(name) end,
			}
		end
		return c
	end })
	rt = { preview = { tab_size = 4, wrap = "no" } }
	ui = {
		lines = function(text, o)
			ctx.ansi = o.ansi
			local lines = {}
			for line in text:gmatch("[^\n]+") do lines[#lines + 1] = line end
			return lines
		end,
		Text = function(lines) return { area = function() return lines end } end,
	}
	ya = {
		drop = function() end,
		emit = function(name, args) ctx.emits[#ctx.emits + 1] = { name, args } end,
		preview_widget = function(_, lines) ctx.shown = table.concat(lines, "|") end,
	}
	package.loaded["code"] = { peek = function() ctx.code = ctx.code + 1 end }

	local ok, err = pcall(function()
		dofile(PLUGIN):peek { file = { path = "C:\\a.cs", name = "a.cs", url = "C:\\a.cs" }, skip = opts.skip or 0, area = { w = 80, h = 2 } }
	end)
	os.getenv = getenv
	if not ok then error(err, 0) end
	return ctx
end

test("UTF-8 は既定の表示に任せ、exe を呼ばない", function()
	for _, data in ipairs { "", "hello\n", "日本語\n", "a\0" .. SJIS } do
		local ctx = peek { data = data }
		eq(ctx.code, 1)
		eq(#ctx.commands, 0)
	end
end)

test("調べる範囲の終わりで切れた UTF-8 は既定の表示に任せる", function()
	local ctx = peek { data = "a" .. ("あ"):rep(100000) }
	eq(ctx.code, 1)
	eq(#ctx.commands, 0)
end)

test("Shift_JIS は変換して bat で色を付ける", function()
	local ctx = peek { data = SJIS, decoded = "日本\n2\n" }
	eq(ctx.commands[1], "yazipane.exe --decode C:\\a.cs 2")
	eq(ctx.commands[2]:match("^bat .*%-%-file%-name=a%.cs$") ~= nil, true, "bat の引数")
	eq(ctx.shown, "色:日本|2")
	eq(ctx.ansi, true)
	eq(ctx.code, 0)
end)

test("UTF-16 は BOM で見分けて変換する", function()
	for _, data in ipairs { "\xff\xfea\0", "\xfe\xff\0a" } do
		local ctx = peek { data = data, decoded = "a\n" }
		eq(ctx.shown, "色:a")
		eq(ctx.code, 0)
	end
end)

test("bat が無い・失敗したら色なしで表示する", function()
	for _, bat in ipairs { false, "fail" } do
		local ctx = peek { data = SJIS, decoded = "日本\n", bat = bat }
		eq(ctx.shown, "日本")
		eq(ctx.ansi, false)
		eq(ctx.code, 0)
	end
	eq(peek({ data = SJIS, decoded = "日本\n", bat = false }).killed, true, "待たせたままの exe を終わらせる")
end)

test("変換できない・exe が無ければ既定の表示に戻す", function()
	eq(peek({ data = SJIS, decoded = false }).code, 1)
	local ctx = peek { data = SJIS, exe = false }
	eq(ctx.code, 1)
	eq(#ctx.commands, 0)
end)

test("スクロールした位置から表示する", function()
	local ctx = peek { data = SJIS, decoded = "1\n2\n3\n", skip = 1 }
	eq(ctx.commands[1], "yazipane.exe --decode C:\\a.cs 3")
	eq(ctx.shown, "2|3")
end)

test("末尾を越えたスクロールは戻す", function()
	local ctx = peek { data = SJIS, decoded = "1\n2\n3\n", skip = 5 }
	eq(ctx.shown, nil)
	eq(ctx.emits[1][1], "peek")
	eq(ctx.emits[1][2][1], 1)
	eq(ctx.emits[1][2].upper_bound, true)
end)

T.finish()
