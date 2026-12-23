local INIT = assert(arg[1], "init.lua のパスを指定してください")
local T = dofile((arg[0]:match("^(.*)[/\\]") or ".") .. "/testing.lua")("Lua（初期化）")
local test, eq = T.test, T.eq

test("画面の状態が変わったときだけ WezTerm に知らせる", function()
	local stdout, preload, loaded = io.stdout, package.preload["yazipane"], package.loaded["yazipane"]
	local session_preload, session_loaded = package.preload["session"], package.loaded["session"]
	local writes, redraws = {}, 0
	io.stdout = {
		write = function(_, text) writes[#writes + 1] = text end,
		flush = function() end,
	}
	package.loaded["yazipane"], package.loaded["session"] = nil, nil
	package.preload["yazipane"] = function() return { setup = function() end } end
	package.preload["session"] = function() return { setup = function() end } end
	Root = { redraw = function() redraws = redraws + 1 return "描画" end }
	Current = { click = function() end }
	cx = { layer = "mgr", active = { current = {} } }
	local ok, err = pcall(function()
		dofile(INIT)
		eq(Root:redraw(), "描画")
		Root:redraw()
		cx.layer = "input"
		Root:redraw()
		cx.layer = "mgr"
		Root:redraw()
	end)
	io.stdout, package.preload["yazipane"], package.loaded["yazipane"] = stdout, preload, loaded
	package.preload["session"], package.loaded["session"] = session_preload, session_loaded
	if not ok then error(err) end
	eq(redraws, 4)
	eq(table.concat(writes), "\27]1337;SetUserVar=yazipane_layer=bWdy\7"
		.. "\27]1337;SetUserVar=yazipane_filename=\7"
		.. "\27]1337;SetUserVar=yazipane_layer=b3RoZXI=\7"
		.. "\27]1337;SetUserVar=yazipane_layer=bWdy\7")
end)

test("カーソル位置の名前を変更時だけ安全に WezTerm に知らせる", function()
	local stdout, preload, loaded = io.stdout, package.preload["yazipane"], package.loaded["yazipane"]
	local session_preload, session_loaded = package.preload["session"], package.loaded["session"]
	local writes = {}
	io.stdout = { write = function(_, text) writes[#writes + 1] = text end, flush = function() end }
	package.loaded["yazipane"], package.loaded["session"] = nil, nil
	package.preload["yazipane"] = function() return { setup = function() end } end
	package.preload["session"] = function() return { setup = function() end } end
	Root = { redraw = function() end }
	Current = { click = function() end }
	cx = { layer = "mgr", active = { current = { hovered = { name = "日本語.txt" } } } }
	local ok, err = pcall(function()
		dofile(INIT)
		Root:redraw()
		Root:redraw()
		cx.active.current.hovered = { name = "a\7b" }
		Root:redraw()
		cx.active.current.hovered = nil
		Root:redraw()
	end)
	io.stdout, package.preload["yazipane"], package.loaded["yazipane"] = stdout, preload, loaded
	package.preload["session"], package.loaded["session"] = session_preload, session_loaded
	if not ok then error(err) end
	eq(table.concat(writes), "\27]1337;SetUserVar=yazipane_layer=bWdy\7"
		.. "\27]1337;SetUserVar=yazipane_filename=5pel5pys6KqeLnR4dA==\7"
		.. "\27]1337;SetUserVar=yazipane_filename=YQdi\7"
		.. "\27]1337;SetUserVar=yazipane_filename=\7")
end)

test("画面の幅が変わったときだけ WezTerm に知らせる", function()
	local stdout, preload, loaded = io.stdout, package.preload["yazipane"], package.loaded["yazipane"]
	local writes = {}
	io.stdout = { write = function(_, text) writes[#writes + 1] = text end, flush = function() end }
	package.loaded["yazipane"] = nil
	package.preload["yazipane"] = function() return { setup = function() end } end
	Root = { redraw = function() end, _area = { w = 40 } }
	Current = { click = function() end }
	cx = { layer = "mgr", active = { current = {} } }
	local ok, err = pcall(function()
		dofile(INIT)
		Root:redraw()
		Root:redraw()
		Root._area = { w = 80 }
		Root:redraw()
	end)
	io.stdout, package.preload["yazipane"], package.loaded["yazipane"] = stdout, preload, loaded
	if not ok then error(err) end
	local widths = {}
	for value in table.concat(writes):gmatch("yazipane_width=([^\7]*)\7") do widths[#widths + 1] = value end
	eq(table.concat(widths, ","), "NDA=,ODA=")
end)

test("ペインの中で起動された yazi は WezTerm に知らせない", function()
	local stdout, preload, loaded = io.stdout, package.preload["yazipane"], package.loaded["yazipane"]
	local writes = {}
	io.stdout = { write = function(_, text) writes[#writes + 1] = text end, flush = function() end }
	package.loaded["yazipane"] = nil
	package.preload["yazipane"] = function() return { setup = function() end, nested = true } end
	Root = { redraw = function() return "描画" end, _area = { w = 40 } }
	Current = { click = function() end }
	cx = { layer = "mgr", active = { current = {} } }
	local ok, err = pcall(function()
		dofile(INIT)
		eq(Root:redraw(), "描画")
	end)
	io.stdout, package.preload["yazipane"], package.loaded["yazipane"] = stdout, preload, loaded
	if not ok then error(err) end
	eq(#writes, 0)
end)

T.finish()
