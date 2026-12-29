package domain_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

func describeRules(rules domain.Rules) string {
	var allowed []string
	for _, permission := range []struct {
		name    string
		allowed bool
	}{
		{"run", rules.Run},
		{"compare", rules.Compare},
		{"update", rules.Update},
		{"adopt", rules.Adopt},
		{"remove", rules.Remove},
		{"clean up", rules.CleanUp},
	} {
		if permission.allowed {
			allowed = append(allowed, permission.name)
		}
	}
	if len(allowed) == 0 {
		return "nothing"
	}
	return strings.Join(allowed, ", ")
}

// TestOwnershipRules checks every owner against every action, for the three
// kinds of tools the catalog can describe.
func TestOwnershipRules(t *testing.T) {
	ordinary := domain.Tool{ID: "dust", Binary: "dust", Backend: domain.BackendMiseAqua, Package: "bootandy/dust"}
	globalOnly := domain.Tool{ID: "omp", Binary: "omp", Backend: domain.BackendMiseGitHub, Package: "can1357/oh-my-pi", GlobalOnly: true}
	runtime := domain.Tool{ID: "node", Binary: "node", Backend: domain.BackendMiseGitHub, Package: "node", Runtime: true}

	const (
		managed = "run, compare, update, remove"
		foreign = "run, compare, adopt"
		every   = "run, compare, adopt, remove, clean up"
	)
	want := map[domain.Owner]struct{ ordinary, globalOnly, runtime string }{
		domain.OwnerMise:        {managed, managed, managed},
		domain.OwnerMiseProject: {"nothing", "nothing", "nothing"},
		domain.OwnerAPT:         {foreign, "nothing", "run"},
		domain.OwnerUV:          {foreign, "nothing", "run"},
		domain.OwnerVendor:      {foreign, "nothing", "run"},
		domain.OwnerSource:      {foreign, "nothing", "run"},
		domain.OwnerNPM:         {every, "nothing", "run"},
		domain.OwnerBun:         {foreign, "nothing", "run"},
		domain.OwnerPip:         {foreign, "nothing", "run"},
		domain.OwnerHomebrew:    {foreign, "nothing", "run"},
		domain.OwnerNVM:         {foreign, "nothing", "run"},
		domain.OwnerN:           {foreign, "nothing", "run"},
		domain.OwnerStandalone:  {every, every, "run, clean up"},
		domain.OwnerUnknown:     {foreign, "nothing", "run"},
		"an owner nobody added": {"nothing", "nothing", "nothing"},
	}
	for _, owner := range domain.Owners() {
		if _, ok := want[owner]; !ok {
			t.Errorf("owner %q has no expected rules here", owner)
		}
	}
	for owner, expected := range want {
		for _, test := range []struct {
			name string
			tool domain.Tool
			want string
		}{
			{"ordinary", ordinary, expected.ordinary},
			{"global_only", globalOnly, expected.globalOnly},
			{"runtime", runtime, expected.runtime},
		} {
			if got := describeRules(test.tool.Rules(owner)); got != test.want {
				t.Errorf("%s tool owned by %q: allowed %s, want %s", test.name, owner, got, test.want)
			}
		}
	}
}

func TestEachBackendManagesItsOwnCopies(t *testing.T) {
	for backend, owner := range map[domain.BackendType]domain.Owner{
		domain.BackendMiseAqua:   domain.OwnerMise,
		domain.BackendMiseUbi:    domain.OwnerMise,
		domain.BackendMiseGitHub: domain.OwnerMise,
		domain.BackendMiseNPM:    domain.OwnerMise,
		domain.BackendUV:         domain.OwnerUV,
		domain.BackendAPT:        domain.OwnerAPT,
		domain.BackendVendor:     domain.OwnerVendor,
		domain.BackendSource:     domain.OwnerSource,
	} {
		tool := domain.Tool{ID: "x", Backend: backend}
		if !tool.Manages(owner) {
			t.Errorf("%s does not manage a copy owned by %s", backend, owner)
		}
		for _, other := range domain.Owners() {
			if other != owner && tool.Manages(other) {
				t.Errorf("%s manages a copy owned by %s", backend, other)
			}
		}
	}
}

