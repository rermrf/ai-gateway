package domain

import (
	"regexp"
	"time"
)

// ResponseRef 保存归属、路由和计费快照。上游负责保存消息正文。
type ResponseRef struct {
	Pricing            *PriceSnapshot `json:"-"`
	ProviderGroupID    int64          `json:"providerGroupId"`
	ProviderGroupName  string         `json:"providerGroupName,omitempty"`
	SharedKey          string         `json:"-"`
	StickyHit          bool           `json:"stickyHit"`
	CapacitySkips      int            `json:"capacitySkips"`
	Failovers          int            `json:"failovers"`
	ScheduleMs         int64          `json:"scheduleMs"`
	ResponseID         string
	UserID             int64
	APIKeyID           int64
	Model              string
	ActualModel        string
	ChannelID          int64
	ChannelName        string
	ChannelFingerprint string
	TraceParent        string `json:"-"`
	ExecutionID        string `json:"executionId,omitempty"`
	UpstreamRequestID  string `json:"upstreamRequestId,omitempty"`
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
