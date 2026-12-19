-- 名前付きの組の保存 / 復元 / 削除。

--- yazipane.exe --pairs list の出力（1 行に「名前\t左\t右」）を読む
local function parse_pairs(out)
	local list = {}
	for line in out:gmatch("[^\r\n]+") do
		local name, left, right = line:match("^([^\t]+)\t([^\t]+)\t([^\t]+)$")
		if name then list[#list + 1] = { name = name, left = left, right = right } end
	end
	return list
end

local function run(deps)
	local require_exe, choose_candidates, run_exe = deps.require_exe, deps.choose, deps.run_exe
	local notify, failure, peer_dest = deps.notify, deps.failure, deps.peer_dest
	local get_cwd, send_cd, SIDE = deps.get_cwd, deps.send_cd, deps.side
	if not require_exe() then return end
	local mode = choose_candidates({
		{ on = "s", desc = "今の左右のフォルダを保存" },
		{ on = "o", desc = "保存した組を開く" },
		{ on = "d", desc = "保存した組を削除" },
		{ on = "f", desc = "名前で絞り込んで開く" },
		{ on = "r", desc = "最近開いた順に表示" },
	}, "フォルダの組")
	if not mode then return end
	local code, out, err = run_exe({ "--pairs", mode == 5 and "list-recent" or "list" })
	if code ~= 0 then return notify("保存した組を読めません: " .. failure(code, out, err), "error") end
	-- 一覧は出せたが、読めずに除いた組のファイルがある（標準エラー出力にその説明が来る）
	if err and err ~= "" then notify(err, "warn", 8) end
	local pairs = parse_pairs(out)
	if mode == 1 then
		local peer = peer_dest(true)
		if not peer then return end
		local current = get_cwd()
		local left, right = current, peer
		if SIDE == "right" then left, right = peer, current end
		if SIDE ~= "left" and SIDE ~= "right" then return notify("ペインの位置が分かりません", "error") end
		local name, event = ya.input { title = "フォルダの組の名前", pos = { "center", w = 50 } }
		if event ~= 1 or not name or name == "" then return end
		-- yazipane.exe は名前の大文字・小文字を区別せずに保存する。Lua の lower() は ASCII しか小文字にしない
		-- （全角英字などを取りこぼす）ので、同じ名前かどうかは yazipane.exe に判定させる
		local checked, found, reason = run_exe({ "--pairs", "exists", name })
		if checked ~= 0 then return notify("保存できません: " .. failure(checked, found, reason), "error") end
		if found == "yes" and not ya.confirm { title = "上書き", body = "同じ名前の組を上書きしますか？", pos = { "center", w = 50, h = 6 } } then return end
		local saved, output, problem = run_exe({ "--pairs", "save", name, left, right })
		if saved ~= 0 then return notify("保存できません: " .. failure(saved, output, problem), "error") end
		return notify("フォルダの組を保存しました: " .. name)
	end
	if #pairs == 0 then return notify("保存されたフォルダの組はありません", "warn") end
	if mode == 4 then
		local query, event = ya.input { title = "組の名前で絞り込み", pos = { "center", w = 50 } }
		if event ~= 1 or not query then return end
		-- Lua の lower() は全角の英字などを小文字にしないので、yazipane.exe に絞り込ませる
		local filtered, matched, reason = run_exe({ "--pairs", "list", query })
		if filtered ~= 0 then return notify("組を絞り込めません: " .. failure(filtered, matched, reason), "error") end
		pairs = parse_pairs(matched)
		if #pairs == 0 then return notify("該当するフォルダの組はありません", "warn") end
	end
	local chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	local page, pair = 1, nil
	local pages = math.ceil(#pairs / #chars)
	while not pair do
		local cands = {}
		local first = (page - 1) * #chars + 1
		local count = math.min(#chars, #pairs - first + 1)
		for i = 1, count do
			local p = pairs[first + i - 1]
			cands[i] = { on = chars:sub(i, i), desc = p.name .. "  " .. p.left .. " │ " .. p.right }
		end
		local prev, next_page
		if page > 1 then
			cands[#cands + 1] = { on = "<PageUp>", desc = "前のページ" }
			prev = #cands
		end
		if page < pages then
			cands[#cands + 1] = { on = "<PageDown>", desc = "次のページ" }
			next_page = #cands
		end
		local title = mode == 3 and "削除する組" or "開く組"
		if pages > 1 then title = string.format("%s (%d/%d)", title, page, pages) end
		local i = choose_candidates(cands, title)
		if not i then return end
		if i == prev then page = page - 1
		elseif i == next_page then page = page + 1
		else pair = pairs[first + i - 1] end
	end
	if mode == 3 then
		if not ya.confirm { title = "削除", body = pair.name .. " を削除しますか？", pos = { "center", w = 50, h = 6 } } then return end
		local deleted, output, problem = run_exe({ "--pairs", "delete", pair.name })
		if deleted ~= 0 then return notify("削除できません: " .. failure(deleted, output, problem), "error") end
		return notify("フォルダの組を削除しました: " .. pair.name)
	end
	if not peer_dest(true) then return end
	local left = fs.cha(Url(pair.left), true)
	local right = fs.cha(Url(pair.right), true)
	if not left or not left.is_dir or not right or not right.is_dir then
		local missing = {}
		if not left or not left.is_dir then missing[#missing + 1] = "左: " .. pair.left end
		if not right or not right.is_dir then missing[#missing + 1] = "右: " .. pair.right end
		return notify("保存されたフォルダを開けません: " .. table.concat(missing, " / "), "error", 8)
	end
	local current, peer = pair.left, pair.right
	if SIDE == "right" then current, peer = pair.right, pair.left end
	if SIDE ~= "left" and SIDE ~= "right" then return notify("ペインの位置が分かりません", "error") end
	send_cd(peer)
	ya.emit("cd", { current, raw = true })
	-- 履歴は補助情報なので、記録失敗で復元を失敗にしない。
	pcall(run_exe, { "--pairs", "used", pair.name })
end


return { run = run }