// TestGlobalOnlyNeedsAMiseBackend covers a user catalog that builds a
// global_only tool from source: the field must not block that.
func TestGlobalOnlyNeedsAMiseBackend(t *testing.T) {
	tool := domain.Tool{ID: "omp", Binary: "omp", Backend: domain.BackendSource, GlobalOnly: true}
	if got := describeRules(tool.Rules(domain.OwnerNPM)); got != "run, compare, adopt, remove, clean up" {
		t.Fatalf("allowed %s, want the rules of an ordinary tool", got)
	}
}

// TestOwnershipTableInSpecMatchesTheCode reads the table in product.md, so
// that the written rule and the rule in use cannot drift apart.
func TestOwnershipTableInSpecMatchesTheCode(t *testing.T) {
	data, err := os.ReadFile("../../docs/specs/product.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "### 3.4 Who Owns an Installed Program")
	if !found {
		t.Fatal("product.md has no section 3.4 on ownership")
	}
	section, _, _ = strings.Cut(section, "\n---")

	// No backend manages these owners for a tool built this way, so the tool
	// shows the table as written.
	tool := domain.Tool{ID: "x", Backend: domain.BackendMiseAqua}
	otherBackend := domain.Tool{ID: "x", Backend: domain.BackendSource}
	code := regexp.MustCompile("`([^`]+)`")
	documented := map[domain.Owner]bool{}
	for _, line := range strings.Split(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 9 || !strings.Contains(cells[1], "`") {
			continue
		}
		var columns []string
		for _, cell := range cells[3:8] {
			columns = append(columns, strings.TrimSpace(cell))
		}
		for _, match := range code.FindAllStringSubmatch(cells[1], -1) {
			owner := domain.Owner(match[1])
			documented[owner] = true
			subject := tool
			if tool.Manages(owner) {
				subject = otherBackend
			}
			rules := subject.Rules(owner)
			for index, allowed := range []bool{rules.Run, rules.Compare, rules.Adopt, rules.Remove, rules.CleanUp} {
				want := "no"
				if allowed {
					want = "yes"
				}
				if columns[index] != want {
					t.Errorf("product.md says %q for %s in column %d, the code says %q", columns[index], owner, index+1, want)
				}
			}
		}
	}
	for _, owner := range domain.Owners() {
		if !documented[owner] {
			t.Errorf("owner %q is missing from the table in product.md", owner)
		}
	}
}

// TestOwnerFromOlderState covers a state cached before owners were recorded:
// until it is inspected again, nothing may be deleted because of it.
func TestOwnerFromOlderState(t *testing.T) {
	for provenance, want := range map[domain.Provenance]domain.Owner{
		domain.ProvenanceMise:       domain.OwnerMise,
		domain.ProvenanceAPT:        domain.OwnerAPT,
		domain.ProvenanceUV:         domain.OwnerUV,
		domain.ProvenanceVendor:     domain.OwnerVendor,
		domain.ProvenanceSource:     domain.OwnerSource,
		domain.ProvenanceExternal:   domain.OwnerUnknown,
		domain.ProvenanceUnverified: domain.OwnerUnknown,
		domain.ProvenanceNone:       "",
		"":                          "",
	} {
		if got := (domain.ToolState{Provenance: provenance}).InstalledBy(); got != want {
			t.Errorf("provenance %q: owner %q, want %q", provenance, got, want)
		}
	}
	recorded := domain.ToolState{Provenance: domain.ProvenanceExternal, Owner: domain.OwnerNPM}
	if got := recorded.InstalledBy(); got != domain.OwnerNPM {
		t.Errorf("recorded owner ignored: %q", got)
	}
}
