-- 两个键共享 Redis 哈希槽和时钟。每个槽位保存「秒时间戳:次数」，跨轮时覆盖旧值。
local now = tonumber(redis.call('TIME')[1])
local window = tonumber(ARGV[1])
local slot = now % window
local counts = {}
for i, key in ipairs(KEYS) do
    local value = redis.call('HGET', key, slot)
    local count = 0
    if value then
        local ts, n = string.match(value, '^(%d+):(%d+)$')
        if tonumber(ts) == now then count = tonumber(n) end
    end
    counts[i] = count + 1
end
for i, key in ipairs(KEYS) do
    redis.call('HSET', key, slot, now .. ':' .. counts[i])
    redis.call('EXPIRE', key, window * 2)
end
return 1
