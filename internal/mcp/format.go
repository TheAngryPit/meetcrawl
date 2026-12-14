package mcp

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func clientNameFromInitialize(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "untrusted:"
	}
	return "untrusted:" + name
}

func formatToolResult(result *sdkmcp.CallToolResult) (*sdkmcp.CallToolResult, error) {
	const prefix = UntrustedPrefix + "\n\n"
	const resultBudget = maxResultBytes - 128
	text := result.Content[0].(*sdkmcp.TextContent)
	structured, _ := result.StructuredContent.(json.RawMessage)
	prefixed := prefix + text.Text
	text.Text = prefixed

	if len(structured)+len(prefixed) < resultBudget {
		wire, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		if len(wire) <= resultBudget {
			return result, nil
		}
	}

	result.StructuredContent = nil
	text.Text = ""
	empty, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	text.Text = fitText(prefixed, resultBudget-len(empty))
	return result, nil
}

func fitText(text string, budget int) string {
	const suffix = "\n\n[truncated: response size cap]"
	end := min(len(text), budget)
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	encoded, _ := json.Marshal(text[:end])
	if end == len(text) && len(encoded)-2 <= budget {
		return text
	}

	encodedSuffix, _ := json.Marshal(suffix)
	cut := min(len(encoded)-1, budget-(len(encodedSuffix)-2)+1)
	var preview string
	for {
		if old := encoded[cut]; utf8.RuneStart(old) {
			encoded[cut] = '"'
			if json.Unmarshal(encoded[:cut+1], &preview) == nil {
				return preview + suffix
			}
			encoded[cut] = old
		}
		cut--
	}
}
