-- Rex on the iFlow server: what iflow adds to Rex's own, as iflow's Rex
-- reads it (~iflow/.config/rex/init.lua, put there by mise run server:rex).
-- Each task is a session of its own, opened by iflow rex, which runs
-- beside Rex's server; what is done to a task from the palette, on any
-- device, is done by iflow, as the task's chat would do it.

local iflow = "/home/iflow/iflow/bin/iflow"
local projects = "/home/iflow/projects"

-- run runs iflow with args and gives what it printed, or fails the action
-- with what it said.
local function run(args)
  local argv = { iflow }
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  local r, err = rex.exec(argv)
  if r == nil then error(err, 0) end
  if not r.ok then error((r.stdout .. r.stderr):gsub("%s+$", ""), 0) end
  return r.stdout
end

-- A new task: its project chosen from the service's, its words typed, the
-- task started in the service, and its session shown once it has one.
rex.action{
  name        = "iflow_new_task",
  title       = "iFlow: New Task",
  description = "Start a task on one of the service's projects, and open it",
  category    = "iFlow",
  keywords    = "iflow task intent start new",
  run = function(ctx, args)
    local items = {}
    for line in run({ "rex", "--projects" }):gmatch("[^\n]+") do
      local p = rex.json.decode(line)
      items[#items + 1] = { id = p.path, title = p.name, subtitle = p.path, icon = "folder" }
    end
    if #items == 0 then error("the service has no project", 0) end
    local project = rex.ui.pick{ title = "Which project?", items = items }
    if project == nil then return end
    local task = rex.ui.input{ title = "The task, in your words", placeholder = "what is to change", confirm = "Start" }
    if task == nil or task == "" then return end
    local opened = rex.json.decode(run({ "rex", "--start", project, task }))
    rex.client.queue("session.select", { session_id = opened.session_id })
  end,
}

-- act does act to the task of the session the action is run in.
local function act(ctx, name, text)
  if ctx.session_id == nil then error("run it in a task's session", 0) end
  local args = { "rex", "--act", name, ctx.session_id }
  if text ~= nil then args[#args + 1] = text end
  return run(args)
end

-- The question the task asks, answered: accepted, or sent back with why.
rex.action{
  name        = "iflow_answer",
  title       = "iFlow: Answer the Task",
  description = "Accept what the task asks, or send it back with why",
  category    = "iFlow",
  keywords    = "iflow answer accept refuse question",
  run = function(ctx, args)
    local question = act(ctx, "question")
    if question == "" then error("the task asks nothing now", 0) end
    local answer = rex.ui.pick{ title = question, items = {
      { id = "accept", title = "Accept", icon = "star" },
      { id = "refuse", title = "Send it back, with why", icon = "person" },
    } }
    if answer == "accept" then
      act(ctx, "accept")
    elseif answer == "refuse" then
      local why = rex.ui.input{ title = "Why it goes back", confirm = "Send back" }
      if why ~= nil and why ~= "" then act(ctx, "refuse", why) end
    end
  end,
}

-- The task carried again from its plan, mending what the person says: when
-- a model failed it.
rex.action{
  name        = "iflow_fix",
  title       = "iFlow: Fix the Task",
  description = "Carry the task again from its plan, mending what you say",
  category    = "iFlow",
  keywords    = "iflow fix mend reopen plan",
  run = function(ctx, args)
    local what = rex.ui.input{ title = "What is to be mended", confirm = "Fix" }
    if what ~= nil and what ~= "" then act(ctx, "fix", what) end
  end,
}

rex.action{
  name        = "iflow_resume",
  title       = "iFlow: Resume the Task",
  description = "Carry a stopped task on from where it stopped",
  category    = "iFlow",
  keywords    = "iflow resume continue",
  run = function(ctx, args) act(ctx, "resume") end,
}

rex.action{
  name        = "iflow_stop",
  title       = "iFlow: Stop the Task",
  description = "Stop the run carrying the task; Resume carries it on",
  category    = "iFlow",
  keywords    = "iflow stop halt",
  run = function(ctx, args) act(ctx, "stop") end,
}

-- After the server restarts, each pane of a task is iflow again, as it
-- was — an area's, a chat, a who's; a document or a costs floated over a tab
-- is not, as it was opened by a click — and a task's git is lazygit again.
rex.set("resume.trust.iflow", {
  command = { iflow, "rex", "--pane", { "chat", "who" }, rex.match.under(projects) },
  detect  = true,
})
rex.set("resume.trust.iflow_area", {
  command = { iflow, "rex", "--pane", "area", rex.match.under(projects), { "1", "2", "3", "4", "5", "6" } },
  detect  = true,
})
rex.set("resume.trust.lazygit", {
  command = { "lazygit" },
  dir     = projects,
  detect  = true,
})
