package snapshot

import (
	"os"
	"path/filepath"
	"sort"
)

// DetectedStack summarizes languages and frameworks detected in a project root.
type DetectedStack struct {
	Languages  []string `json:"languages,omitempty"`
	Frameworks []string `json:"frameworks,omitempty"`
}

// DetectStack inspects marker files in root (Go, Rust, TS/Bun/Node, Python, KiCad)
// without walking deep directory trees.
func DetectStack(root string) DetectedStack {
	entries, err := os.ReadDir(root)
	if err != nil {
		return DetectedStack{}
	}
	hasFile := func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	}
	hasExt := func(ext string) bool {
		for _, e := range entries {
			if !e.IsDir() && filepath.Ext(e.Name()) == ext {
				return true
			}
		}
		return false
	}

	langs := map[string]bool{}
	fws := map[string]bool{}

	if hasFile("go.mod") {
		langs["go"] = true
	}
	if hasFile("Cargo.toml") {
		langs["rust"] = true
		fws["cargo"] = true
	}
	if hasFile("tsconfig.json") {
		langs["typescript"] = true
	}
	if hasFile("package.json") {
		if !langs["typescript"] {
			langs["javascript"] = true
		}
		fws["node"] = true
	}
	if hasFile("bun.lock") || hasFile("bun.lockb") || hasFile("bunfig.toml") {
		fws["bun"] = true
	}
	if hasFile("pyproject.toml") || hasFile("requirements.txt") || hasFile("setup.py") {
		langs["python"] = true
	}
	if hasExt(".kicad_pro") || hasExt(".kicad_sch") || hasExt(".kicad_pcb") {
		langs["kicad"] = true
		fws["eda"] = true
	}

	return DetectedStack{
		Languages:  sortedKeys(langs),
		Frameworks: sortedKeys(fws),
	}
}

func sortedKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
