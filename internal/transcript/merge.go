package transcript

// MergeMessages merges incoming messages into existing by ID, preserving
// existing order and appending new messages. Incoming updates replace or
// merge fields (streaming text, tool results, usage) rather than duplicating
// rows; a final non-streaming update clears Streaming.
func MergeMessages(existing, incoming []Message) []Message {
	if len(existing) == 0 && len(incoming) == 0 {
		return nil
	}
	out := make([]Message, 0, len(existing)+len(incoming))
	index := make(map[string]int, len(existing)+len(incoming))
	for _, m := range existing {
		mc := cloneMessage(m)
		if mc.ID != "" {
			index[mc.ID] = len(out)
		}
		out = append(out, mc)
	}
	for _, m := range incoming {
		mc := cloneMessage(m)
		if mc.ID != "" {
			if idx, ok := index[mc.ID]; ok {
				out[idx] = mergeMessage(out[idx], mc)
				continue
			}
			index[mc.ID] = len(out)
		}
		out = append(out, mc)
	}
	return out
}

func mergeMessage(dst, src Message) Message {
	if src.Role != "" {
		dst.Role = src.Role
	}
	if src.Author != "" {
		dst.Author = src.Author
	}
	if src.Agent != "" {
		dst.Agent = src.Agent
	}
	if src.Model != "" {
		dst.Model = src.Model
	}
	if src.CreatedAt != "" {
		dst.CreatedAt = src.CreatedAt
	}
	dst.Streaming = src.Streaming
	if len(src.Usage) > 0 {
		dst.Usage = addUsage(dst.Usage, src.Usage)
	}
	if src.CostUSD != 0 {
		dst.CostUSD = src.CostUSD
	}
	if src.ContextPercent != 0 {
		dst.ContextPercent = src.ContextPercent
	}
	if len(src.Parts) > 0 {
		dst.Parts = mergeParts(dst.Parts, src.Parts)
	}
	return dst
}

func mergeParts(existing, incoming []Part) []Part {
	out := make([]Part, len(existing))
	for i, p := range existing {
		out[i] = clonePart(p)
	}
	used := make([]bool, len(out))
	for _, in := range incoming {
		in = clonePart(in)
		match := -1
		switch {
		case in.Type == "tool" && in.Tool != nil && in.Tool.ID != "":
			for i := range out {
				if !used[i] && out[i].Type == "tool" && out[i].Tool != nil && out[i].Tool.ID == in.Tool.ID {
					match = i
					break
				}
			}
		case in.Type == "progress_card" && in.Batch != nil:
			for i := range out {
				if !used[i] && out[i].Type == "progress_card" && out[i].Batch != nil && out[i].Batch.BatchID == in.Batch.BatchID {
					match = i
					break
				}
			}
		default:
			for i := range out {
				if !used[i] && out[i].Type == in.Type {
					match = i
					break
				}
			}
		}
		if match < 0 {
			out = append(out, in)
			used = append(used, true)
			continue
		}
		used[match] = true
		switch {
		case in.Type == "tool" && in.Tool != nil:
			if out[match].Tool == nil {
				out[match].Tool = in.Tool
			} else {
				mergeToolInfo(out[match].Tool, in.Tool)
			}
		case in.Type == "progress_card" && in.Batch != nil:
			out[match].Batch = in.Batch
		default:
			if in.Text != "" {
				out[match].Text = in.Text
			}
			if in.DurationMs != 0 {
				out[match].DurationMs = in.DurationMs
			}
		}
	}
	return out
}

func mergeToolInfo(dst, src *ToolInfo) {
	if src.Name != "" {
		dst.Name = src.Name
	}
	if src.Input != nil {
		dst.Input = cloneAny(src.Input)
	}
	if src.Summary != "" {
		dst.Summary = src.Summary
	}
	if src.ArgsPreview != "" {
		dst.ArgsPreview = src.ArgsPreview
	}
	if src.Result != "" {
		dst.Result = src.Result
	}
	if src.Status != "" {
		if dst.Status == "" || dst.Status == StatusRunning || src.Status != StatusRunning {
			dst.Status = src.Status
		}
	}
	if src.FilePath != "" {
		dst.FilePath = src.FilePath
	}
	if src.Additions != 0 {
		dst.Additions = src.Additions
	}
	if src.Deletions != 0 {
		dst.Deletions = src.Deletions
	}
	if src.DurationMs != 0 {
		dst.DurationMs = src.DurationMs
	}
	if src.Input != nil {
		finalizeTool(dst)
	}
	if dst.Summary == "" {
		dst.Summary = ToolSummary(dst.Name, dst.Input)
	}
}

func cloneMessage(m Message) Message {
	c := m
	c.Parts = make([]Part, len(m.Parts))
	for i, p := range m.Parts {
		c.Parts[i] = clonePart(p)
	}
	if m.Usage != nil {
		c.Usage = make(map[string]int64, len(m.Usage))
		for k, v := range m.Usage {
			c.Usage[k] = v
		}
	}
	return c
}

func clonePart(p Part) Part {
	c := p
	if p.Tool != nil {
		t := *p.Tool
		t.Input = cloneAny(p.Tool.Input)
		c.Tool = &t
	}
	if p.Batch != nil {
		b := *p.Batch
		b.Items = append([]BatchItem(nil), p.Batch.Items...)
		c.Batch = &b
	}
	return c
}

func cloneAny(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = cloneAny(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneAny(e)
		}
		return out
	}
	return v
}
