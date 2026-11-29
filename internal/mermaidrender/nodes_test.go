package mermaidrender

import (
	"maps"
	"strings"
	"testing"
)

func TestFlowchartSourceLines(t *testing.T) {
	source := "---\ntitle: test\n---\n%% line; Comment-->Ignored\ngraph LR; A-->B\n" +
		"A[\"B; C\ndisplay\"] -->|route| C((end))\nclassDef special fill:red\n" +
		"B{decision}:::special --> D\nsubgraph Group\n E-->F\nend"
	want := map[string]int{"A": 6, "B": 9, "C": 7, "D": 9, "E": 11, "F": 11}
	if got := flowchartLines(source); !maps.Equal(got.nodes, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := flowchartLines("sequenceDiagram\n A->>B: text"); len(got.nodes) != 0 {
		t.Fatal(got)
	}
}

func TestSVGNodeHits(t *testing.T) {
	const svg = `<svg viewBox="10 20 100 100"><g transform="translate(10 20)">
<g data-et="node" data-id="A"><rect class="basic label-container" x="5" y="5" width="15" height="20"/></g>
<g data-et="node" data-id="B"><polygon class="label-container" transform="translate(40 0)" points="10,0 20,10 10,20 0,10"/></g>
<g data-et="node" data-id="C"><circle class="label-container" cx="80" cy="80" r="15"/></g>
<g data-et="node" data-id="D" transform="scale(2)"><rect class="label-container" width="100" height="100"/></g>
<g class="edgeLabel"><g class="label" data-id="L_A_B_0"><foreignObject x="25" y="60" width="10" height="8"><div><span><p>Approved</p></span></div></foreignObject></g></g></g></svg>`
	lines := flowSources{nodes: map[string]int{"A": 2, "B": 3, "C": 4, "D": 5}, labels: map[edgeLabel]int{{"L_A_B", "Approved"}: 6}}
	hits := svgNodes(strings.NewReader(svg), lines, 100, 100)
	for _, test := range []struct {
		x, y float64
		line int
	}{
		{.1, .15, 2}, {.5, .1, 3}, {.41, .01, 0}, {.8, .8, 4}, {.66, .66, 0}, {.3, .3, 0}, {.30, .64, 6},
	} {
		if got := hits.LineAt(test.x, test.y); got != test.line {
			t.Errorf("at %g,%g: %d, want %d", test.x, test.y, got, test.line)
		}
	}
	if got := hits.LineAtCell(2, 3, 8, 6); got != 6 {
		t.Errorf("scaled edge label: %d, want 6", got)
	}
	if got := svgNodes(strings.NewReader(svg), lines, 145, 80); len(got) != 0 {
		t.Fatal("mismatched image accepted")
	}
}

func TestFlowchartEdgeLabelLines(t *testing.T) {
	lines := flowchartLines("flowchart LR\nA -->|Approved| B\nB -- Approved --> C\nB -->|Repeated| D\nB -->|Repeated| D")
	want := map[edgeLabel]int{{"L_A_B", "Approved"}: 2, {"L_B_C", "Approved"}: 3, {"L_B_D", "Repeated"}: 0}
	if !maps.Equal(lines.labels, want) {
		t.Fatalf("got %v, want %v", lines.labels, want)
	}
}
