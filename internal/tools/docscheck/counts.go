package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/juanrubio/outfitter/internal/catalog"
)

var (
	catalogTotals = regexp.MustCompile(`(\d+) curated tools(?:\*\*)? across (\d+) categories and (\d+) (?:preset )?profiles`)
	anyToolCount  = regexp.MustCompile(`\d+ (?:[\w-]+ )?tools\b`)
)

// countedDoc is a document that states current catalog counts. Historical
// records under docs/evidence and docs/superpowers are left out on purpose.
type countedDoc struct {
	path      string
	sentences []countSentence
}

// countSentence matches one sentence that a document must contain. Each
// capture group of pattern holds the number for the count at the same index.
type countSentence struct {
	pattern *regexp.Regexp
	counts  []catalogCount
}

type catalogCount struct {
	noun  string
	value int
}

func check(root string) error {
	cat, err := catalog.LoadDefault()
	if err != nil {
		return fmt.Errorf("load embedded catalog: %w", err)
	}
	return errors.Join(run(root), checkCounts(root, cat), checkToolRows(root, cat))
}

// checkCounts compares the numbers written in the documentation with cat.
func checkCounts(root string, cat *catalog.Catalog) error {
	var failures []string
	for _, doc := range countedDocs(cat) {
		data, err := os.ReadFile(filepath.Join(root, doc.path))
		if err != nil {
			return fmt.Errorf("check catalog counts: %w", err)
		}
		for _, problem := range doc.problems(stripFences(string(data))) {
			failures = append(failures, doc.path+": "+problem)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("docs-check failed on catalog counts:\n%s", strings.Join(failures, "\n"))
	}
	return nil
}

func countedDocs(cat *catalog.Catalog) []countedDoc {
	totals := []countSentence{{catalogTotals, []catalogCount{
		{"tools", len(cat.Tools)},
		{"categories", len(cat.Categories)},
		{"profiles", len(cat.Profiles)},
	}}}
	return []countedDoc{
		{"README.md", totals},
		{productSpec, totals},
		{"docs/specs/tui.md", profileSentences(cat)},
	}
}

// profileSentences expects "(`id`) ... N tools" on one line for every profile.
func profileSentences(cat *catalog.Catalog) []countSentence {
	sentences := make([]countSentence, 0, len(cat.Profiles))
	for _, profile := range cat.Profiles {
		sentences = append(sentences, countSentence{
			pattern: regexp.MustCompile("\\(`" + regexp.QuoteMeta(profile.ID) + "`\\)[^\\d\\n]*(\\d+) tools"),
			counts:  []catalogCount{{"tools in the " + profile.ID + " profile", len(profile.Tools)}},
		})
	}
	return sentences
}

func (d countedDoc) problems(text string) []string {
	var problems []string
	for _, sentence := range d.sentences {
		problems = append(problems, sentence.problems(text)...)
		text = sentence.pattern.ReplaceAllString(text, "\n")
	}
	// What is left was compared with nothing and would go stale unnoticed.
	for _, count := range anyToolCount.FindAllString(text, -1) {
		problems = append(problems, fmt.Sprintf(
			"%q is not checked against the catalog; drop the number or add its sentence to countedDocs", count))
	}
	return problems
}

// problems reports a missing sentence too: otherwise rewording it would
// silently turn the check off.
func (s countSentence) problems(text string) []string {
	matches := s.pattern.FindAllStringSubmatch(text, -1)
	if matches == nil {
		nouns := make([]string, len(s.counts))
		for i, count := range s.counts {
			nouns[i] = count.noun
		}
		return []string{fmt.Sprintf("no sentence states the number of %s (looked for %s)",
			strings.Join(nouns, ", "), s.pattern)}
	}
	var problems []string
	for _, match := range matches {
		for i, count := range s.counts {
			if written := match[i+1]; written != strconv.Itoa(count.value) {
				problems = append(problems, fmt.Sprintf("says %s %s, the embedded catalog has %d",
					written, count.noun, count.value))
			}
		}
	}
	return problems
}
