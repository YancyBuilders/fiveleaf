import("core.base.json")
import("core.project.config")
import("core.project.project")
import("private.action.run.runenvs", {try = true})

local function choose_target(root, file, wanted)
    local binaries = {}
    for _, target in pairs(project.targets()) do
        if target:is_enabled() and target:is_binary() then
            table.insert(binaries, target)
        end
    end
    table.sort(binaries, function(a, b) return a:fullname() < b:fullname() end)

    local first_default, named_default, source_default
    local names = {}
    for _, target in ipairs(binaries) do
        local name = target:fullname()
        table.insert(names, name)
        if name == wanted then
            return target
        end
        if target:is_default() then
            first_default = first_default or target
            if not named_default and target:name() == project.name() then
                named_default = target
            end
            if not source_default then
                for _, source in ipairs(target:sourcefiles()) do
                    if path.absolute(source, root) == file then
                        source_default = target
                        break
                    end
                end
            end
        end
    end
    if #names == 0 then
        raise("XMake has no enabled binary targets in Debug mode")
    end
    if wanted ~= "" then
        raise("XMake binary target %q is unavailable. Available targets are %s", wanted, table.concat(names, ", "))
    end
    if not first_default then
        raise("XMake has no default binary target. Set target to one of %s in the C and C++ Debugger settings", table.concat(names, ", "))
    end
    return source_default or named_default or first_default
end

local function target_environment(target)
    local add, set = target:get("runenvs") or {}, target:get("runenv") or {}
    if runenvs then
        add, set = runenvs.make(target)
    end
    local env = {}
    for key, values in pairs(set) do
        env[key] = path.joinenv(table.wrap(values))
    end
    for key, values in pairs(add) do
        local current = env[key] or os.getenv(key)
        local prefix = path.joinenv(table.wrap(values))
        env[key] = current and prefix .. path.envsep() .. current or prefix
    end
    return env
end

local options = json.decode(io.read("*a"))
local root = os.projectdir()
config.load()
if project.load_targets then
    project.load_targets({recheck = false})
end
local target = choose_target(root, path.absolute(options.file), options.target)
local info = {
    name = target:fullname(),
    program = path.absolute(target:targetfile(), root),
    cwd = path.absolute(target:rundir(), root)
}
local args = table.wrap(target:get("runargs"))
if #args > 0 then
    info.args = args
end
local env = target_environment(target)
if not table.empty(env) then
    info.env = env
end

-- Project hooks can also write to stdout.
print("FIVELEAF_XMAKE_TARGET=" .. json.encode(info))
