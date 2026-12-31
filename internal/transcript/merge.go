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
	if src.AuthorLabel != "" {
		dst.AuthorLabel = src.AuthorLabel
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
	// Streaming merges conservatively: an incoming streaming update turns
	// streaming on, while a non-streaming update clears it only when it
	// carries a complete final state (non-empty text/thinking or a finished
	// tool), so an empty partial delta cannot freeze a streaming message.
	if src.Streaming {
		dst.Streaming = true
	} else if isFinalMessage(src) {
		dst.Streaming = false
	}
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
	// positions records existing text/thinking parts by type in order;
	// incoming parts of those types merge by ordinal among the same type
	// (1st text with 1st text, 2nd with 2nd), so multiple same-type parts
	// never shift onto the wrong one when an update carries fewer parts.
	positions := map[string][]int{}
	for i := range out {
		if out[i].Type != "tool" && out[i].Type != "progress_card" {
			positions[out[i].Type] = append(positions[out[i].Type], i)
		}
	}
	nextOrd := map[string]int{}
	usedTool := map[int]bool{}
	usedCard := map[int]bool{}
	for _, in := range incoming {
		in = clonePart(in)
		match := -1
		switch {
		case in.Type == "tool" && in.Tool != nil && in.Tool.ID != "":
			for i := range out {
				if !usedTool[i] && out[i].Type == "tool" && out[i].Tool != nil && out[i].Tool.ID == in.Tool.ID {
					match = i
					usedTool[i] = true
					break
				}
			}
		case in.Type == "progress_card" && in.Batch != nil:
			for i := range out {
				if !usedCard[i] && out[i].Type == "progress_card" && out[i].Batch != nil && out[i].Batch.BatchID == in.Batch.BatchID {
					match = i
					usedCard[i] = true
					break
				}
			}
		default:
			ord := nextOrd[in.Type]
			nextOrd[in.Type] = ord + 1
			if ord < len(positions[in.Type]) {
				match = positions[in.Type][ord]
			}
		}
		if match < 0 {
			idx := len(out)
			out = append(out, in)
			if in.Type != "tool" && in.Type != "progress_card" {
				positions[in.Type] = append(positions[in.Type], idx)
			}
			continue
		}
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

// isFinalMessage reports whether an incoming non-streaming update carries a
// complete state that may clear the streaming flag.
func isFinalMessage(m Message) bool {
	for _, p := range m.Parts {
		switch p.Type {
		case "text", "thinking":
			if p.Text != "" {
				return true
			}
		case "tool":
			if p.Tool != nil && (p.Tool.Status == StatusDone || p.Tool.Status == StatusError || p.Tool.Result != "") {
				return true
			}
		}
	}
	return false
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
