package cli

import (
	"context"

	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/tui"
)

func (s *serverOfPerson) Ask(context.Context, string, jobwords.Decision) (tui.Question, tui.NoQuestion) {
	return nil, tui.NoQuestion{Reason: "The terminal cannot answer a question yet. Answer with a command or in the web app"}
}
