package trial

import (
	"math"
	"testing"
)

func TestQuartilesInterpolateBetweenOrderedValues(t *testing.T) {
	tests := []struct {
		xs          []float64
		q1, med, q3 float64
	}{
		{[]float64{5, 1, 3}, 2, 3, 4},
		{[]float64{4, 1, 3, 2}, 1.75, 2.5, 3.25},
		{[]float64{7}, 7, 7, 7},
	}
	for _, tt := range tests {
		q1, med, q3 := Quartiles(tt.xs)
		if q1 != tt.q1 || med != tt.med || q3 != tt.q3 {
			t.Errorf("Quartiles(%v) = %v %v %v, want %v %v %v", tt.xs, q1, med, q3, tt.q1, tt.med, tt.q3)
		}
	}
}

func TestMannWhitneyGivesTheTwoSidedNormalApproximation(t *testing.T) {
	tests := []struct {
		name string
		a, b []float64
		want float64
	}{
		// scipy.stats.mannwhitneyu(a, b, method="asymptotic", use_continuity=True)
		{"apart", []float64{1, 2, 3, 4, 5}, []float64{6, 7, 8, 9, 10}, 0.01219},
		{"same", []float64{1, 2, 3}, []float64{1, 2, 3}, 1},
		{"constant", []float64{4, 4}, []float64{4, 4, 4}, 1},
	}
	for _, tt := range tests {
		if got := MannWhitney(tt.a, tt.b); math.Abs(got-tt.want) > 5e-5 {
			t.Errorf("%s: p = %.5f, want %.5f", tt.name, got, tt.want)
		}
	}
}

func TestRatioIntervalBootstrapsTheRatioOfMedians(t *testing.T) {
	if lo, hi := RatioInterval([]float64{10, 10, 10}, []float64{20, 20, 20}); lo != 2 || hi != 2 {
		t.Errorf("constant sets: [%v, %v], want [2, 2]", lo, hi)
	}
	a := []float64{100, 110, 95, 105, 120, 90, 102, 98, 115, 108}
	b := []float64{80, 85, 78, 90, 82, 88, 79, 84, 86, 81}
	lo, hi := RatioInterval(a, b)
	_, ma, _ := Quartiles(a)
	_, mb, _ := Quartiles(b)
	if point := mb / ma; !(lo <= point && point <= hi && hi < 1) {
		t.Errorf("interval [%v, %v] should hold the point ratio %v and stay below 1", lo, hi, point)
	}
	if lo2, hi2 := RatioInterval(a, b); lo2 != lo || hi2 != hi {
		t.Errorf("a second call gave [%v, %v], want the same [%v, %v]: comparisons must be reproducible", lo2, hi2, lo, hi)
	}
}
