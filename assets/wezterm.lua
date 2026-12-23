-- yazipane 専用の WezTerm 設定（yazipane.exe が書き出す。直接編集しても次回起動時に上書きされる）
local wezterm = require 'wezterm'
local mux = wezterm.mux
local act = wezterm.action

local config = wezterm.config_builder()

local yazi = os.getenv 'YAZIPANE_YAZI' or 'yazi'
local left_dir = os.getenv 'YAZIPANE_LEFT_DIR' or wezterm.home_dir
local right_dir = os.getenv 'YAZIPANE_RIGHT_DIR' or left_dir
local left_id = os.getenv 'YAZIPANE_LEFT_ID' or '1'
local right_id = os.getenv 'YAZIPANE_RIGHT_ID' or '2'

-- Windows の WezTerm は起動時にレジストリのユーザー環境変数で自身の環境を上書きするため、
-- yazipane.exe からは YAZIPANE_CONFIG_HOME という別名で受け取り、ここで YAZI_CONFIG_HOME に詰め替える
local function pane_env(peer, side, id, zoomed)
  -- ターミナルへの切り替え（Alt+T）で開くシェル。普段の WezTerm と同じものにする（引数はタブ区切り）
  local shell = config.default_prog
  return {
    YAZIPANE_SHELL = shell and #shell > 0 and table.concat(shell, '\t') or '',
    YAZI_CONFIG_HOME = os.getenv 'YAZIPANE_CONFIG_HOME',
    YAZIPANE_USER_CONFIG_HOME = os.getenv 'YAZIPANE_USER_CONFIG_HOME',
    YAZIPANE_EXE = os.getenv 'YAZIPANE_EXE',
    YAZIPANE_YA = os.getenv 'YAZIPANE_YA',
    YAZIPANE_YAZI = os.getenv 'YAZIPANE_YAZI',
    YAZIPANE_NATIVE_RATIO = os.getenv 'YAZIPANE_NATIVE_RATIO',
    YAZIPANE_USER_WEZTERM = os.getenv 'YAZIPANE_USER_WEZTERM',
    YAZIPANE_STATE_DIR = os.getenv 'YAZIPANE_STATE_DIR',
    YAZIPANE_WARNINGS = os.getenv 'YAZIPANE_WARNINGS',
    YAZIPANE_DEBUG = os.getenv 'YAZIPANE_DEBUG',
    YAZIPANE_LOG_DIR = os.getenv 'YAZIPANE_LOG_DIR',
    YAZI_LOG = os.getenv 'YAZI_LOG',
    YAZIPANE_PEER = peer,
    YAZIPANE_SIDE = side,
    YAZIPANE_PANE_ID = id,
    YAZIPANE_START_ZOOMED = zoomed and '1' or '',
    -- yazi の中から yazipane を起動すると引き継がれる。main.lua が、ペインの中で起動された yazi を見分けるのに使う
    YAZI_ID = '',
  }
end

wezterm.on('gui-startup', function()
  local saved, state_error
  local state_dir = os.getenv 'YAZIPANE_STATE_DIR'
  if state_dir and state_dir ~= '' then
    local f, err, code = io.open(state_dir .. '\\pane-mode.txt', 'r')
    if f then
      saved = f:read '*l'
      f:close()
      if saved ~= 'left' and saved ~= 'right' and saved ~= 'dual' then
        state_error = '保存された画面数が不正です'
      end
    elseif code and code ~= 2 then
      state_error = tostring(err)
    end
  end
  if saved ~= 'left' and saved ~= 'right' then saved = nil end
  local _, left, window = mux.spawn_window {
    args = { yazi, '--client-id', left_id, left_dir },
    cwd = left_dir,
    set_environment_variables = pane_env(right_id, 'left', left_id, saved == 'left'),
  }
  if state_error then
    window:gui_window():toast_notification('yazipane', '画面数を復元できません: ' .. state_error, nil, 8000)
  end
  local right = left:split {
    direction = 'Right',
    size = 0.5,
    args = { yazi, '--client-id', right_id, right_dir },
    cwd = right_dir,
    set_environment_variables = pane_env(left_id, 'right', right_id, saved == 'right'),
  }
  -- WezTerm のペイン ID → yazi のクライアント ID（設定の再読み込みでも消えないよう GLOBAL に置く）
  wezterm.GLOBAL.yazipane_ids = {
    [tostring(left:pane_id())] = left_id,
    [tostring(right:pane_id())] = right_id,
  }
  -- WezTerm のペイン ID → left / right（ペインの状態を区別する）
  wezterm.GLOBAL.yazipane_sides = {
    [tostring(left:pane_id())] = 'left',
    [tostring(right:pane_id())] = 'right',
  }
  local active = saved == 'right' and right or left
  active:activate()
  if saved then active:tab():set_zoomed(true) end
  -- 前回のウィンドウの位置があれば yazipane.exe が復元するので、最大化しない
  if os.getenv 'YAZIPANE_RESTORE_WINDOW' ~= '1' then
    window:gui_window():maximize()
  end
end)

