-- Rex on the iFlow server: what iflow adds to Rex's own, as iflow's Rex
-- reads it (~iflow/.config/rex/init.lua, put there by mise run server:rex).
-- The tasks themselves are shown by iflow rex, which runs beside it.

local iflow = "/home/iflow/iflow/bin/iflow"

-- A new task: its project chosen from the service's, its words typed, and
-- the task started in the service; its tab opens as it begins.
rex.action{
  name        = "iflow_new_task",
  title       = "iFlow: New Task",
  description = "Start a task on one of the service's projects",
  keywords    = { "iflow", "task", "intent", "start" },
  run = function(ctx, args)
    local listed, err = rex.exec({ iflow, "rex", "--projects" })
    if listed == nil then error(err, 0) end
    if not listed.ok then error(listed.stdout .. listed.stderr, 0) end
    local items = {}
    for line in listed.stdout:gmatch("[^\n]+") do
      local p = rex.json.decode(line)
      items[#items + 1] = { id = p.path, title = p.name, subtitle = p.path, icon = "folder" }
    end
    if #items == 0 then error("the service has no project", 0) end
    local project = rex.ui.pick{ title = "Which project?", items = items }
    if project == nil then return end
    local task = rex.ui.input{ title = "The task, in your words", placeholder = "what is to change", confirm = "Start" }
    if task == nil or task == "" then return end
    local started, err = rex.exec({ iflow, "rex", "--start", project, task })
    if started == nil then error(err, 0) end
    if not started.ok then error(started.stdout .. started.stderr, 0) end
    return { started = started.stdout }
  end,
}
