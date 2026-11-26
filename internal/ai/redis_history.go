package ai

import (
	"context"

	"github.com/redis/go-redis/v9"
)

type redisHistoryRepository struct {
	redisClient *redis.Client
}

func NewRedisHistoryRepository(redisClient *redis.Client) ChatHistoryRepository {
	return &redisHistoryRepository{
		redisClient: redisClient,
	}
}

func (r *redisHistoryRepository) GetChatHistory(ctx context.Context, sessionID string) ([]string, error) {
	items, err := r.redisClient.LRange(ctx, "message_store:"+sessionID, 0, -1).Result()
	if err != nil {
		return nil, err
	}
	// LangChain's RedisChatMessageHistory uses LPUSH, meaning index 0 is the newest message.
	// Reverse the slice so messages are returned in chronological order (oldest to newest).
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	return items, nil
}