-- ---- 1 画面 / 2 画面の切り替え ----
-- 1 画面（ペインのズーム）にしたら yazi を普段の 3 列表示に、2 画面に戻したら 2 画面用の表示に戻す。

local ya = os.getenv 'YAZIPANE_YA'

local function notify_layout(window, pane, mode)
  local ids = wezterm.GLOBAL.yazipane_ids or {}
  local id = ids[tostring(pane:pane_id())]
  if not id then
    return
  end
  if not ya or ya == '' then
    -- 切り替えのたびに出すとうるさいので、1 回だけ知らせる
    if window and not wezterm.GLOBAL.yazipane_no_ya_notified then
      wezterm.GLOBAL.yazipane_no_ya_notified = true
      window:toast_notification('yazipane', 'ya.exe が見つからないため、列を自動で切り替えられません。Alt+L で切り替えるか、ya.exe を PATH に追加して yazipane を起動し直してください', nil, 8000)
    end
    return
  end
  wezterm.background_child_process { ya, 'emit-to', id, 'plugin', 'yazipane', 'layout-' .. mode }
end

local function is_zoomed(tab)
  for _, p in ipairs(tab:panes_with_info()) do
    if p.is_zoomed then
      return true
    end
  end
  return false
end

--- ズーム状態が前回から変わっていれば yazi に伝える。
--- キー操作だけでなく、どんな方法でズームしても追従できるよう定期的な確認（poll）からも呼ぶ。
local function sync_layout(window, tab, automatic)
  local key = 'yazipane_zoom_' .. tostring(tab:tab_id())
  local zoomed = is_zoomed(tab)
  local preview_key = 'yazipane_full_preview_' .. tostring(tab:tab_id())
  if not zoomed and wezterm.GLOBAL[preview_key] then
    wezterm.GLOBAL[preview_key] = nil
  end
  local previous = wezterm.GLOBAL[key]
  if previous == zoomed then
    return
  end
  wezterm.GLOBAL[key] = zoomed
  local panes = tab:panes_with_info()
  if previous ~= nil and not automatic and #panes == 2 then
    local mode = 'dual'
    if zoomed then
      local sides = wezterm.GLOBAL.yazipane_sides or {}
      for _, p in ipairs(panes) do
        if p.is_zoomed then mode = sides[tostring(p.pane:pane_id())] end
      end
    end
    local dir = os.getenv 'YAZIPANE_STATE_DIR'
    if mode and dir and dir ~= '' then
      local f, err = io.open(dir .. '\\pane-mode.txt', 'w')
      local ok
      if f then
        ok, err = f:write(mode, '\n')
        local closed, close_err = f:close()
        if not closed then ok, err = nil, close_err end
      end
      if not ok then
        window:toast_notification('yazipane', '画面数を保存できません: ' .. tostring(err), nil, 8000)
      end
    end
  end
  -- エディタなどを開いている間の自動 1 画面は、yazi が見えないので伝えない
  -- （伝えると、閉じた直後に 3 列表示が一瞬見えてから 2 画面用に戻る）。伝えていなければ、戻ったことも伝えない。
  local silent_key = 'yazipane_silent_zoom_' .. tostring(tab:tab_id())
  if zoomed and automatic then
    wezterm.GLOBAL[silent_key] = true
    return
  end
  local silent = wezterm.GLOBAL[silent_key]
  wezterm.GLOBAL[silent_key] = nil
  if not zoomed and silent then
    return
  end
  -- 最初の確認では今の状態を覚えるだけ（起動直後の yazi は 2 画面用の表示なので、伝えることはない）
  if previous == nil and not zoomed then
    return
  end
  if zoomed then
    -- 1 画面: 表示中（ズーム中）のペインを yazi 本来の 3 列表示にする
    for _, p in ipairs(tab:panes_with_info()) do
      if p.is_zoomed then
        notify_layout(window, p.pane, 'single')
      end
    end
  else
    -- 2 画面: どのペインがズームされていたかに関係なく、全ペインを 2 画面用の表示にそろえる
    for _, p in ipairs(tab:panes_with_info()) do
      notify_layout(window, p.pane, 'dual')
    end
  end
