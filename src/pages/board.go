package app

import (
	"github.com/cssbruno/gowdk/addons/ssr"

	"gowdk-flowboard/src/issues"
)

// LoadBoard is bound by convention to the "board" page's load {} block. It
// returns plain data only — no HTML is generated in Go.
func LoadBoard(ssr.LoadContext) (map[string]any, error) {
	return map[string]any{"count": issues.Board().Count}, nil
}
