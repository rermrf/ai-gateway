package domain

import (
	"regexp"
	"time"
)

// ResponseRef 只保存归属与路由。上游负责保存消息正文。
type ResponseRef struct {
	ResponseID         string
	UserID             int64
	APIKeyID           int64
	Model              string
	ActualModel        string
	ChannelID          int64
	ChannelName        string
	ChannelFingerprint string
	RequestID          string
	IsStream           bool
	Pending            bool
	NextPoll           time.Time
	CreatedAt          time.Time
}

var responseIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,191}$`)

func ValidResponseID(id string) bool { return responseIDPattern.MatchString(id) }

// ResponseOperation 由路由指定，不能由请求体选择任意上游路径。
type ResponseOperation string

const (
	CreateResponse      ResponseOperation = ""
	CompactResponse     ResponseOperation = "compact"
	CountResponseTokens ResponseOperation = "input_tokens"
)

type InputItemQuery struct {
	After   string
	Order   string
	Limit   int
	Include []string
}

type ResponseAction string

const (
	RetrieveResponse ResponseAction = "retrieve"
	DeleteResponse   ResponseAction = "delete"
	CancelResponse   ResponseAction = "cancel"
)
