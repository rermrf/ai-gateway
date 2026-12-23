-- 包含当前秒和之前的 59 秒。空闲用户即使没有新写入，旧桶也会按时移出窗口。
local now = tonumber(redis.call('TIME')[1])
local start = now - tonumber(ARGV[1])
local result = {}
for i, key in ipairs(KEYS) do
    local total = 0
    for _, value in ipairs(redis.call('HVALS', key)) do
        local ts, n = string.match(value, '^(%d+):(%d+)$')
        local second = tonumber(ts)
        if second > start and second <= now then total = total + tonumber(n) end
    end
    result[i] = total
end
return result
