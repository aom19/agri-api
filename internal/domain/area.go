package domain

import (
	"fmt"
	"strings"
)

// AreaToleranceHa acoperă rotunjirile când suprafața unei lucrări se compară cu a terenului
// (suprafața terenului vine din poligon, cu multe zecimale).
const AreaToleranceHa = 0.005

// FormatHa scrie hectarele cu virgulă și cel mult două zecimale („5,25”, „500”).
func FormatHa(value float64) string {
	text := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", value), "0"), ".")
	return strings.Replace(text, ".", ",", 1)
}
