package agent

import (
	"context"
	"sync"
	"testing"

	novaagent "github.com/AutumnsGrove/nova/agent"
	"github.com/AutumnsGrove/nova/tool"
)

// What the model reads back is a sentence: nova's "blocked:" and this package's "error:" are prefixes the transcript
// used to repeat to her verbatim (issue #67).
func TestAToolResultReachesHerWithoutAServicePrefix(t *testing.T) {
	state := &RunState{}
	cases := map[string]string{
		// A blocked call carries both prefixes: tool.Errorf around nova's own "blocked: ".
		"error: blocked: the step limit for this turn has been reached": "the step limit for this turn has been reached",
		"error: I could not find that rating in her words.":             "I could not find that rating in her words.",
		"Nothing in her library matches that.":                          "Nothing in her library matches that.",
	}
	for in, want := range cases {
		got := state.plainResult(context.Background(), novaagent.ToolCall{}, tool.Result{Content: in, IsError: true})
		if got.Content != want {
			t.Errorf("plainResult(%q) = %q, want %q", in, got.Content, want)
		}
		if !got.IsError {
			t.Errorf("plainResult(%q) cleared the error flag", in)
		}
	}
}

// Nova may call the TurnEnd hook and return from Run on different goroutines, so the turn's end state is guarded.
// This is the guard the race detector found missing under load (S11): endTurn read Ended and stopped while the
// turn wrote them. It is only meaningful under `go test -race`, which is how make test runs.
func TestTheTurnEndStateIsSafeWhileTheTurnFinishes(t *testing.T) {
	state := &RunState{}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 2000; i++ {
			state.endTurn(context.Background(), novaagent.Turn{})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 2000; i++ {
			state.setEnded("done")
			state.markStopped()
			_ = state.ended()
			_ = state.isStopped()
		}
	}()
	wg.Wait()
}
