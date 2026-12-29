package tools

// SlicePage describes a single byte-budgeted line range slice.
type SlicePage struct {
	StartLine int  `json:"startLine"` // 1-indexed inclusive
	EndLine   int  `json:"endLine"`   // 1-indexed inclusive
	Bytes     int  `json:"bytes"`
	HasMore   bool `json:"hasMore"`
	NextStart int  `json:"nextStart,omitempty"`
}

// PaginateLines splits lines (starting at 1-indexed startLine) into deterministic
// pages that stay within maxBytes per page while always including at least one line.
func PaginateLines(lines []string, startLine, maxBytes int) []SlicePage {
	if len(lines) == 0 {
		return nil
	}
	if startLine <= 0 {
		startLine = 1
	}
	if maxBytes <= 0 {
		maxBytes = DefaultInlineBytes
	}
	var pages []SlicePage
	i := 0
	for i < len(lines) {
		pageStart := i
		used := 0
		for i < len(lines) {
			lineBytes := len(lines[i]) + 1 // account for '\n'
			if i > pageStart && used+lineBytes > maxBytes {
				break
			}
			used += lineBytes
			i++
		}
		p := SlicePage{
			StartLine: startLine + pageStart,
			EndLine:   startLine + i - 1,
			Bytes:     used,
			HasMore:   i < len(lines),
		}
		if p.HasMore {
			p.NextStart = startLine + i
		}
		pages = append(pages, p)
	}
	return pages
}
