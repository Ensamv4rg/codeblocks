package ir

import (
	"fmt"
	"math"
	"strconv"
)

// Cost is a Big-O class: n^Pow · (log n)^Log, or 2^n when Exp is set.
type Cost struct {
	Pow float64
	Log float64
	Exp bool
}

var (
	O1     = Cost{}
	ON     = Cost{Pow: 1}
	OLogN  = Cost{Log: 1}
	ONLogN = Cost{Pow: 1, Log: 1}
)

// Mul multiplies two costs (nesting).
func (a Cost) Mul(b Cost) Cost {
	if a.Exp || b.Exp {
		return Cost{Exp: true}
	}
	return Cost{Pow: a.Pow + b.Pow, Log: a.Log + b.Log}
}

// Less reports whether a grows strictly slower than b.
func (a Cost) Less(b Cost) bool {
	if a.Exp != b.Exp {
		return b.Exp
	}
	if a.Exp {
		return false
	}
	if math.Abs(a.Pow-b.Pow) > 1e-9 {
		return a.Pow < b.Pow
	}
	return a.Log < b.Log-1e-9
}

// Max returns the faster-growing cost (Big-O of a sum).
func Max(a, b Cost) Cost {
	if a.Less(b) {
		return b
	}
	return a
}

// IsConst reports O(1).
func (a Cost) IsConst() bool { return !a.Exp && a.Pow == 0 && a.Log == 0 }

// String renders the cost in the notation the viewer evaluates, e.g. "O(n^2 log n)".
func (a Cost) String() string {
	if a.Exp {
		return "O(2^n)"
	}
	s := ""
	switch {
	case a.Pow == 0:
	case a.Pow == 1:
		s = "n"
	default:
		s = "n^" + strconv.FormatFloat(math.Round(a.Pow*100)/100, 'f', -1, 64)
	}
	if a.Log > 0 {
		l := "log n"
		if a.Log != 1 {
			l = fmt.Sprintf("log^%g n", a.Log)
		}
		if s != "" {
			s += " "
		}
		s += l
	}
	if s == "" {
		s = "1"
	}
	return "O(" + s + ")"
}
