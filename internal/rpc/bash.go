package rpc

import (
	"context"
	"encoding/json"
)

// BashResult is Pi's result of a user shell command.
type BashResult struct {
	Output         string `json:"output"`
	ExitCode       int    `json:"exitCode"`
	Cancelled      bool   `json:"cancelled"`
	Truncated      bool   `json:"truncated"`
	FullOutputPath string `json:"fullOutputPath"`
}

// Bash runs a user shell command through Pi (the editor's `!cmd`). With
// excludeFromContext (`!!cmd`) the output is stored in the session but not sent
// to the model. It blocks until the command finishes; output also streams as
// bash_execution_update events carrying the command id.
func (c *Client) Bash(ctx context.Context, command string, excludeFromContext bool) (BashResult, error) {
	resp, err := c.Call(ctx, map[string]any{"type": "bash", "command": command, "excludeFromContext": excludeFromContext})
	var r BashResult
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(resp.Data, &r)
	return r, err
}

// AbortBash stops the running shell command.
func (c *Client) AbortBash(ctx context.Context) error {
	_, err := c.Call(ctx, map[string]any{"type": "abort_bash"})
	return err
}
