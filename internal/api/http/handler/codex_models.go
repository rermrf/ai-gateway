package handler

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-gateway/internal/api/http/middleware"
	"ai-gateway/internal/service/gateway"
)

// 根据已授权分组的公开名生成 Codex 目录。禁止透传上游的指令、内部别名或账号状态。
func writeCodexModels(c *gin.Context, entries []gateway.CatalogModel) {
	models := make([]gin.H, 0, len(entries))
	for _, item := range entries {
		if !middleware.ModelAllowed(c, item.Name) {
			continue
		}
		levels := []gin.H{}
		model := gin.H{
			"slug": item.Name, "display_name": item.Name, "description": "", "visibility": "list", "priority": len(models),
			"supported_in_api": true, "input_modalities": []string{"text"}, "shell_type": "unified_exec",
			"support_verbosity": false, "supports_reasoning_summary_parameter": false, "supports_parallel_tool_calls": false,
			"truncation_policy": gin.H{"mode": "tokens", "limit": 10000}, "experimental_supported_tools": []string{},
			"base_instructions": "",
		}
		if m := item.Metadata; m != nil {
			model["supports_parallel_tool_calls"] = m.ParallelTools
			model["supports_reasoning_summary_parameter"] = m.ReasoningSummary
			model["support_verbosity"] = m.Verbosity
			model["supports_search_tool"] = m.SearchTool
			if m.ApplyPatch {
				model["apply_patch_tool_type"] = "freeform"
			}
			if m.DisplayName != "" && item.Name == item.ActualModel {
				model["display_name"] = m.DisplayName
			}
			if m.ContextWindow > 0 {
				model["context_window"] = m.ContextWindow
			}
			if m.MaxContextWindow > 0 {
				model["max_context_window"] = m.MaxContextWindow
			}
			if len(m.InputModalities) > 0 {
				model["input_modalities"] = m.InputModalities
			}
			for _, effort := range m.ReasoningLevels {
				levels = append(levels, gin.H{"effort": effort, "description": effort})
			}
			if m.DefaultReasoning != "" {
				model["default_reasoning_level"] = m.DefaultReasoning
			}
		}
		model["supported_reasoning_levels"] = levels
		models = append(models, model)
	}
	body, err := json.Marshal(gin.H{"models": models})
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
	c.Header("Cache-Control", "private, no-cache")
	c.Header("ETag", etag)
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}
