package app

import (
	"bytes"
	"context"

	"github.com/leandrodaf/barnraise/internal/domain"
)

// budgetBreaks lists, one sentence each, the files of the branch that break
// the project's file budget: a file past the line limit, or one already
// over it that grew by more than the few lines that wire a new file in.
// Big files cost every agent that reads them and are where two items meet
// in a rebase conflict; the budget keeps new code in files of its own.
func (s *Service) budgetBreaks(ctx context.Context, p *Project, it *domain.Item, main, head string, files []string) []string {
	b := p.Cfg().FileBudget
	g := p.Ports().Git
	if !b.Applies(it.CreatedAt) || g == nil || main == "" || head == "" {
		return nil
	}
	var out []string
	for _, f := range files {
		after, ok := textLines(g.Show(ctx, head, f))
		if !ok || after <= b.Lines {
			continue
		}
		before := 0
		if g.ExistsAt(ctx, main, f) {
			before, _ = textLines(g.Show(ctx, main, f))
		}
		if why := b.Breaks(f, before, after); why != "" {
			out = append(out, why)
		}
	}
	return out
}

// textLines counts the lines of a text file; false for a binary one or a
// file that could not be read.
func textLines(data []byte, err error) (int, bool) {
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return 0, false
	}
	n := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n, true
}
