--- yazipane-text: Shift_JIS / EUC-JP / UTF-16 のテキストも文字化けさせずにプレビューする。
--- yazi の既定の表示（code）は UTF-8 しか読めないため、UTF-8 でないものだけを yazipane.exe --decode で変換する。
--- bat があれば色を付ける。変換できないものは code に任せる。

-- 型定義（tools/lua-check.ps1）にまだ無い yazi 26.9 の API（Fd:read / ya.drop / ui.lines、Command.NULL の型）を使う
---@diagnostic disable: undefined-field, param-type-mismatch

local M = {}

local EXE = os.getenv("YAZIPANE_EXE")
-- 文字コードを調べる範囲（internal/commands/decode.go の decodeSampleSize と同じ）
local SAMPLE = 256 * 1024

--- 先頭が UTF-8 として読めず、変換を試す必要があるか
local function needs_decode(path)
	local fd = fs.access():read(true):open(Url(path))
	if not fd then return false end
	local parts, size = {}, 0
	while size < SAMPLE do
		local chunk = fd:read(SAMPLE - size)
		if not chunk or chunk == "" then break end
		parts[#parts + 1] = chunk
		size = size + #chunk
	end
	ya.drop(fd)

	local head = table.concat(parts)
	-- UTF-16 は NUL を含むので、バイナリかどうかより先に BOM で見分ける
	local bom = head:sub(1, 2)
	if bom == "\xff\xfe" or bom == "\xfe\xff" then return true end
	if head:find("\0", 1, true) then return false end
	local ok, pos = utf8.len(head)
	-- 範囲の終わりで切れた文字は、壊れているとはみなさない
	return not ok and not (size >= SAMPLE and pos > size - 3)
end

local function decoder(path, count)
	return Command(EXE):arg({ "--decode", path, tostring(count) }):stdout(Command.PIPED):stderr(Command.NULL)
end

--- 変換しながら bat で色を付ける。bat が無い・失敗したときは nil
local function colored(path, name, count)
	local src = decoder(path, count):spawn()
	if not src then return end
	-- 配色は yazi の既定の表示と同じく、ターミナルの色を使う
	local bat = Command("bat")
		:arg({ "--no-config", "--plain", "--color=always", "--paging=never", "--wrap=never", "--tabs=0", "--theme=ansi" })
		:arg({ "--file-name=" .. name })
		:stdin(src:take_stdout())
		:stdout(Command.PIPED)
		:stderr(Command.NULL)
		:spawn()
	if not bat then
		src:start_kill()
		return
	end
	local out = bat:wait_with_output()
	local status = src:wait()
	if out and out.status.success and status and status.success then return out.stdout end
end

local function plain(path, count)
	local out = decoder(path, count):output()
	if out and out.status.success then return out.stdout end
end

function M:peek(job)
	local path = tostring(job.file.path)
	if not EXE or EXE == "" or not needs_decode(path) then
		return require("code"):peek(job)
	end

	local count = job.skip + job.area.h
	local text, ansi = colored(path, tostring(job.file.name), count), true
	if not text then
		text, ansi = plain(path, count), false
	end
	if not text then
		return require("code"):peek(job)
	end

	local lines = ui.lines(text, { ansi = ansi, tab_size = rt.preview.tab_size, wrap = rt.preview.wrap, width = job.area.w })
	if job.skip > 0 and #lines < count then
		return ya.emit("peek", { math.max(0, #lines - job.area.h), only_if = job.file.url, upper_bound = true })
	end
	local shown = {}
	for i = job.skip + 1, math.min(#lines, count) do
		shown[#shown + 1] = lines[i]
	end
	ya.preview_widget(job, ui.Text(shown):area(job.area))
end

function M:seek(job) require("code"):seek(job) end

return M
