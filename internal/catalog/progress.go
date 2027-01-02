package catalog

import (
	"fmt"
	"strings"
)

type Progress struct {
	stage, label   string
	Summary        string
	Current, Total int
	Publishing     bool
}

func (p Progress) Text(lang Language) string {
	parts := []string{p.stage}
	if p.Total > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d", p.Current, p.Total), fmt.Sprintf(lang.Text("Quedan %d", "%d remaining"), p.Total-p.Current))
	} else if p.Current > 0 {
		parts = append(parts, fmt.Sprint(p.Current))
	}
	if p.label != "" {
		parts = append(parts, p.label)
	}
	return strings.Join(parts, " · ")
}

func (o Options) report(es, en string, current, total int, label string) {
	if o.Notify != nil {
		o.Notify(Progress{stage: o.Lang.Text(es, en), Current: current, Total: total, label: label})
	}
}

func (c *catalog) publicationProgress(n int) {
	c.options.update(Progress{stage: c.options.Lang.Text("Publicando catálogo", "Publishing catalog"), Current: n, Total: len(c.pending) + 1, Publishing: true})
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
