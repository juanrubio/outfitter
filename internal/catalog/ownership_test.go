package catalog

import (
	"strings"
	"testing"
)

// withoutOwnershipKeys is the embedded catalog as an older Outfitter exported
// it, before global_only and vendor_path existed.
func withoutOwnershipKeys() string {
	var kept []string
	for _, line := range strings.Split(ExportDefault(), "\n") {
		if !strings.HasPrefix(line, "global_only") && !strings.HasPrefix(line, "vendor_path") {
			kept = append(kept, line)
		}
	}
	return "[catalog]\nschema_version = 1\nmode = \"replace\"\n" + strings.Join(kept, "\n")
}

func TestOwnershipFieldsOfTheDefaultCatalog(t *testing.T) {
	t.Parallel()
	for name, load := range map[string]func() (*Catalog, error){
		"built-in":                         LoadDefault,
		"replacement from an older export": func() (*Catalog, error) { return LoadFromBytes([]byte(withoutOwnershipKeys())) },
	} {
		cat, err := load()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, tool := range cat.Tools {
			wantGlobal := tool.ID == "omp" || tool.ID == "synth-city"
			if tool.GlobalOnly != wantGlobal || tool.NeedsExactMiseEntry() != wantGlobal {
				t.Errorf("%s: %s global_only = %v, want %v", name, tool.ID, tool.GlobalOnly, wantGlobal)
			}
			wantPath := ""
			if tool.ID == "opencode" {
				wantPath = "~/.opencode/bin/opencode"
			}
			if tool.VendorPath != wantPath {
				t.Errorf("%s: %s vendor_path = %q, want %q", name, tool.ID, tool.VendorPath, wantPath)
			}
		}
	}
}

func TestOwnershipFieldsOfUserTools(t *testing.T) {
	t.Parallel()
	const tool = "[[tools]]\nid = \"mine\"\nbinary = \"omp\"\nbackend = \"mise:github\"\n"
	for _, test := range []struct {
		name, toml string
		want       bool
	}{
		{"same program under another ID", tool + "package = \"github:can1357/oh-my-pi\"\n", true},
		{"the user turns it off", tool + "package = \"can1357/oh-my-pi\"\nglobal_only = false\n", false},
		{"another program with the same binary", tool + "package = \"someone/omp\"\n", false},
		{"the user turns it on", tool + "package = \"someone/omp\"\nglobal_only = true\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			cat, err := LoadFromBytes([]byte(test.toml))
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := cat.ToolByID("mine"); got.GlobalOnly != test.want {
				t.Fatalf("global_only = %v, want %v", got.GlobalOnly, test.want)
			}
		})
	}
}

func TestVendorPathMustBeAbsolute(t *testing.T) {
	t.Parallel()
	const tool = "[[tools]]\nid = \"mine\"\nbinary = \"mine\"\ninstall_cmd = \"true\"\nupdate_cmd = \"true\"\nbackend = \"vendor\"\n"
	for _, test := range []struct {
		name, toml string
		wantErr    bool
	}{
		{"home path", "vendor_path = \"~/.mine/bin/mine\"\n", false},
		{"absolute path", "vendor_path = \"/opt/mine/bin/mine\"\n", false},
		{"relative path", "vendor_path = \"bin/mine\"\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := LoadFromBytes([]byte(tool + test.toml))
			if (err != nil) != test.wantErr {
				t.Fatalf("err = %v, want an error: %v", err, test.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), "vendor_path") {
				t.Fatalf("err = %v, want it to name vendor_path", err)
			}
		})
	}
}

// TestOpenCodeCanMoveToAnotherBackend covers an overlay that changes only the
// backend: the built-in vendor_path stays behind and must not matter.
func TestOpenCodeCanMoveToAnotherBackend(t *testing.T) {
	t.Parallel()
	_, err := LoadFromBytes([]byte("[[tools]]\nid = \"opencode\"\nbackend = \"mise:npm\"\n"))
	if err != nil {
		t.Fatal(err)
	}
}
