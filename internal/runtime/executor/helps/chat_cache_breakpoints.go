package helps

import (
	"bytes"
	"fmt"

	"github.com/MoeForge/moego/ojson"
)

// PreserveChatCacheBreakpointsDoc maps opt-in Chat text markers onto Responses.
// Count user messages only: tool calls may expand into several input items.
// Leave one write slot for the implicit endpoint and never forward a custom TTL.
func PreserveChatCacheBreakpointsDoc(doc *ojson.Doc, raw []byte) {
	if !bytes.Contains(raw, []byte(`"prompt_cache_breakpoint"`)) ||
		ojson.GetBytesNoCopy(raw, "prompt_cache_options.mode").String() != "implicit" {
		return
	}
	input := doc.Get("input").Array()
	var paths []string
	next := 0
	for _, m := range ojson.GetBytesNoCopy(raw, "messages").Array() {
		if m.Get("role").String() != "user" {
			continue
		}
		for next < len(input) && input[next].Get("role").String() != "user" {
			next++
		}
		if next == len(input) {
			return
		}
		i := next
		next++
		parts := m.Get("content")
		if !parts.IsArray() {
			continue
		}
		out := input[i].Get("content").Array()
		for j, p := range parts.Array() {
			if p.Get("type").String() != "text" || p.Get("prompt_cache_breakpoint.mode").String() != "explicit" {
				continue
			}
			if j >= len(out) || out[j].Get("type").String() != "input_text" ||
				out[j].Get("text").String() != p.Get("text").String() || len(paths) == 3 {
				return
			}
			paths = append(paths, fmt.Sprintf("input.%d.content.%d.prompt_cache_breakpoint.mode", i, j))
		}
	}
	if len(paths) > 0 {
		_ = doc.Set("prompt_cache_options.mode", "implicit")
		for _, path := range paths {
			_ = doc.Set(path, "explicit")
		}
	}
}
