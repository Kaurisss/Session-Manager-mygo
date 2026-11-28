package session

import (
	"fmt"
	"strings"
)

// ExportOptions configures Markdown export of a turn or full transcript.
type ExportOptions struct {
	Style           AgentReaderStyle
	AppName         string
	YouLabel        string
	ProjectDir      string
	IncludeThinking bool
}

// TurnToMarkdown renders a single SessionTurn as clean Markdown.
func TurnToMarkdown(turn SessionTurn, opts ExportOptions) string {
	if opts.YouLabel == "" {
		opts.YouLabel = "你"
	}
	if opts.AppName == "" {
		opts.AppName = "Assistant"
	}
	var sections []string
	for _, ev := range turn.LeadingEvents {
		sections = append(sections, "> "+DescribeEvent(ev))
	}
	if turn.Question != nil {
		head := "**" + opts.YouLabel + "**"
		if turn.Question.TS > 0 {
			head += " " + FormatShortDateTime(turn.Question.TS)
		}
		sections = append(sections, head+"\n\n"+turn.Question.Text)
	}
	var stepLines []string
	for _, st := range turn.Steps {
		stepLines = append(stepLines, exportStepLines(st, opts, 0)...)
	}
	if len(stepLines) > 0 {
		sections = append(sections, strings.Join(stepLines, "\n"))
	}
	if turn.Final != nil {
		head := "**" + opts.AppName + "**"
		if turn.Final.TS > 0 {
			head += " " + FormatShortDateTime(turn.Final.TS)
		}
		sections = append(sections, head+"\n\n"+turn.Final.Text)
	}
	for _, ev := range turn.TrailingEvents {
		sections = append(sections, "> "+DescribeEvent(ev))
	}
	return strings.Join(sections, "\n\n")
}

func exportStepLines(st TimelineStep, opts ExportOptions, depth int) []string {
	pad := strings.Repeat("  ", depth)
	switch st.Kind {
	case StepThinking:
		if !opts.IncludeThinking {
			return nil
		}
		body := ""
		if st.Thinking != nil {
			body = st.Thinking.FullText
			if body == "" {
				body = st.Thinking.Text
			}
			if body == "" {
				body = st.Thinking.Summary
			}
		}
		label := opts.Style.ThinkingLabel
		if body != "" {
			return []string{fmt.Sprintf("%s- %s: %s", pad, label, strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n"+pad+"  "))}
		}
		return []string{fmt.Sprintf("%s- %s", pad, label)}
	case StepMerged:
		lines := []string{fmt.Sprintf("%s- %s %s", pad, opts.Style.StepSuccess, FormatStepTitle(st, opts.Style, opts.ProjectDir))}
		for _, ch := range st.Children {
			lines = append(lines, exportStepLines(ch, opts, depth+1)...)
		}
		return lines
	case StepNote:
		return []string{fmt.Sprintf("%s- %s", pad, strings.TrimSpace(st.NoteText))}
	case StepEvent:
		if st.Event != nil {
			return []string{fmt.Sprintf("%s- %s", pad, DescribeEvent(*st.Event))}
		}
		return nil
	case StepTool:
		glyph := opts.Style.StepSuccess
		if st.Status == ToolError {
			glyph = opts.Style.StepError
		}
		line := fmt.Sprintf("%s- %s %s", pad, glyph, FormatStepTitle(st, opts.Style, opts.ProjectDir))
		var meta []string
		if st.Status == ToolError {
			meta = append(meta, "失败")
		} else if st.Status == ToolInterrupted {
			meta = append(meta, "已中断")
		}
		if st.Result != nil && st.Result.ExitCode != nil && *st.Result.ExitCode != 0 {
			meta = append(meta, fmt.Sprintf("exit %d", *st.Result.ExitCode))
		}
		if st.Call != nil && st.Call.Diff != nil {
			meta = append(meta, fmt.Sprintf("+%d −%d", st.Call.Diff.Added, st.Call.Diff.Removed))
		}
		if len(meta) > 0 {
			line += " — " + strings.Join(meta, " · ")
		}
		return []string{line}
	}
	return nil
}

// TranscriptToMarkdown renders a full session into a Markdown document.
func TranscriptToMarkdown(title string, turns []SessionTurn, opts ExportOptions) string {
	var blocks []string
	for _, t := range turns {
		if md := TurnToMarkdown(t, opts); md != "" {
			blocks = append(blocks, md)
		}
	}
	return "# " + title + "\n\n" + strings.Join(blocks, "\n\n---\n\n") + "\n"
}

// SafeFileName strips OS-disallowed filename characters for Markdown export defaults.
func SafeFileName(title, fallbackID string) string {
	replacer := strings.NewReplacer(
		`\`, " ", `/`, " ", `:`, " ", `*`, " ", `?`, " ",
		`"`, " ", `<`, " ", `>`, " ", `|`, " ", "\n", " ", "\r", " ", "\t", " ",
	)
	clean := strings.Join(strings.Fields(replacer.Replace(title)), " ")
	if clean == "" {
		clean = fallbackID
	}
	clean = TruncateRunes(clean, 60)
	clean = strings.TrimSuffix(clean, "…")
	return strings.TrimSpace(clean) + ".md"
}
