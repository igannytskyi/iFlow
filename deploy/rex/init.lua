-- Rex on the iFlow server: what iflow adds to Rex's own, as iflow's Rex
-- reads it (~iflow/.config/rex/init.lua, put there by mise run server:rex).
-- Every intent still open is a tab of one session, iFlow, laid out by
-- iflow rex, which runs beside Rex's server; what is done to an intent
-- from the palette, on any device, is done by iflow, as its chat would do
-- it.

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

-- A new intent: its project chosen from the service's, its words typed,
-- the intent begun in the service, and its tab shown once it has one.
rex.action{
  name        = "iflow_new_task",
  title       = "iFlow: New Intent",
  description = "Begin an intent on one of the service's projects, and show its tab",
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
    local words = rex.ui.input{ title = "The intent, in your words", placeholder = "what is to change", confirm = "Begin" }
    if words == nil or words == "" then return end
    local opened = rex.json.decode(run({ "rex", "--start", project, words }))
    rex.client.queue("session.select", { session_id = opened.session_id, window_id = opened.window_id })
  end,
}

-- intent is the intent an action is done to, chosen from those still open
-- — only those asking the person something, where asking — with what each
-- asks; nil where the person chose none.
local function intent(title, asking)
  local items = {}
  for line in run({ "rex", "--open" }):gmatch("[^\n]+") do
    local i = rex.json.decode(line)
    local asks = i.question ~= nil and i.question ~= ""
    if asks or not asking then
      items[#items + 1] = { id = i.dir, title = i.name, subtitle = asks and i.question or i.project, icon = "folder" }
    end
  end
  if #items == 0 then error(asking and "no intent asks anything now" or "no intent is open", 0) end
  return rex.ui.pick{ title = title, items = items }
end

-- act does act to the intent in dir.
local function act(dir, name, text)
  local args = { "rex", "--act", name, dir }
  if text ~= nil then args[#args + 1] = text end
  return run(args)
end

-- What an intent asks, answered: accepted, or sent back with why.
rex.action{
  name        = "iflow_answer",
  title       = "iFlow: Answer an Intent",
  description = "Accept what an intent asks, or send it back with why",
  category    = "iFlow",
  keywords    = "iflow answer accept refuse question",
  run = function(ctx, args)
    local dir = intent("Which intent?", true)
    if dir == nil then return end
    local question = act(dir, "question")
    if question == "" then error("it asks nothing now", 0) end
    local answer = rex.ui.pick{ title = question, items = {
      { id = "accept", title = "Accept", icon = "star" },
      { id = "refuse", title = "Send it back, with why", icon = "person" },
    } }
    if answer == "accept" then
      act(dir, "accept")
    elseif answer == "refuse" then
      local why = rex.ui.input{ title = "Why it goes back", confirm = "Send back" }
      if why ~= nil and why ~= "" then act(dir, "refuse", why) end
    end
  end,
}

-- An intent carried again from its plan, mending what the person says:
-- when a model failed it.
rex.action{
  name        = "iflow_fix",
  title       = "iFlow: Fix an Intent",
  description = "Carry an intent again from its plan, mending what you say",
  category    = "iFlow",
  keywords    = "iflow fix mend reopen plan",
  run = function(ctx, args)
    local dir = intent("Which intent?", false)
    if dir == nil then return end
    local what = rex.ui.input{ title = "What is to be mended", confirm = "Fix" }
    if what ~= nil and what ~= "" then act(dir, "fix", what) end
  end,
}

rex.action{
  name        = "iflow_resume",
  title       = "iFlow: Resume an Intent",
  description = "Carry a stopped intent on from where it stopped",
  category    = "iFlow",
  keywords    = "iflow resume continue",
  run = function(ctx, args)
    local dir = intent("Which intent?", false)
    if dir ~= nil then act(dir, "resume") end
  end,
}

rex.action{
  name        = "iflow_stop",
  title       = "iFlow: Stop an Intent",
  description = "Stop the run carrying an intent; Resume carries it on",
  category    = "iFlow",
  keywords    = "iflow stop halt",
  run = function(ctx, args)
    local dir = intent("Which intent?", false)
    if dir ~= nil then act(dir, "stop") end
  end,
}

-- After the server restarts, each pane of an intent's tab is iflow again,
-- as it was — the intents, the phases, the chat, the git, the progress; a document or
-- a new intent floated over a tab is not, as it was opened by a click.
rex.set("resume.trust.iflow", {
  command = { iflow, "rex", "--pane", { "intents", "phases", "chat", "changes", "progress" }, rex.match.under(projects) },
  detect  = true,
})
