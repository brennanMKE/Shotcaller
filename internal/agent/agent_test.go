package agent

import "testing"

func TestSplit(t *testing.T) {
	for _, c := range []struct{ name, in, spoken, full string }{
		{"summary and answer", "<spoken>All tests pass.</spoken>\n\n`go test` passed.", "All tests pass.", "`go test` passed."},
		{"summary only", "<spoken>Done.</spoken>", "Done.", "Done."},
		{"no summary", "## Result\n\nmore", "Result", "## Result\n\nmore"},
		{"marks and links", "See **the** [plan](docs/PLAN.md).", "See the plan.", "See **the** [plan](docs/PLAN.md)."},
		{"only code", "```\nx\n```", "The answer is on the screen.", "```\nx\n```"},
	} {
		if spoken, full := Split(c.in); spoken != c.spoken || full != c.full {
			t.Errorf("%s: got %q, %q", c.name, spoken, full)
		}
	}
}
