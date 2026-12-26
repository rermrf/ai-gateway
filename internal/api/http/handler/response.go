// Package handler 提供 AI 网关的 HTTP 请求处理器。
package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/errs"
)

func toAppError(err error, fallbackCode errs.ErrorCode, fallbackMsg string) *errs.AppError {
	if err == nil {
		return errs.New(errs.CodeSuccess, "")
	}
	var appErr *errs.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return errs.Wrap(fallbackCode, fallbackMsg, err)
}

// writeOpenAIError 用于 /v1/* (OpenAI 兼容) 的统一错误返回。
func writeOpenAIError(c *gin.Context, err error) {
	appErr := toAppError(err, errs.CodeInternalError, "Internal server error")
	setRetryAfter(c, err, appErr)
	c.JSON(appErr.HTTPStatus(), gin.H{"error": openAIErrorBody(appErr)})
}

func setRetryAfter(c *gin.Context, err error, appErr *errs.AppError) {
	if appErr.HTTPStatus() == http.StatusTooManyRequests {
		var upstream *errs.UpstreamError
		var pause *errs.QuotaPause
		var delay time.Duration
		switch {
		case errors.As(err, &upstream):
			delay = upstream.RetryAfter
		case errors.As(err, &pause):
			delay = time.Until(pause.ResumeAt)
		}
		if delay > 0 {
			c.Header("Retry-After", strconv.FormatInt(int64((delay+time.Second-1)/time.Second), 10))
		}
	}
}

func openAIErrorBody(err *errs.AppError) gin.H {
	body := gin.H{"message": err.Message, "type": err.APIErrorType()}
	if err.Code == errs.CodeModelNotFound {
		body["code"] = "model_not_found"
	}
	return body
}

// writeAnthropicError 用于 /v1/messages (Anthropic 兼容) 的统一错误返回。
func writeAnthropicError(c *gin.Context, err error) {
	appErr := toAppError(err, errs.CodeInternalError, "Internal server error")
	setRetryAfter(c, err, appErr)
	c.JSON(appErr.HTTPStatus(), gin.H{
		"type": "error",
		"error": gin.H{
			"type":    appErr.APIErrorType(),
			"message": appErr.Message,
		},
	})
}
