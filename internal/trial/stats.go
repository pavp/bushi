package trial

import (
	"math"
	"math/rand/v2"
	"slices"
)

// Quartiles returns the first quartile, the median and the third quartile of xs, interpolating
// linearly between ordered values (R's type 7, numpy's default).
func Quartiles(xs []float64) (q1, median, q3 float64) {
	s := slices.Sorted(slices.Values(xs))
	return quantile(s, 0.25), quantile(s, 0.5), quantile(s, 0.75)
}

func quantile(sorted []float64, p float64) float64 {
	h := float64(len(sorted)-1) * p
	lo := int(math.Floor(h))
	if lo+1 >= len(sorted) {
		return sorted[lo]
	}
	return sorted[lo] + (h-float64(lo))*(sorted[lo+1]-sorted[lo])
}

// MannWhitney returns the two-sided p-value of the Mann-Whitney U test of a against b, by the normal
// approximation with tie correction and continuity correction.
func MannWhitney(a, b []float64) float64 {
	type obs struct {
		v     float64
		fromA bool
	}
	all := make([]obs, 0, len(a)+len(b))
	for _, v := range a {
		all = append(all, obs{v, true})
	}
	for _, v := range b {
		all = append(all, obs{v, false})
	}
	slices.SortFunc(all, func(x, y obs) int { return cmpFloat(x.v, y.v) })
	n, n1, n2 := float64(len(all)), float64(len(a)), float64(len(b))
	var rankA, ties float64
	for i := 0; i < len(all); {
		j := i
		for j < len(all) && all[j].v == all[i].v {
			j++
		}
		rank := float64(i+j+1) / 2
		for k := i; k < j; k++ {
			if all[k].fromA {
				rankA += rank
			}
		}
		t := float64(j - i)
		ties += t*t*t - t
		i = j
	}
	u := rankA - n1*(n1+1)/2
	sigma := math.Sqrt(n1 * n2 / 12 * ((n + 1) - ties/(n*(n-1))))
	if sigma == 0 {
		return 1
	}
	z := math.Max(math.Abs(u-n1*n2/2)-0.5, 0) / sigma
	return math.Min(math.Erfc(z/math.Sqrt2), 1)
}

// RatioInterval returns a 95% bootstrap interval of median(b) / median(a), from 2000 resamples of
// each set drawn with a fixed seed, so the same runs always print the same interval.
func RatioInterval(a, b []float64) (lo, hi float64) {
	r := rand.New(rand.NewPCG(1, 2))
	resample := func(xs []float64) float64 {
		s := make([]float64, len(xs))
		for i := range s {
			s[i] = xs[r.IntN(len(xs))]
		}
		_, m, _ := Quartiles(s)
		return m
	}
	var ratios []float64
	for range 2000 {
		if ma, mb := resample(a), resample(b); ma != 0 {
			ratios = append(ratios, mb/ma)
		}
	}
	slices.Sort(ratios)
	return quantile(ratios, 0.025), quantile(ratios, 0.975)
}

func cmpFloat(x, y float64) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}
