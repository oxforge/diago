package cells

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRuneWidth(t *testing.T) {
	tests := []struct {
		name string
		r    rune
		want int
	}{
		{"CJK ideograph", '数', 2},
		{"Hangul", '한', 2},
		{"fullwidth Latin", 'Ａ', 2},
		{"emoji", '😀', 2},
		{"ASCII", 'a', 1},
		{"box drawing", '─', 1},
		{"diamond", '◇', 1},
		{"pointer", '►', 1},
		{"precomposed e acute", 'é', 1},
		{"combining acute", 0x0301, 0},
		{"zero width joiner", 0x200D, 0},
		{"variation selector 16", 0xFE0F, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RuneWidth(tt.r))
		})
	}
}

func TestWidth(t *testing.T) {
	assert.Equal(t, 10, Width("数据库服务"))
	assert.Equal(t, 1, Width("é"))
	assert.Equal(t, 1, Width("é"))
	assert.Equal(t, 0, Width(""))
}

func TestTrimMarks(t *testing.T) {
	assert.Equal(t, "ab", TrimMarks("\u0301\u200dab"), "a combining mark and a joiner before the first rune")
	assert.Equal(t, "e\u0301", TrimMarks("e\u0301"), "a mark on a rune stays")
	assert.Equal(t, "", TrimMarks("\u0301"))
	assert.Equal(t, "数", TrimMarks("数"))
}
