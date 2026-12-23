local yazipane = require("yazipane")
yazipane:setup()

-- y / x でヤンクした内容を反対ペインにも引き継ぐ（左で y → 右で p ができる）。
-- yazi 組み込みの session プラグインの機能。普段の init.lua でも設定済みの場合に二重登録で止まらないよう pcall で囲む。
pcall(function() require("session"):setup { sync_yanked = true } end)

local function base64(text)
	local alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	local parts = {}
	for i = 1, #text, 3 do
		local a, b, c = text:byte(i, i + 2)
		local n = a * 65536 + (b or 0) * 256 + (c or 0)
		local function char(shift) return alphabet:sub((n >> shift & 63) + 1, (n >> shift & 63) + 1) end
		parts[#parts + 1] = char(18) .. char(12) .. (b and char(6) or "=") .. (c and char(0) or "=")
	end
	return table.concat(parts)
end

-- WezTerm に画面の状態を知らせ、入力画面から一覧へ戻ったときだけ IME をオフにする。
-- 描画中に外部コマンドを起動せず、アクティブなペインかどうかは WezTerm 側で確かめる。
-- エディタやシェルの中から起動された yazi は知らせない（ペインの yazi に戻ったと取り違えて 2 画面に戻ってしまう）。
if not yazipane.nested and Root and type(Root.redraw) == "function" then
	local redraw = Root.redraw
	local last_layer, last_name, last_width
	function Root:redraw()
		---@diagnostic disable-next-line: undefined-field
		local layer = tostring(cx.layer)
		if layer ~= last_layer then
			last_layer = layer
			local value = layer == "mgr" and "bWdy" or "b3RoZXI="
			io.stdout:write("\27]1337;SetUserVar=yazipane_layer=" .. value .. "\7")
			io.stdout:flush()
		end
		-- エディタなどから戻ったとき、WezTerm がすぐ 2 画面に戻せるよう、画面の幅の変化を知らせる
		-- （画面を譲っている間は描画されないので、1 画面になった後の変化は戻ったときに初めて届く）
		local width = self._area and self._area.w
		if width and width ~= last_width then
			last_width = width
			io.stdout:write("\27]1337;SetUserVar=yazipane_width=" .. base64(tostring(width)) .. "\7")
			io.stdout:flush()
		end
		local hovered = cx.active and cx.active.current and cx.active.current.hovered
		local name = hovered and hovered.name or ""
		if name ~= last_name then
			last_name = name
			io.stdout:write("\27]1337;SetUserVar=yazipane_filename=" .. base64(name) .. "\7")
			io.stdout:flush()
		end
		return redraw(self)
	end
end

-- ---- マウス（現在のフォルダの列だけを対象にする。親フォルダ / プレビューの列は yazi の既定のまま） ----

-- 左ボタンを押した位置がファイルの行の上だったか（ドラッグをそこから始めたときだけ、ほかのアプリへのドラッグにする）
local yazipane_press_on_file = false

-- Shift+F10（マウスを動かさない）でもメニューをカーソル位置のファイルの上に出せるよう、
-- 描画のたびにファイル一覧の列の左上のセル位置を覚えておく（クリックしていなくても、カーソル移動だけで常に最新になる）。
-- yazi のカスタムコンポーネント（yazipane-picker 等）と同じく :redraw が呼ばれる前提だが、
-- 無い版では静かに諦め、クリックしたときだけ覚える（そちらは今までどおり）。
if type(Current.redraw) == "function" then
	local yazipane_current_redraw = Current.redraw
	function Current:redraw()
		if self._area then
			pcall(yazipane.cache_file_area, self._area.x, self._area.y)
		end
		return yazipane_current_redraw(self)
	end
end

local yazipane_current_click = Current.click
function Current:click(event, up)
	-- yazi の内部フィールドに依存しているので、読めない版では yazi の既定の動作に任せる
	if not (self._area and self._folder and self._folder.window) then
		return yazipane_current_click(self, event, up)
	end
	-- Shift+F10（マウスを動かさない）でもメニューをカーソル位置のファイルの上に出せるよう、
	-- ファイル一覧の列の左上のセル位置を覚えておく（キー操作時はマウス位置が分からないため）
	pcall(yazipane.cache_file_area, self._area.x, self._area.y)
	local y = event.y - self._area.y + 1
	local file = self._folder.window[y]

	if event.is_left then
		yazipane_press_on_file = not up and file ~= nil
	end

	-- 右クリックで Windows の右クリックメニューを出す（既定ではカーソル移動 + 開く）
	if event.is_right then
		if not up and file then
			ya.emit("reveal", { file.url })
			ya.emit("plugin", { "yazipane", "menu" })
		end
		return
	end
	return yazipane_current_click(self, event, up)
end

-- ドラッグでほかのアプリへファイルを渡す（WezTerm は yazi 組み込みのドラッグに対応していないため、Windows 標準のドラッグを使う）
function Current:drag(event)
	if yazipane_press_on_file then
		ya.emit("plugin", { "yazipane", "drag" })
	end
end
