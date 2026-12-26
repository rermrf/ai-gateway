package provideroauth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type pkceSession struct {
	Vendor       string    `json:"vendor,omitempty"`
	ProviderID   int64     `json:"providerId"`
	AdminUserID  int64     `json:"adminUserId"`
	CodeVerifier string    `json:"codeVerifier"`
	RedirectURI  string    `json:"redirectUri"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// 旧会话没有 Vendor，仅允许在原有渠道上完成。新增订阅还必须匹配厂商和管理员。
func (p pkceSession) matches(providerID, adminID int64, vendor string) bool {
	if providerID != p.ProviderID || (p.Vendor != "" && p.Vendor != vendor) {
		return false
	}
	if providerID == 0 {
		return p.Vendor == vendor && adminID > 0 && p.AdminUserID == adminID
	}
	return adminID <= 0 || p.AdminUserID <= 0 || p.AdminUserID == adminID
}

type pkceStore interface {
	Save(ctx context.Context, state string, sess pkceSession, ttl time.Duration) error
	Consume(ctx context.Context, state string) (*pkceSession, error)
}

type redisPKCEStore struct {
	client redis.Cmdable
}

func newRedisPKCEStore(client redis.Cmdable) pkceStore {
	return &redisPKCEStore{client: client}
}

func (s *redisPKCEStore) key(state string) string {
	return "oauth:provider:pkce:" + state
}

func (s *redisPKCEStore) Save(ctx context.Context, state string, sess pkceSession, ttl time.Duration) error {
	data, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, s.key(state), data, ttl).Err()
}

func (s *redisPKCEStore) Consume(ctx context.Context, state string) (*pkceSession, error) {
	k := s.key(state)
	val, err := s.client.GetDel(ctx, k).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		// 兼容旧版 Redis 不支持 GETDEL 的情况。
		if strings.Contains(strings.ToLower(err.Error()), "unknown command") {
			val, err = s.client.Get(ctx, k).Result()
			if errors.Is(err, redis.Nil) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			_ = s.client.Del(ctx, k).Err()
		} else {
			return nil, err
		}
	}
	var sess pkceSession
	if err := json.Unmarshal([]byte(val), &sess); err != nil {
		return nil, err
	}
	if time.Now().After(sess.ExpiresAt) {
		return nil, nil
	}
	return &sess, nil
}

type memoryPKCEStore struct {
	mu       sync.Mutex
	sessions map[string]pkceSession
}

func newMemoryPKCEStore() pkceStore {
	return &memoryPKCEStore{sessions: make(map[string]pkceSession)}
}

func (s *memoryPKCEStore) Save(_ context.Context, state string, sess pkceSession, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v.ExpiresAt) {
			delete(s.sessions, k)
		}
	}
	if sess.ExpiresAt.IsZero() {
		sess.ExpiresAt = now.Add(ttl)
	}
	s.sessions[state] = sess
	return nil
}

func (s *memoryPKCEStore) Consume(_ context.Context, state string) (*pkceSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[state]
	if !ok {
		return nil, nil
	}
	delete(s.sessions, state)
	if time.Now().After(sess.ExpiresAt) {
		return nil, nil
	}
	return &sess, nil
}
