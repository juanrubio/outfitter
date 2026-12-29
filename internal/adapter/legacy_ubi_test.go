package adapter

import (
	"slices"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

func TestMiseCommandsMigrateLegacyUbi(t *testing.T) {
	t.Parallel()
	tool := domain.Tool{ID: "hive", Binary: "hive", Backend: domain.BackendMiseGitHub, Package: "mdipanjan/hive"}
	cases := []struct {
		name string
		step domain.PlanStep
		want []string
	}{
		{
			name: "update installs before removing the old entry",
			step: domain.PlanStep{Tool: tool, Action: domain.ActionUpdate, Migrate: true, LegacySpec: "ubi:mdipanjan/hive"},
			want: []string{
				"mise use --global github:mdipanjan/hive@latest",
				"mise unuse --global ubi:mdipanjan/hive",
			},
		},
		{
			name: "remove drops both entries",
			step: domain.PlanStep{Tool: tool, Action: domain.ActionRemove, LegacySpec: "ubi:mdipanjan/hive"},
			want: []string{
				"mise unuse --global ubi:mdipanjan/hive",
				"mise prune --tools --yes ubi:mdipanjan/hive",
				"mise unuse --global github:mdipanjan/hive",
				"mise prune --tools --yes github:mdipanjan/hive",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			specs, err := (&Adapter{}).miseCommands(tc.step)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(specs))
			for index, spec := range specs {
				got[index] = spec.Display
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("commands = %q, want %q", got, tc.want)
			}
		})
	}
}
