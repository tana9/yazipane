-- 長い一覧を上下に動かして確認し、選択するかを尋ねる。
-- 色・枠・見出しは yazipane-picker に合わせる（枠と見出しは [pick]、操作の説明は [which]）。
-- picker の関数は使わない: 描画（sync context）の中で別のプラグインを require すると、yazi では一覧を出せなかった。
-- picker の theme() / rounded_border / title_on_border を変えたら、こちらも合わせる。

local TITLE = "左右の違い"

local function theme()
	local plain = ui.Style()
	local function style(section, name)
		local ok, s = pcall(function() return th[section][name] end)
		return ok and s ~= nil and type(s) ~= "string" and s or plain
	end
	return {
		border = style("pick", "border"),
		inactive = style("pick", "inactive"),
		active = style("pick", "active"),
		separator_style = style("which", "separator_style"),
	}
end

local show = ya.sync(function(state, lines, title, hint, navigation)
	if not (Modal and Modal.children_add and Modal.children_remove) then return nil end
	local t = theme()
	local component = { _id = "yazipane-report", offset = 0, cursor = navigation and 1 or nil, lines = lines, hint = hint }
	function component:new(area) return setmetatable({ area = area }, { __index = self }) end
	function component:reflow() return { self } end
	function component:redraw()
		local a = self.area
		local lines = self.lines
		if a.w < 4 or a.h < 4 then return {} end
		local height = math.min(#lines + 1, a.h - 2)
		local box = ui.Rect { x = a.x, y = a.y + a.h - height - 2, w = a.w, h = height + 2 }
		local inner = ui.Rect { x = box.x + 1, y = box.y + 1, w = box.w - 2, h = height }
		local offset = math.min(self.offset, math.max(0, #lines - height + 1))
		if self.cursor then
			offset = math.max(0, math.min(offset, self.cursor - 1))
			offset = math.max(offset, self.cursor - (height - 1))
			self.offset = offset
		end
		local text = { ui.Line(self.hint):style(t.separator_style) }
		for i = 1, height - 1 do
			local line = lines[offset + i]
			if line then text[#text + 1] = ui.Line(line):style(self.cursor == offset + i and t.active or t.inactive) end
		end
		local elements = {
			ui.Clear(box),
			-- 角丸の枠（ui.Border.ROUNDED はドキュメントにあるが型定義に無い）
			---@diagnostic disable-next-line: undefined-field
			ui.Border(ui.Edge.ALL):type(ui.Border.ROUNDED):style(t.border):area(box),
			ui.Text(text):area(inner),
		}
		-- 枠の上辺に見出しを重ねて描く（ui.Border には見出しを付ける API が無い）
		if box.w >= 6 then
			elements[#elements + 1] = ui.Text(" " .. title .. " "):style(t.border)
				:area(ui.Rect { x = box.x + 2, y = box.y, w = box.w - 4, h = 1 })
		end
		return elements
	end
	local id = Modal:children_add(component, 1000)
	state.report = component
	ui.render()
	return id
end)

local update = ya.sync(function(state, offset, lines, hint, cursor)
	if state.report then
		state.report.offset = offset
		state.report.lines = lines
		state.report.hint = hint
		state.report.cursor = cursor
		ui.render()
	end
end)

local hide = ya.sync(function(state, id)
	Modal:children_remove(id)
	state.report = nil
	ui.render()
end)

local function view(lines, options)
	options = options or {}
	local title = options.title or TITLE
	local hint = options.hint or "↑↓: 移動  S: こちらの新しい項目を選択  Esc: 閉じる"
	local groups, group = options.groups, 1
	local navigation = options.navigation == true
	local function group_lines()
		local items = groups[group].lines
		return #items > 0 and items or { "該当する項目はありません" }
	end
	local function current_hint()
		return groups and ("Tab: " .. groups[group].name .. "  ↑↓: 移動  " .. (navigation and "Enter: 表示  " or "") .. "S: 選択  Esc: 閉じる") or hint
	end
	if groups then lines = group_lines() end
	local ok, id = pcall(show, lines, title, current_hint(), navigation)
	if not ok or not id then
		-- 確認の画面の本文は既定で中央寄せになり行頭がそろわないので、左寄せにする
		local body = ui.Text(table.concat(lines, "\n")):align(ui.Align.LEFT)
		local confirmed = ya.confirm { title = title, body = body, pos = { "center", w = 70, h = 20 } }
		return confirmed, groups and 1 or nil
	end
	local offset = 0
	local cursor = navigation and 1 or nil
	local success, result, selected_group, selected_line = pcall(function()
		while true do
			local key = ya.which { silent = true, cands = {
				{ on = "<Up>" }, { on = "<Down>" }, { on = "<PageUp>" }, { on = "<PageDown>" },
				{ on = "s" }, { on = "<Enter>" }, { on = "<Tab>" },
			} }
			if not key then return false end
			if key == 6 then return false, group, cursor end
			if key == 5 then return true, group end
			if key == 7 and groups then
				group = group % #groups + 1
				lines = group_lines()
				offset = 0
				cursor = navigation and 1 or nil
				update(offset, lines, current_hint(), cursor)
			end
			local delta = ({ -1, 1, -8, 8 })[key]
			if delta then
				if navigation then cursor = math.max(1, math.min(#lines, cursor + delta))
				else offset = math.max(0, math.min(#lines - 1, offset + delta)) end
				update(offset, lines, current_hint(), cursor)
			end
		end
	end)
	pcall(hide, id)
	if not success then error(result) end
	return result, selected_group, selected_line
end

return { view = view }