end

-- 1 画面 / 2 画面の切り替え（Ctrl+Shift+Z）と、1 画面のときにペインを移動したら 2 画面に戻すのは WezTerm の既定の動き。
-- どちらも yazi への通知は下の「定期的な確認」が変化を見つけて行う。

-- 左右のペインを同じ幅に戻す（幅の調整は WezTerm 既定の Ctrl+Shift+Alt+矢印）
local equalize = wezterm.action_callback(function(window, pane)
  local tab = pane:tab()
  if not tab or is_zoomed(tab) then
    return
  end
  local panes = tab:panes_with_info()
  if #panes ~= 2 then
    return
  end
  table.sort(panes, function(a, b) return a.left < b.left end)
  local left = panes[1]
  local delta = left.width - math.floor((left.width + panes[2].width) / 2)
  -- 左のペインの右端を動かす（Left で縮め、Right で広げる）
  if delta > 0 then
    window:perform_action(act.AdjustPaneSize { 'Left', delta }, left.pane)
  elseif delta < 0 then
    window:perform_action(act.AdjustPaneSize { 'Right', -delta }, left.pane)
  end
end)

-- ---- エディタなどを開いている間だけ 1 画面にする ----
-- yazi からエディタ（nvim など、画面を止めて開くもの）を開くと、ペインの前面のプロセスが yazi 以外になる。
-- それが続いていたらそのペインを 1 画面にし、yazi に戻ったら 2 画面に戻す。
-- ただし前面のプロセスは最大 0.3 秒ほど古いことがあり、それを待つとエディタが半分の幅で描画されてから広がって見える。
-- そこで普段は、yazi が画面を譲るときに代替画面を抜けること（タイトルも変わるので update-status がすぐ呼ばれる）と、
-- 戻ったときに知らせてくる画面の幅（init.lua の yazipane_width）で切り替え、前面のプロセスは取りこぼしたときの備えにする。
-- 自分で 1 画面にしていた場合と、開いている途中で自分で 2 画面に戻した場合は、そのままにする。

local DEBUG_LOG = os.getenv 'YAZIPANE_DEBUG' == '1' and os.getenv 'YAZIPANE_LOG_DIR'
local function dbg(msg)
  if DEBUG_LOG then
    local f = io.open(DEBUG_LOG .. '\\wezterm.log', 'a')
    if f then
      f:write(tostring(os.date '%H:%M:%S '), msg, '\n')
      f:close()
    end
  end
end

-- yazi が裏で一瞬だけ起動するもの（プレビュー、Git の状態、yazipane.exe のサブコマンドなど）は数えない。
-- 検索（fd / rg）やプレビュー（yazi の既定の previewer が使う 7z / ffmpeg / magick など）は、
-- 大きなフォルダやファイルでは数秒続くことがあり、数えると開いている間だけ 1 画面になってしまう。
local BACKGROUND = {
  ['yazi.exe'] = true, ['ya.exe'] = true, ['yazipane.exe'] = true, ['git.exe'] = true, ['file.exe'] = true,
  ['conhost.exe'] = true, ['openconsole.exe'] = true,
  ['fd.exe'] = true, ['rg.exe'] = true, ['zoxide.exe'] = true,
  ['7z.exe'] = true, ['7zz.exe'] = true, ['ffmpeg.exe'] = true, ['ffprobe.exe'] = true, ['magick.exe'] = true,
  ['pdftoppm.exe'] = true, ['resvg.exe'] = true, ['jq.exe'] = true, ['chafa.exe'] = true, ['bat.exe'] = true,
}
-- 前面が yazi 以外になってから 1 画面にするまでの回数（定期的な確認の間隔ごと。一瞬のものを除くため）
local BUSY_CHECKS = 2
-- yazi が画面を譲ってから 1 画面にするまでの秒数。yazi の終了でも代替画面を抜けるので、まだペインがあるかを確かめ直す
local YIELD_DELAY = 0.05
-- 戻った知らせが来ず、ほかのプロセスも一度も見つからないまま yazi が前面のとき、戻ったとみなすまでの回数
local IDLE_CHECKS = 3

--- yazi が画面を譲っている（代替画面を抜けている）か。起動直後でまだ一度も描画していないときは数えない。
local function has_yielded(pane)
  if not pane:get_user_vars().yazipane_layer then return false end
  return not pane:is_alt_screen_active()
end

