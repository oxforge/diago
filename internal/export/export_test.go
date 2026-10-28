package export

import (
	"testing"

	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
)

func TestLegendText(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []model.LegendEntry
		want    string
	}{
		{"none", nil, ""},
		{"one line per entry", []model.LegendEntry{{Kind: "inheritance", Label: "is-a"}, {Kind: "dependency", Label: "dependency"}},
			"inheritance: is-a\ndependency: dependency"},
		{"a hidden entry is left out", []model.LegendEntry{{Kind: "composition", Label: ""}, {Kind: "aggregation", Label: "has"}},
			"aggregation: has"},
		{"every entry hidden", []model.LegendEntry{{Kind: "composition", Label: ""}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, LegendText(tc.entries))
		})
	}
}
