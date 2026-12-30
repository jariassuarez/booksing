package main

import (
	"fmt"
	"strings"
)

type progress struct {
	stage, label, summary string
	current, total        int
	publishing            bool
}

func (p progress) text(lang uiLanguage) string {
	parts := []string{p.stage}
	if p.total > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d", p.current, p.total), fmt.Sprintf(lang.text("Quedan %d", "%d remaining"), p.total-p.current))
	} else if p.current > 0 {
		parts = append(parts, fmt.Sprint(p.current))
	}
	if p.label != "" {
		parts = append(parts, p.label)
	}
	return strings.Join(parts, " · ")
}

func (o options) report(es, en string, current, total int, label string) {
	if o.notify != nil {
		o.notify(progress{stage: o.lang.text(es, en), current: current, total: total, label: label})
	}
}

func (c *catalog) publicationProgress(n int) {
	c.options.update(progress{stage: c.options.lang.text("Publicando catálogo", "Publishing catalog"), current: n, total: len(c.pending) + 1, publishing: true})
}

func (s catalogState) originalCount() int {
	n := 0
	for _, rec := range s.Files {
		if rec.Hash != "" {
			n++
		}
	}
	return n
}
