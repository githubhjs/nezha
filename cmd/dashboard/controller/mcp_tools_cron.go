package controller

import (
	"encoding/json"

	"github.com/gin-gonic/gin"

	"github.com/nezhahq/nezha/model"
	"github.com/nezhahq/nezha/service/singleton"
)

// cron.list — return cron tasks visible to the current PAT.
//
// Output is intentionally compact: LLM context is limited.  The full command
// body is omitted from the list; callers that need to inspect it should use
// the task ID as a reference.
type cronListItem struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	TaskType  uint8  `json:"task_type"`
	Scheduler string `json:"scheduler,omitempty"`
	Cover     uint8  `json:"cover"`
	Servers   []uint64 `json:"servers,omitempty"`
	Command   string `json:"command,omitempty"`
}

type cronListResult struct {
	Tasks []cronListItem `json:"tasks"`
	Count int            `json:"count"`
}

// cron.dispatch — manually trigger an existing cron task.

type cronDispatchArgs struct {
	TaskID uint64 `json:"task_id"`
}

type cronDispatchResult struct {
	TaskID   uint64 `json:"task_id"`
	TaskName string `json:"task_name"`
}

func init() {
	registerMCPTool(&mcpTool{
		Name:        "cron.list",
		Description: "List cron / trigger tasks visible to the current API token. Returns task IDs, names, schedule, and target server list. Use cron.dispatch to manually run a task.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
		OutputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"tasks": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":        map[string]any{"type": "integer"},
							"name":      map[string]any{"type": "string"},
							"task_type": map[string]any{"type": "integer", "description": "0=scheduled, 1=trigger"},
							"scheduler": map[string]any{"type": "string"},
							"cover":     map[string]any{"type": "integer", "description": "0=allow-list, 1=deny-list, 2=alert-trigger"},
							"servers":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
							"command":   map[string]any{"type": "string"},
						},
						"required": []string{"id", "name", "task_type", "cover"},
					},
				},
				"count": map[string]any{"type": "integer"},
			},
			"required": []string{"tasks", "count"},
		},
		RequiredScope: model.ScopeCronRead,
		Handler:       handleCronList,
	})

	registerMCPTool(&mcpTool{
		Name:        "cron.dispatch",
		Description: "Manually trigger an existing cron or trigger task by its ID. Equivalent to clicking 'Run now' in the dashboard. The task runs asynchronously on the configured servers; this call returns as soon as the dispatch is accepted. Use cron.list to find task IDs.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{
					"type":        "integer",
					"description": "ID of the cron task to trigger.",
				},
			},
			"required": []string{"task_id"},
		},
		OutputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id":   map[string]any{"type": "integer"},
				"task_name": map[string]any{"type": "string"},
			},
			"required": []string{"task_id", "task_name"},
		},
		RequiredScope: model.ScopeCronExec,
		Handler:       handleCronDispatch,
	})
}

func handleCronList(c *gin.Context, _ json.RawMessage) (any, error) {
	tok := APITokenFromContext(c)
	if tok == nil {
		return nil, errNoToken
	}

	slist := singleton.CronShared.GetSortedList()
	out := make([]cronListItem, 0, len(slist))
	for _, cr := range slist {
		if cr == nil {
			continue
		}
		if !cr.HasPermission(c) {
			continue
		}
		out = append(out, cronListItem{
			ID:        cr.ID,
			Name:      cr.Name,
			TaskType:  cr.TaskType,
			Scheduler: cr.Scheduler,
			Cover:     cr.Cover,
			Servers:   cr.Servers,
			Command:   cr.Command,
		})
	}
	return cronListResult{Tasks: out, Count: len(out)}, nil
}

func handleCronDispatch(c *gin.Context, raw json.RawMessage) (any, error) {
	var args cronDispatchArgs
	if err := decodeToolArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.TaskID == 0 {
		return nil, errMCPInvalidArgs("task_id required")
	}

	cr, ok := singleton.CronShared.Get(args.TaskID)
	if !ok {
		return nil, errMCPInvalidArgs("task not found")
	}
	if !cr.HasPermission(c) {
		return nil, errMCPPermDenied
	}
	if err := enforcePATCronDispatchScope(c, cr); err != nil {
		return nil, err
	}

	singleton.ManualTrigger(cr)
	return cronDispatchResult{TaskID: cr.ID, TaskName: cr.Name}, nil
}