--- ペインの前面のプロセス（名前を小文字で、と表示用のコマンドライン）。無ければ nil。
--- Windows の WezTerm は、終了したプロセスを前面として報告し続けることがあるので、まだ動いているかも確かめる。
local function foreground(pane)
  local ok, info = pcall(function() return pane:get_foreground_process_info() end)
  if not ok or not info or not info.executable then
    return nil
  end
  if wezterm.procinfo and not wezterm.procinfo.get_info_for_pid(info.pid) then
    return nil
  end
  local name = (info.executable:match '[^\\/]+$' or info.executable):lower()
  return name, table.concat(info.argv or {}, ' '), info.pid
end

--- yazi が画面を譲って起動したもの（エディタ、シェルなど）がまだ動いているか。
--- シェルを開いている間も前面のプロセスが yazi のまま報告されることがあり、その中で代替画面を使うもの（nvim など）を開くと
--- yazi に戻ったように見えるので、yazi の子プロセスを調べ直す。時間がかかるので、2 画面に戻す直前だけ呼ぶ。
local function has_children(pid)
  local ok, info = pcall(function() return pid and wezterm.procinfo.get_info_for_pid(pid) end)
  if not ok or not info then return false end
  for _, child in pairs(info.children or {}) do
    if not BACKGROUND[tostring(child.name):lower()] then return true end
  end
  return false
end

local function active_manager(window, pane)
  local tab = window:active_tab()
  if not tab or not window:is_focused() then return false end
  for _, p in ipairs(tab:panes_with_info()) do
    if p.is_active and p.pane:pane_id() == pane:pane_id() then
      return pane:get_user_vars().yazipane_layer == 'mgr'
    end
  end
  return false
end

local function ime_off(window, pane, retries)
  if not active_manager(window, pane) then return end
  local name = foreground(pane)
  if name ~= 'yazi.exe' then
    if (not name or BACKGROUND[name]) and (retries or 0) < 5 then
      wezterm.time.call_after(0.3, function() ime_off(window, pane, (retries or 0) + 1) end)
    end
    return
  end
  if not active_manager(window, pane) then return end
  local ok, success, _, err = pcall(wezterm.run_child_process, { 'zenhan.exe', '0' })
  if not ok or not success then
    dbg('ime: zenhan failed: ' .. tostring(ok and err or success))
    if not wezterm.GLOBAL.yazipane_no_zenhan_notified then
      wezterm.GLOBAL.yazipane_no_zenhan_notified = true
      window:toast_notification('yazipane', 'zenhan を実行できないため、IME を自動でオフにできません。scoop install zenhan でインストールし、PATH を確認してください。', nil, 8000)
    end
  else
    dbg('ime: off')
  end
end

-- ペインごとの状態は wezterm.GLOBAL.yazipane_busy に置く。
-- WezTerm は途中で設定の Lua を作り直すことがあるので、ローカル変数では状態が消えたり二重になったりする。
-- GLOBAL の中身は書き換えずに、毎回新しい表を作って入れ直す。

--- 1 つのペインの状態だけを入れ直す（ほかのペインの状態はそのまま）。
local function set_busy_state(tab, key, new)
  local old = wezterm.GLOBAL.yazipane_busy or {}
  local state = {}
  for _, p in ipairs(tab:panes_with_info()) do
    local k = tostring(p.pane:pane_id())
    state[k] = k == key and new or old[k]
  end
  wezterm.GLOBAL.yazipane_busy = state
end

--- エディタなどを開いたペインを 1 画面にする。自分で 1 画面にしていたら何もしない。1 画面にしたら true。
local function zoom_for(tab, pane, reason)
  if is_zoomed(tab) then return false end
  pane:activate()
  tab:set_zoomed(true)
  dbg(string.format('pane %s: %s を開いている間は 1 画面にする', pane:pane_id(), reason))
  return true
end

--- 自動で 1 画面にしていたら 2 画面に戻す。戻したら true。
local function unzoom_for(tab, pane, state)
  if not state.zoomed_by_us or not is_zoomed(tab) then return false end
  tab:set_zoomed(false)
  dbg(string.format('pane %s: yazi に戻ったので 2 画面に戻す', pane:pane_id()))
  return true
end

-- 次の 2 つは、前面のプロセスを調べずに切り替える（調べるのに数百ミリ秒かかることがあり、その間の表示が崩れて見えるため）。

