package stryve

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/cache"
	"github.com/redis/go-redis/v9"
)

// Redis's clock and one atomic script keep all processes on the same sliding window.
var reserveScript = redis.NewScript(`
local clock = redis.call('TIME')
local now = tonumber(clock[1])*1000 + math.floor(tonumber(clock[2])/1000)
local pause = redis.call('PTTL', KEYS[3])
if pause > 0 then return pause end
local count = tonumber(ARGV[4])
for i=1,count do
  redis.call('ZREMRANGEBYSCORE', KEYS[i], '-inf', now-60000)
  local limit = tonumber(ARGV[i])
  if limit <= 0 then return 60000 end
  if redis.call('ZCARD', KEYS[i]) >= limit then
    local oldest = redis.call('ZRANGE', KEYS[i], -limit, -limit, 'WITHSCORES')
    return math.max(1,tonumber(oldest[2])+60000-now)
  end
end
for i=1,count do
  redis.call('ZADD', KEYS[i], now, ARGV[3])
  redis.call('PEXPIRE', KEYS[i], 61000)
end
return 0
`)

var pauseScript = redis.NewScript(`
local ttl = tonumber(ARGV[1])
if redis.call('PTTL', KEYS[1]) < ttl then
  redis.call('SET', KEYS[1], '1', 'PX', ttl)
end
return 1
`)

func (l *Limiter) sharedKeys(conn int64) []string {
	c := l.cfg.Cache
	return []string{
		c.Key(0, "stryve", "{outbound}", "global"),
		c.Key(0, "stryve", "{outbound}", "connection:"+strconv.FormatInt(conn, 10)),
		c.Key(0, "stryve", "{outbound}", "pause"),
	}
}

func (l *Limiter) reserveShared(ctx context.Context, conn int64, p Priority) (bool, time.Duration, error) {
	rdb := l.cfg.Cache.Redis()
	if rdb == nil {
		return false, 0, cache.ErrNotConnected
	}
	globalLimit, connLimit := l.cfg.GlobalRPM, l.cfg.ConnRPM
	if p != BuyerInitiated {
		globalLimit -= l.cfg.GlobalBuyerReserve
		connLimit -= l.cfg.ConnBuyerReserve
	}
	var member [16]byte
	if _, err := rand.Read(member[:]); err != nil {
		return false, 0, err
	}
	count := 2
	if conn == 0 {
		count = 1
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	wait, err := reserveScript.Run(ctx, rdb, l.sharedKeys(conn), globalLimit, connLimit, hex.EncodeToString(member[:]), count).Int64()
	return wait == 0, time.Duration(wait) * time.Millisecond, err
}

func (l *Limiter) pauseShared(ctx context.Context, duration time.Duration) {
	rdb := l.cfg.Cache.Redis()
	if rdb == nil || duration <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	// The local pause already applies if publishing it fails during a Redis outage.
	_ = pauseScript.Run(ctx, rdb, []string{l.sharedKeys(0)[2]}, max(1, duration.Milliseconds())).Err()
}
