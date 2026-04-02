package parser

type Usage struct {
	Model                    string
	InputTokens              int64
	OutputTokens             int64
	CacheCreationInputTokens int64
	CacheReadInputTokens     int64
}

func (u Usage) MergeFrom(other Usage) Usage {
	out := u
	if other.Model != "" {
		out.Model = other.Model
	}
	if other.InputTokens > 0 {
		out.InputTokens = other.InputTokens
	}
	if other.OutputTokens > 0 {
		out.OutputTokens = other.OutputTokens
	}
	if other.CacheCreationInputTokens > 0 {
		out.CacheCreationInputTokens = other.CacheCreationInputTokens
	}
	if other.CacheReadInputTokens > 0 {
		out.CacheReadInputTokens = other.CacheReadInputTokens
	}
	return out
}