--- yazi が画面を譲っていたら、少し待って確かめ直してから 1 画面にする。確かめ直すのを待っている間は true。
local function watch_yield(window, tab)
  local ids = wezterm.GLOBAL.yazipane_ids or {}
  for _, p in ipairs(tab:panes_with_info()) do
    local pane = p.pane
    local key = tostring(pane:pane_id())
    local yield_key = 'yazipane_yielded_' .. key
    local yielded = ids[key] ~= nil and has_yielded(pane)
    if yielded and not wezterm.GLOBAL[yield_key] then
      wezterm.GLOBAL.yazipane_yield_wait = os.time()
      wezterm.time.call_after(YIELD_DELAY, function()
        wezterm.GLOBAL.yazipane_yield_wait = nil
        local ok, err = pcall(function()
          local now = window:active_tab()
          local state = (wezterm.GLOBAL.yazipane_busy or {})[key] or {}
          if not now or wezterm.GLOBAL.yazipane_auto_zoom == false or state.handled then return end
          for _, q in ipairs(now:panes_with_info()) do
            if tostring(q.pane:pane_id()) == key and has_yielded(q.pane) then
              sync_layout(window, now)
              local zoomed = zoom_for(now, q.pane, '画面を使うもの')
              set_busy_state(now, key, { count = 0, idle = 0, handled = true, zoomed_by_us = zoomed, ime_busy = true, yazi_pid = state.yazi_pid })
              sync_layout(window, now, zoomed)
              return
            end
          end
        end)
        if not ok then dbg('yield: ' .. tostring(err)) end
      end)
    end
    wezterm.GLOBAL[yield_key] = yielded
  end
  -- 設定の Lua が作り直されてタイマーが止まっても待ち続けないよう、古いものは無視する
  local wait = wezterm.GLOBAL.yazipane_yield_wait
  return wait ~= nil and os.time() - wait <= 1
end

--- yazi に戻った知らせが届いたときの処理。
local function on_return(window, pane)
  local tab = window:active_tab()
  local key = tostring(pane:pane_id())
  local state = (wezterm.GLOBAL.yazipane_busy or {})[key]
  if not tab or not state or not state.handled or wezterm.GLOBAL.yazipane_auto_zoom == false then return end
  sync_layout(window, tab)
  local changed = unzoom_for(tab, pane, state)
  set_busy_state(tab, key, { name = state.name, count = 0, handled = false, zoomed_by_us = false, ime_busy = state.ime_busy, yazi_pid = state.yazi_pid })
  sync_layout(window, tab, changed)
end

--- F3 でプレビューの最大化が切り替わった知らせが届いたとき。ペインも最大化し、解除したら元の画面数に戻す。
local function on_preview(window, pane, enabled)
  local tab = window:active_tab()
  if not tab then return end
  -- F3 を受け取れたなら yazi に戻っている。エディタのための 1 画面が残っていれば、先に 2 画面に戻す
  on_return(window, pane)
  sync_layout(window, tab)
  local id = tostring(tab:tab_id())
  local key, zoom_key = 'yazipane_full_preview_' .. id, 'yazipane_zoom_' .. id
  if enabled then
    local was_zoomed = is_zoomed(tab)
    wezterm.GLOBAL[key] = { was_zoomed = was_zoomed }
    if not was_zoomed then
      wezterm.GLOBAL[zoom_key] = true
      pane:activate()
      tab:set_zoomed(true)
    end
  else
    local previous = wezterm.GLOBAL[key]
    wezterm.GLOBAL[key] = nil
    if previous and not previous.was_zoomed then
      wezterm.GLOBAL[zoom_key] = false
      tab:set_zoomed(false)
    end
  end
end

wezterm.on('user-var-changed', function(window, pane, name, value)
  if name == 'yazipane_layer' then
    dbg(string.format('ime: layer pane %s %s', pane:pane_id(), value))
    if value == 'mgr' then ime_off(window, pane) end
  elseif name == 'yazipane_width' then
    -- yazi は画面を譲っている間は描画しないので、1 画面にした後に幅の変化が届いたら、yazi に戻ったということ
    on_return(window, pane)
  elseif name == 'yazipane_preview' then
    on_preview(window, pane, value ~= 'off')
  elseif name == 'yazipane_switch' then
    -- yazi の一覧で Tab が押された。1 画面のときの動きも含めて Ctrl+Tab と同じにする
    window:perform_action(act.ActivatePaneDirection 'Next', pane)
  end
end)

