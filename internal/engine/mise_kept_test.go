package engine

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/adapter"
	"github.com/juanrubio/outfitter/internal/domain"
)

func TestKeptByMise(t *testing.T) {
	t.Parallel()
	const installed = `{
		"github:Owner/Tool":[{"version":"1.0.0","installed":true,"active":false},{"version":"1.1.0","installed":true,"active":false}],
		"ubi:owner/other":[{"version":"0.5.0","installed":true,"active":false}],
		"broot":[{"version":"1.2.0","installed":true,"active":false}]
	}`
	inspector := &Inspector{
		HomeDir:  t.TempDir(),
		LookPath: lookPathFromMap(map[string]string{"mise": "/opt/mise"}),
		Runner:   &fakeRunner{respond: func(context.Context, string, ...string) ([]byte, error) { return []byte(installed), nil }},
	}
	for _, test := range []struct {
		pkg    string
		legacy string
		want   []string
	}{
		{"owner/tool[bin=tool]", "", []string{"1.0.0", "1.1.0"}},
		{"broot", "", []string{"1.2.0"}},
		{"owner/other", "", nil}, // the old ubi copy was not part of the removal
		{"owner/other", "ubi:owner/other", []string{"0.5.0"}},
		{"owner/gone", "", nil},
	} {
		step := domain.PlanStep{Tool: testTool("tool", "tool", domain.BackendMiseGitHub, test.pkg), LegacySpec: test.legacy}
		if got := inspector.KeptByMise(t.Context(), step); !slices.Equal(got, test.want) {
			t.Errorf("%s: kept %q, want %q", test.pkg, got, test.want)
		}
	}
}

// TestRunnerSaysWhatMiseKept covers removals that work, although mise leaves the
// tool on disk.
func TestRunnerSaysWhatMiseKept(t *testing.T) {
	t.Parallel()
	const note = "mise kept 1.0.0 on disk: it is still running, or another mise config needs it"
	tool := testTool("tool", "tool", domain.BackendMiseGitHub, "owner/tool")
	runtime := runtimeTestTool()
	for _, test := range []struct {
		name string
		step domain.PlanStep
		kept []string
		fail bool
		want string
	}{
		{"kept", domain.PlanStep{Tool: tool, Action: domain.ActionRemove}, []string{"1.0.0"}, false, note},
		{"gone", domain.PlanStep{Tool: tool, Action: domain.ActionRemove}, nil, false, ""},
		{"a failed removal", domain.PlanStep{Tool: tool, Action: domain.ActionRemove}, []string{"1.0.0"}, true, ""},
		{"an update", domain.PlanStep{Tool: tool, Action: domain.ActionUpdate}, []string{"1.0.0"}, false, ""},
		{"a runtime, which stays on purpose", domain.PlanStep{Tool: runtime, Action: domain.ActionRemove}, []string{"1.0.0"}, false, ""},
		{"another manager's copy", domain.PlanStep{
			Tool: tool, Action: domain.ActionRemove, RemovePath: "/x/tool", Command: "rm /x/tool",
		}, []string{"1.0.0"}, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			runner := NewRunner(RunnerOptions{
				HomeDir: t.TempDir(), LogDir: t.TempDir(),
				LookPath: func(string) (string, error) { return "/opt/mise", nil },
				CommandExecutor: CommandExecutorFunc(func(context.Context, adapter.CommandSpec, func(string)) (int, error) {
					if test.fail {
						return 1, errors.New("boom")
					}
					return 0, nil
				}),
				KeptByMise: func(context.Context, domain.PlanStep) []string { return test.kept },
			})
			var lines []string
			result := runner.Run(t.Context(), domain.ActionPlan{Removals: []domain.PlanStep{test.step}}, func(event StepEvent) {
				if event.Line != "" {
					lines = append(lines, event.Line)
				}
			})
			if step := result.Steps[0]; step.Note() != test.want || step.Success == test.fail {
				t.Errorf("success = %v, note = %q, want %q", step.Success, step.Note(), test.want)
			}
			log, err := os.ReadFile(result.LogPath)
			if err != nil {
				t.Fatal(err)
			}
			if shown := slices.Contains(lines, note); shown != (test.want != "") || strings.Contains(string(log), note) != shown {
				t.Errorf("shown = %v, lines %q, log:\n%s", shown, lines, log)
			}
		})
	}
}
