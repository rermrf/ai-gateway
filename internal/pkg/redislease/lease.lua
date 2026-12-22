-- The first N keys are capacity buckets. Optional trailing keys are the
-- session, its provisional holders, and the new and previous target indexes.
local op, id, ttl, n = ARGV[1], ARGV[2], tonumber(ARGV[3]), tonumber(ARGV[4])
local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
local session, holders, index, oldIndex = KEYS[n+1], KEYS[n+2], KEYS[n+3], KEYS[n+4]
local expected, target, stickyTTL = ARGV[5], ARGV[6], tonumber(ARGV[7])
local current = session and redis.call('GET', session) or ''
-- Same target may be selected again. Only the matching
-- generation can confirm or renew a binding, even after a long stream.
local generation = target .. '|' .. ARGV[8]
local lifetime = tonumber(ARGV[9])
local provisional = '?' .. generation
local confirmed = string.sub(current, 1, #generation + 1) == generation .. '|'

if op == 'release' then
    for i = 1,n do redis.call('ZREM', KEYS[i], id) end
    if session and current == provisional then
        redis.call('ZREM', holders, id)
        redis.call('ZREMRANGEBYSCORE', holders, '-inf', now)
        if redis.call('ZCARD', holders) == 0 then redis.call('DEL', session) end
    end
    return 1
end

if op == 'confirm' then
    if not session or (not confirmed and current ~= provisional) then return 0 end
    if current == provisional and tonumber(redis.call('ZSCORE', holders, id) or 0) <= now then return 0 end
    local created = confirmed and tonumber(string.sub(current, #generation + 2)) or now
    if lifetime > 0 then stickyTTL = math.min(stickyTTL, created + lifetime - now) end
    if stickyTTL <= 0 then
        redis.call('DEL', session, holders)
        redis.call('ZREM', index, session)
        return 0
    end
    redis.call('SET', session, generation .. '|' .. created, 'PX', stickyTTL)
    redis.call('DEL', holders)
    redis.call('ZADD', index, now + stickyTTL, session)
    redis.call('ZREMRANGEBYSCORE', index, '-inf', now)
    if redis.call('PTTL', index) < stickyTTL then redis.call('PEXPIRE', index, stickyTTL) end
    return 1
end

if op == 'acquire' and session and current ~= expected then return -1 end
-- A hot reload may have shortened the cap since the previous confirmation.
if op == 'acquire' and confirmed and lifetime > 0 then
    local created = tonumber(string.sub(current, #generation + 2))
    if not created or created + lifetime <= now then
        redis.call('DEL', session, holders)
        redis.call('ZREM', index, session)
        return -1
    end
end
-- Validate every bucket before taking any slots. Repeating an acquisition
-- with the same lease ID must not consume an extra slot.
for i = 1,n do
    redis.call('ZREMRANGEBYSCORE', KEYS[i], '-inf', now)
    local held = redis.call('ZSCORE', KEYS[i], id)
    if op == 'renew' and not held then return 0 end
    local limit = tonumber(ARGV[9+i])
    -- Return the exhausted bucket index.
    if not held and limit > 0 and redis.call('ZCARD', KEYS[i]) >= limit then return -1-i end
end
for i = 1,n do
    redis.call('ZADD', KEYS[i], now + ttl, id)
    if redis.call('PTTL', KEYS[i]) < ttl then redis.call('PEXPIRE', KEYS[i], ttl) end
end
if session then
    if op == 'acquire' and not confirmed and current ~= provisional then
        if oldIndex then redis.call('ZREM', oldIndex, session) end
        redis.call('DEL', holders)
        redis.call('SET', session, provisional, 'PX', ttl)
        current = provisional
    end
    if current == provisional and (op == 'acquire' or redis.call('ZSCORE', holders, id)) then
        redis.call('ZREMRANGEBYSCORE', holders, '-inf', now)
        redis.call('ZADD', holders, now + ttl, id)
        redis.call('PEXPIRE', holders, ttl)
        redis.call('PEXPIRE', session, ttl)
    end
end
return 1