--- 前面のプロセスから、エディタなどの開閉を確かめる。1 画面 / 2 画面を切り替えたかと、IME をオフにするペインを返す。
local function auto_zoom(tab, enabled)
  local ids = wezterm.GLOBAL.yazipane_ids or {}
  local old = wezterm.GLOBAL.yazipane_busy or {}
  local state = {}
  local changed = false
  local ime_panes = {}
  for _, p in ipairs(tab:panes_with_info()) do
    local key = tostring(p.pane:pane_id())
    if ids[key] then
      local name, cmdline, pid = foreground(p.pane)
      local busy = name ~= nil and not BACKGROUND[name]
      local yielded = has_yielded(p.pane)
      local prev = old[key] or {}
      -- 前面のプロセスが分からなくなっても子プロセスを調べられるよう、ペインの yazi の PID を覚えておく
      -- （ペインの中で起動された別の yazi と区別するため、クライアント ID も確かめる）
      local yazi_pid = prev.yazi_pid
      if name == 'yazi.exe' and cmdline and cmdline:find('--client-id ' .. ids[key], 1, true) then yazi_pid = pid end
      local tracked_name = prev.name
      if enabled then tracked_name = name end
      local s = {
        name = tracked_name,
        yazi_pid = yazi_pid,
        count = enabled and (busy and (prev.count or 0) + 1 or 0) or prev.count,
        idle = prev.idle,
        seen_busy = prev.seen_busy,
        handled = prev.handled,
        zoomed_by_us = prev.zoomed_by_us,
        ime_busy = busy or yielded or (prev.ime_busy and name ~= 'yazi.exe'),
      }
      if name == 'yazi.exe' and prev.ime_busy and not yielded then
        ime_panes[#ime_panes + 1] = p.pane
      end
      if enabled and name ~= prev.name then
        dbg(string.format('pane %s foreground: %s (%s)', key, tostring(name), tostring(cmdline)))
      end

      if enabled and s.count >= BUSY_CHECKS and not s.handled then
        -- 1 回だけ処理する（途中で自分で 2 画面に戻したら、閉じるまでそのまま）
        s.handled = true
        s.seen_busy = true
        s.idle = 0
        s.zoomed_by_us = zoom_for(tab, p.pane, name)
        changed = changed or s.zoomed_by_us
      elseif enabled and s.handled then
        s.seen_busy = s.seen_busy or busy
        -- エディタが裏で起動するもの（git.exe など）を、yazi に戻ったと取り違えないよう、yazi か不明のときだけ数える
        s.idle = not yielded and (not name or name == 'yazi.exe') and (s.idle or 0) + 1 or 0
        if (name == 'yazi.exe' and s.idle > 0 and s.seen_busy) or s.idle >= IDLE_CHECKS then
          if has_children(yazi_pid) then
            -- まだ開いている。続けて調べると重いので、また IDLE_CHECKS 回続くまで待つ
            s.idle, s.seen_busy = 0, false
          else
            changed = unzoom_for(tab, p.pane, s) or changed
            s.handled, s.seen_busy, s.zoomed_by_us = false, false, false
          end
        end
      end
      state[key] = s
    end
  end
  wezterm.GLOBAL.yazipane_busy = state
  return changed, ime_panes
end
-- ---- 定期的な確認 ----
-- 1 画面 / 2 画面の変化と、エディタなどの開閉を CHECK_INTERVAL 秒ごとに確かめる。
-- タブバーを隠しているので update-status は定期的には呼ばれない（画面の更新などのときだけ）。
-- そこで update-status の中からタイマー（wezterm.time.call_after）を始めて回し続ける。
-- （gui-startup の中で始めたタイマーは動かなかった。設定の Lua が作り直されるとタイマーも止まるので、
--   最後に動いた時刻を GLOBAL に残し、止まっていたら次の update-status で始め直す。
--   古いタイマーが残っていても、自分が最新でなければ止まる）

local CHECK_INTERVAL = 0.3

-- フォーカスの変化だけを yazi に通知し、現在のペインに目印を表示する。
local function sync_focus(tab)
  local ids = wezterm.GLOBAL.yazipane_ids or {}
  local panes = tab:panes_with_info()
  local active
  for _, p in ipairs(panes) do
    if p.is_active then active = tostring(p.pane:pane_id()) end
  end
  if not active or wezterm.GLOBAL.yazipane_focus == active or not ya or ya == '' then return end
  wezterm.GLOBAL.yazipane_focus = active
  for _, p in ipairs(panes) do
    local key = tostring(p.pane:pane_id())
    if ids[key] then
      wezterm.background_child_process { ya, 'emit-to', ids[key], 'plugin', 'yazipane', key == active and 'focus-on' or 'focus-off' }
    end
  end
end

-- ---- Shift+F10 のメニュー位置 ----
-- yazi（ConPTY の中）はセル単位の位置までしか分からず、画面上のピクセル位置には直せない。
-- WezTerm 側（ここ）でペインごとの画面上の位置をピクセル単位で求め、ファイルに書き出す。
-- yazipane.exe の --context-menu --at <列> <行> がこのファイルを読んで画面座標に直す。
-- 内容が変わったときだけ書く（STATE_DIR は自動の再読み込みを止めてあるので、書いても設定には影響しない）。

local PANE_STATE_DIR = os.getenv 'YAZIPANE_STATE_DIR'

--- WindowPadding の 1 項目（数値 / "10px" / "1cell" / "5%"）をピクセルに直す。
local function padding_to_px(value, cell_px, total_px)
  if value == nil then
    return 0
  end
  if type(value) == 'number' then
    return value
  end
  local num, unit = tostring(value):match '^%s*([%d%.]+)%s*(.-)%s*$'
  num = tonumber(num) or 0
  if unit == 'cell' then
    return num * cell_px
  end
  if unit == '%' then
    return num / 100 * total_px
  end
  return num -- "10px" 等、単位なしもそのままピクセルとして扱う
end

--- 各ペインの画面上の位置を STATE_DIR\pane-<yazi のクライアント ID>.txt に書く。
local function write_pane_geometry(window, tab)
  if not PANE_STATE_DIR or PANE_STATE_DIR == '' then
    return
  end
  local sides = wezterm.GLOBAL.yazipane_sides or {}
  local ids = wezterm.GLOBAL.yazipane_ids or {}
  local ok, dim = pcall(function() return window:get_dimensions() end)
  if not ok or not dim then
    return
  end
  local padding = (window:effective_config() or {}).window_padding or {}
  for _, p in ipairs(tab:panes_with_info()) do
    local side = sides[tostring(p.pane:pane_id())]
    local id = ids[tostring(p.pane:pane_id())]
    if side and id and tostring(id):match '^%d+$' and p.width > 0 and p.height > 0 then
      local cell_w = p.pixel_width / p.width
      local cell_h = p.pixel_height / p.height
      -- 余白の既定値（設定が無いときの WezTerm 既定: 左右 1 セル、上下 0.5 セル）
      local pad_left = math.floor(padding_to_px(padding.left or '1cell', cell_w, dim.pixel_width) + 0.5)
      local pad_top = math.floor(padding_to_px(padding.top or '0.5cell', cell_h, dim.pixel_height) + 0.5)
      local line = string.format(
        '%d %d %d %d %d %d %d %d',
        p.left, p.top, p.width, p.height, p.pixel_width, p.pixel_height, pad_left, pad_top
      )
      local key = 'yazipane_pane_' .. side
      if wezterm.GLOBAL[key] ~= line then
        local f = io.open(PANE_STATE_DIR .. '\\pane-' .. id .. '.txt', 'w')
        if f then
          f:write(line, '\n')
          f:close()
          wezterm.GLOBAL[key] = line
        end
      end
    end
  end
end

local function check(window)
  local tab = window:active_tab()
  if tab then
    local ok, err = pcall(function()
      -- 前面のプロセスを調べるとタイマーが遅れるので、待っている間は調べない
      if watch_yield(window, tab) then return end
      local automatic, ime_panes = auto_zoom(tab, wezterm.GLOBAL.yazipane_auto_zoom ~= false)
      sync_layout(window, tab, automatic)
      sync_focus(tab)
      write_pane_geometry(window, tab)
      -- zenhan を待つ間にほかのイベントが状態を変えることがあるので、状態を入れ終えてから最後に呼ぶ
      for _, pane in ipairs(ime_panes) do ime_off(window, pane) end
    end)
    if not ok then
      dbg('check: ' .. tostring(err))
    end
  end
end

local function tick(window, id)
  if wezterm.GLOBAL.yazipane_timer ~= id then
    return
  end
  wezterm.GLOBAL.yazipane_timer_beat = os.time()
  check(window)
  wezterm.time.call_after(CHECK_INTERVAL, function() tick(window, id) end)
end

local function ensure_timer(window)
  local beat = wezterm.GLOBAL.yazipane_timer_beat
  if beat and os.time() - beat <= 2 then
    return
  end
  local id = (wezterm.GLOBAL.yazipane_timer or 0) + 1
  wezterm.GLOBAL.yazipane_timer = id
  wezterm.GLOBAL.yazipane_timer_beat = os.time()
  dbg('timer start ' .. id)
  wezterm.time.call_after(CHECK_INTERVAL, function() tick(window, id) end)
end

wezterm.on('update-status', function(window, _)
  ensure_timer(window)
  check(window)
end)

-- ウィンドウタイトル: アクティブなペインのカーソル位置の名前
wezterm.on('format-window-title', function(tab)
  local name = (tab.active_pane.user_vars or {}).yazipane_filename
  if not name or name == '' then return 'yazipane' end
  return name .. ' — yazipane'
end)

-- ---- 設定 ----
-- 普段の WezTerm 設定（フォント、配色、透過、IME など）を土台にし、yazipane に必要な設定だけを上書きする。

local function load_user_config()
  local path = os.getenv 'YAZIPANE_USER_WEZTERM'
  if not path or path == '' then
    return nil
  end
  -- 普段の設定が同じフォルダのモジュールを require できるようにする
  local dir = path:match '^(.*)[/\\]'
  if dir then
    package.path = dir .. '/?.lua;' .. dir .. '/?/init.lua;' .. package.path
  end
  local ok, user = pcall(dofile, path)
  if not ok then
    wezterm.log_error('yazipane: 普段の WezTerm 設定を読み込めません: ' .. tostring(user))
    return nil
  end
  return type(user) == 'table' and user or nil
end

local user = load_user_config()
if user then
  for k, v in pairs(user) do
    config[k] = v
  end
end

config.hide_tab_bar_if_only_one_tab = true
-- yazi は自前でスクロールするので、ターミナルのスクロールバーは不要
config.enable_scroll_bar = false
-- yazi の入力欄で記号を入力できない場合があるため、拡張キー入力を無効にする
config.enable_kitty_keyboard = false
-- 1 画面 / 2 画面の変化と、エディタなどの開閉を update-status で確かめるので、間隔を短めにする
config.status_update_interval = 300
-- この設定ファイルは yazipane.exe が起動のたびに書き出すもので、手で編集しない。
-- 同じフォルダには cd のたびに書き換わるファイル（last-*.txt など）があり、自動の再読み込みが何度も起きて
-- 定期的な確認のタイマーが止まる（普段の設定の読み込みも毎回やり直しになる）ので、自動では読み直さない。
config.automatically_reload_config = false
config.window_close_confirmation = 'NeverPrompt'
config.exit_behavior = 'Close'
-- 非アクティブなペインを暗くして、どちらにフォーカスがあるか分かりやすくする（普段の設定にあればそちらを使う）
if not config.inactive_pane_hsb then
  config.inactive_pane_hsb = { saturation = 0.7, brightness = 0.5 }
end

-- WezTerm の既定のキーで足りるものは割り当てない（Ctrl+Shift+Z の 1 画面 / 2 画面、Ctrl+Shift+Alt+矢印の幅の調整など）。
local our_keys = {
  -- エディタの中でも使えるペインの切り替え（WezTerm の既定ではタブの切り替え）。
  -- 修飾なしの Tab は奪わず、yazi の一覧で押されたときだけ yazipane_switch で受け取る
  { key = 'Tab', mods = 'CTRL', action = act.ActivatePaneDirection 'Next' },
  { key = 'Tab', mods = 'CTRL|SHIFT', action = act.ActivatePaneDirection 'Prev' },
  -- 左右のペインを同じ幅に戻す（WezTerm には無い）
  { key = 'e', mods = 'CTRL|SHIFT', action = equalize },
}

-- 普段のキー割り当てを残しつつ、yazipane のキーと重なるものは yazipane を優先する
-- mods は書き順が違っても同じキーとみなす（'SHIFT|CTRL' と 'CTRL|SHIFT' など）
local function key_id(k)
  local mods = {}
  for m in string.upper(tostring(k.mods or '')):gmatch '[^|%s]+' do
    local normalized = ({ OPT = 'ALT', META = 'ALT', CMD = 'SUPER', WIN = 'SUPER' })[m] or m
    mods[#mods + 1] = normalized
  end
  table.sort(mods)
  return string.lower(tostring(k.key)) .. '/' .. table.concat(mods, '|')
end
local ours = {}
for _, k in ipairs(our_keys) do
  ours[key_id(k)] = true
end
local keys = {}
for _, k in ipairs(user and user.keys or {}) do
  if not ours[key_id(k)] then
    keys[#keys + 1] = k
  end
end
for _, k in ipairs(our_keys) do
  keys[#keys + 1] = k
end
config.keys = keys

return config
